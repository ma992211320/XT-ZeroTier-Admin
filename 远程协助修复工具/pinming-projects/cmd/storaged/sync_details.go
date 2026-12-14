package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

type SyncDetailQuery struct {
	Filter string `json:"filter"`
	Search string `json:"search"`
	After  string `json:"after"`
	Limit  int    `json:"limit"`
}

type SyncDetailRow struct {
	Project string `json:"project,omitempty"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
}

type SyncDetailPage struct {
	Rows []SyncDetailRow `json:"rows"`
	Next string          `json:"next"`
	Note string          `json:"note"`
}

func detailNote(note string) SyncDetailPage {
	return SyncDetailPage{Rows: []SyncDetailRow{}, Note: note}
}

func (q SyncDetailQuery) normalize() (SyncDetailQuery, error) {
	q.Search = strings.TrimSpace(q.Search)
	if q.Filter == "" {
		q.Filter = "all"
	}
	switch q.Filter {
	case "all", "synced", "unsynced", "checking":
	default:
		return q, errors.New("无效的同步明细筛选")
	}
	if len(q.After) > 256*1024 || len(q.Search) > 2048 || strings.ContainsRune(q.Search, 0) {
		return q, errors.New("搜索词或分页位置过长，重新打开明细后重试")
	}
	if q.Limit < 1 {
		q.Limit = 100
	}
	q.Limit = min(q.Limit, 200)
	return q, nil
}

// Read WAL state through a normal SQLite reader. Immutable mode misses service
// commits, and opening a missing database in create mode would fake an empty index.
func openDetailsDB(filename string) (*sql.DB, error) {
	if _, err := os.Stat(filename); err != nil {
		return nil, err
	}
	uri, err := store.SQLiteFileURI(filename)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", uri+"?mode=ro&_pragma=query_only(ON)&_pragma=busy_timeout(1200)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

type detailScope struct {
	root     string
	checked  time.Time
	retained map[string]string // scan ID -> confirmed active snapshot; project IDs have an empty value
}
type detailScopeCache struct {
	mu     sync.Mutex
	scopes map[string]detailScope
}

func (c *detailScopeCache) remember(kind, root string, enabled bool, ids []string, active map[string]string) detailScope {
	current := detailScope{root: root, checked: time.Now(), retained: make(map[string]string)}
	if enabled {
		for _, id := range ids {
			current.retained[id] = active[id]
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.scopes == nil {
		c.scopes = make(map[string]detailScope)
	}
	c.scopes[kind] = current
	return current
}

func (a *App) detailScope(ctx context.Context, kind string) (detailScope, error) {
	root := a.bs.Root
	a.detailScopes.mu.Lock()
	scope := a.detailScopes.scopes[kind]
	a.detailScopes.mu.Unlock()
	if scope.root == root && time.Since(scope.checked) < 30*time.Second {
		return scope, nil
	}
	api, err := a.cloudStorage()
	if err != nil {
		return detailScope{}, err
	}
	if kind == "scan" {
		st, err := api.ScanRetain(ctx, "", nil)
		if err == nil {
			return a.detailScopes.remember(kind, root, st.Enabled, st.Shares, st.Active), nil
		}
	} else {
		st, err := api.Retain(ctx, "", nil)
		if err == nil {
			return a.detailScopes.remember(kind, root, st.Enabled, st.Projects, nil), nil
		}
	}
	return detailScope{}, errors.New("暂时无法确认云端同步设置，请检查网络后刷新明细")
}

// This binding is available only in the local storage management window.
func (a *App) GetSyncDetails(kind, id string, query SyncDetailQuery) (SyncDetailPage, error) {
	q, err := query.normalize()
	if err != nil {
		return SyncDetailPage{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	source, err := a.resolveSyncDetails(ctx, kind, id)
	if err != nil {
		return SyncDetailPage{}, err
	}
	if source.note != "" {
		return detailNote(source.note), nil
	}
	if kind == "share" {
		return sharedSyncDetails(ctx, source.scope, id, source.projects, q)
	}
	if kind == "scan" {
		return scanSyncDetails(ctx, source.scope.root, id, source.scope.retained[id], q)
	}
	return projectSyncDetails(ctx, source.scope.root, id, q)
}

type syncDetailSource struct {
	scope    detailScope
	projects []proto.Project
	note     string
}

// Both the list and the totals select the same locally authorized scope.
func (a *App) resolveSyncDetails(ctx context.Context, kind, id string) (syncDetailSource, error) {
	var source syncDetailSource
	if id == "" || len(id) > 128 || strings.ContainsRune(id, 0) {
		return source, errors.New("请选择要查看的共享或项目")
	}
	if kind != "scan" && kind != "project" && kind != "share" {
		return source, errors.New("不支持的同步明细类型")
	}
	if a.bs == nil || a.bs.Root == "" {
		source.note = "请先设置项目库目录"
		return source, nil
	}
	scopeKind := "project"
	if kind == "scan" {
		scopeKind = "scan"
	}
	scope, err := a.detailScope(ctx, scopeKind)
	if err != nil {
		return source, err
	}
	source.scope = scope
	if kind == "share" {
		err = a.cli.get("/api/projects?shareId="+url.QueryEscape(id), &source.projects)
	} else if _, ok := scope.retained[id]; !ok {
		source.note = "此项目或扫描共享尚未开启云端同步，暂无同步明细。"
	}
	return source, err
}

func sharePageCursor(project, after string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(project + "\x00" + after))
}

func sharedSyncDetails(ctx context.Context, scope detailScope, shareID string, projects []proto.Project, query SyncDetailQuery) (SyncDetailPage, error) {
	startProject, after := "", ""
	if query.After != "" {
		raw, err := base64.RawURLEncoding.DecodeString(query.After)
		var ok bool
		startProject, after, ok = strings.Cut(string(raw), "\x00")
		if err != nil || !ok || startProject == "" {
			return SyncDetailPage{}, errors.New("分页位置已失效，请刷新同步明细")
		}
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].ID < projects[j].ID })
	result := detailNote("仅显示已开启云端保留项目最近核对的文件。首次盘点中的项目可能暂时没有明细。")
	visited := 0
	for _, p := range projects {
		if _, ok := scope.retained[p.ID]; !ok || p.ShareID != shareID || p.ID < startProject {
			continue
		}
		if len(result.Rows) == query.Limit || visited == 16 {
			result.Next = sharePageCursor(p.ID, "")
			return result, nil
		}
		child := query
		child.After = ""
		if p.ID == startProject {
			child.After = after
		}
		child.Limit = query.Limit - len(result.Rows)
		page, err := projectSyncDetails(ctx, scope.root, p.ID, child)
		if err != nil {
			return SyncDetailPage{}, fmt.Errorf("读取项目「%s」的同步明细失败：%w", p.Name, err)
		}
		for _, r := range page.Rows {
			r.Project = p.Name
			result.Rows = append(result.Rows, r)
		}
		visited++
		if page.Next != "" {
			result.Next = sharePageCursor(p.ID, page.Next)
			return result, nil
		}
	}
	if visited == 0 && query.After == "" {
		result.Note = "本共享还没有已开启云端保留的项目。"
	}
	return result, nil
}
