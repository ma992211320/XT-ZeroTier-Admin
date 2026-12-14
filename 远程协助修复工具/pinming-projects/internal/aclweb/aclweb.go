// Package aclweb 把网站下发的储存端用户授权指令落到本机设备表。
package aclweb

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"pinming-projects/internal/store"
)

// ParsePerms 从网站指令 payload 取出权限矩阵。
func ParsePerms(payload map[string]any) map[string]store.Perm {
	out := map[string]store.Perm{}
	if payload == nil {
		return out
	}
	raw, ok := payload["perms"].(map[string]any)
	if !ok {
		return out
	}
	for id, v := range raw {
		m, ok := v.(map[string]any)
		if !ok || id == "" {
			continue
		}
		out[id] = store.Perm{
			Download: asBool(m["download"]),
			Upload:   asBool(m["upload"]),
			Delete:   asBool(m["delete"]),
			Move:     asBool(m["move"]),
			Cloud:    asBool(m["cloud"]),
		}
	}
	return out
}

// Admin 进程内调储存端管理接口（srv.Server.AdminCall）。
type Admin interface {
	AdminCall(method, path string, body, out any) error
}

// adminRoutes 网站上「共享与项目」的指令对应储存端界面用的同一个管理接口，payload 原样当请求体。
var adminRoutes = map[string][2]string{
	"share_create":   {http.MethodPost, "/api/admin/shares"},
	"share_update":   {http.MethodPost, "/api/admin/shares/update"},
	"share_types":    {http.MethodPost, "/api/admin/shares/types"},
	"share_trename":  {http.MethodPost, "/api/admin/shares/type-rename"},
	"share_nocreate": {http.MethodPost, "/api/admin/shares/nocreate"},
	"share_rename":   {http.MethodPost, "/api/admin/shares/rename"},
	"share_reorder":  {http.MethodPost, "/api/admin/shares/reorder"},
	"proj_rename":    {http.MethodPost, "/api/admin/projects/rename"},
}

// IsAdminAction 不针对某台设备的指令（共享、项目、副管理员）。
func IsAdminAction(action string) bool {
	_, ok := adminRoutes[action]
	return ok || action == "share_delete" || action == "set_deputy"
}

// ApplyAdmin 执行共享、项目、副管理员指令。
func ApplyAdmin(st *store.Store, adm Admin, action string, payload map[string]any) error {
	if adm == nil {
		return fmt.Errorf("储存端服务未就绪")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if rt, ok := adminRoutes[action]; ok {
		if action == "share_create" {
			// 网站只建项目共享，扫描共享要在专机上选目录
			delete(payload, "kind")
			delete(payload, "externalPath")
		}
		return adm.AdminCall(rt[0], rt[1], payload, nil)
	}
	switch action {
	case "share_delete":
		id, _ := payload["id"].(string)
		if id == "" {
			return fmt.Errorf("共享无效")
		}
		return adm.AdminCall(http.MethodDelete, "/api/admin/shares?id="+url.QueryEscape(id), nil, nil)
	case "set_deputy":
		acc := asInt(payload["account_id"])
		if acc <= 0 {
			return fmt.Errorf("账号无效")
		}
		ids := []int{}
		for _, id := range st.Settings().DeputyAccountIDs {
			if id != acc {
				ids = append(ids, id)
			}
		}
		if asBool(payload["on"]) {
			ids = append(ids, acc)
		}
		return adm.AdminCall(http.MethodPut, "/api/members/deputies", map[string]any{"accountIds": ids}, nil)
	}
	return fmt.Errorf("未知指令: %s", action)
}

// Apply 执行一条针对设备的网站指令。
func Apply(st *store.Store, deviceID, action string, payload map[string]any) error {
	if st == nil || deviceID == "" {
		return fmt.Errorf("设备无效")
	}
	switch action {
	case "approve":
		if err := st.SetDeviceStatus(deviceID, "approved", ""); err != nil {
			return err
		}
		return st.SetPerms(deviceID, ParsePerms(payload))
	case "set_perms":
		return st.SetPerms(deviceID, ParsePerms(payload))
	case "revoke":
		note := ""
		if payload != nil {
			if s, ok := payload["note"].(string); ok {
				note = s
			}
		}
		return st.SetDeviceStatus(deviceID, "revoked", note)
	default:
		return fmt.Errorf("未知指令: %s", action)
	}
}

func asInt(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case string:
		n, _ := strconv.Atoi(t)
		return n
	default:
		return 0
	}
}

func asBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case int:
		return t != 0
	case string:
		return t == "1" || t == "true" || t == "TRUE"
	default:
		return false
	}
}
