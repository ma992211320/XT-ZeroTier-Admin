package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"pinming-projects/internal/store"
)

func projectSyncDetails(ctx context.Context, root, pid string, q SyncDetailQuery) (SyncDetailPage, error) {
	db, err := openDetailsDB(mirrorIndexPath(root, pid))
	if errors.Is(err, os.ErrNotExist) {
		return detailNote("等待首次盘点。完成盘点后会列出文件。"), nil
	}
	if err != nil {
		return SyncDetailPage{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SyncDetailPage{}, err
	}
	defer tx.Rollback()
	full, cloudConfirmed, err := projectDetailInventory(ctx, tx)
	if err != nil {
		return SyncDetailPage{}, err
	}
	if !full {
		return detailNote("首次盘点尚未完成。尚未盘点的文件暂时不会列出。"), nil
	}
	result := detailNote("显示最近一次核对的文件状态。本地文件变更会在下一轮核对后显示。")
	if !cloudConfirmed {
		result.Note = "尚未取得完整云端清单，已盘点的文件暂列为待核对。"
	}
	if progress, ok := readMirrorProgress(root, pid); ok {
		switch progress.State {
		case "checking":
			result.Note += " 正在核对本地目录。"
		case "error":
			result.Note += " 上一轮同步待重试。"
		}
	}
	rows, err := tx.QueryContext(ctx, projectDetailSQL(q.Filter),
		sql.Named("after", q.After), sql.Named("search", q.Search), sql.Named("confirmed", cloudConfirmed), sql.Named("limit", q.Limit+1))
	if err != nil {
		return SyncDetailPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var row SyncDetailRow
		var code string
		if err = rows.Scan(&row.Path, &row.Size, &code); err != nil {
			return SyncDetailPage{}, err
		}
		if len(result.Rows) == q.Limit {
			result.Next = result.Rows[q.Limit-1].Path
			break
		}
		switch code {
		case "same":
			row.Status = "synced"
			row.Reason = "本地与已确认的云端版本一致"
		case "missing":
			row.Status = "unsynced"
			row.Reason = "云端尚无此文件的确认记录"
		case "changed":
			row.Status = "unsynced"
			row.Reason = "云端仍是旧版本"
		case "removed":
			row.Status = "unsynced"
			row.Reason = "本地已移除，云端变更待确认"
		case "held":
			row.Status = "checking"
			row.Reason = "本地位置已变更，现有云端副本受保护"
		case "work":
			row.Status = "checking"
			row.Reason = "等待确认文件或云端路径"
		default:
			row.Status = "checking"
			row.Reason = "等待核对本地内容或云端清单"
		}
		result.Rows = append(result.Rows, row)
	}
	return result, rows.Err()
}

func mirrorIndexPath(root, pid string) string {
	return filepath.Join(root, store.SysDir, "cloud", "mirror-v2", fmt.Sprintf("%x.sqlite", sha256.Sum256([]byte(pid))))
}

// A newly created index can still be empty when the first inventory starts.
func projectDetailInventory(ctx context.Context, tx *sql.Tx) (full, confirmed bool, err error) {
	var hasMeta bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='meta')").Scan(&hasMeta)
	if err != nil || !hasMeta {
		return
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM meta WHERE key='full' AND value<>''),
    EXISTS(SELECT 1 FROM meta WHERE key='remote' AND (length(value)=64 OR value='changed'))`).Scan(&full, &confirmed)
	return
}

const unsyncedProjectCodes = "('missing','changed','removed')"

// Both the list and its totals use this classification. The unpaged form
// streams records from the index without sorting, loading paths into Go, or
// reading the project files.
func projectDetailRecords(filter string, paged bool) string {
	localFrom := "local l LEFT JOIN pending p ON p.path=l.path"
	localKey := "l.path"
	if filter == "unsynced" {
		// A possible mismatch is enqueued in the same transaction that records
		// the change. An empty pending queue makes the filtered list cheap.
		localFrom = "pending p CROSS JOIN local l ON l.path=p.path"
		localKey = "p.path"
	}
	query := `SELECT ` + localKey + ` AS path,l.size,
    CASE WHEN NOT @confirmed THEN 'unknown'
      WHEN r.id IS NULL THEN 'missing'
      WHEN l.size<>r.size OR (l.sha<>'' AND l.sha<>r.sha) THEN 'changed'
      WHEN l.sha<>'' AND l.sha=r.sha AND p.path IS NULL AND t.id IS NOT NULL THEN 'same'
      ELSE 'work' END AS code
    FROM ` + localFrom + `
      LEFT JOIN remote r ON r.path=l.path
      LEFT JOIN remote_targets t ON t.path=r.path AND t.id=r.id`
	if paged {
		query += " WHERE " + localKey + ">@after AND (@search='' OR instr(lower(l.path),lower(@search))>0)"
	}
	if filter == "synced" {
		return query
	}
	query += ` UNION ALL
    SELECT p.path AS path,r.size,CASE WHEN NOT @confirmed THEN 'unknown' WHEN h.path IS NOT NULL THEN 'held' ELSE 'removed' END AS code
    FROM pending p CROSS JOIN remote r ON r.path=p.path LEFT JOIN preserved h ON h.path=r.path
    WHERE NOT EXISTS(SELECT 1 FROM local l WHERE l.path=r.path)`
	if paged {
		query += " AND p.path>@after AND (@search='' OR instr(lower(r.path),lower(@search))>0)"
	}
	if filter == "unsynced" {
		return query
	}
	query += ` UNION ALL SELECT h.path,r.size,'held' AS code
    FROM preserved h CROSS JOIN remote r ON r.path=h.path
    WHERE NOT EXISTS(SELECT 1 FROM local l WHERE l.path=h.path)
      AND NOT EXISTS(SELECT 1 FROM pending p WHERE p.path=h.path)`
	if paged {
		query += " AND h.path>@after AND (@search='' OR instr(lower(h.path),lower(@search))>0)"
	}
	return query
}

func projectDetailSQL(filter string) string {
	query := "WITH records AS (" + projectDetailRecords(filter, true) + ") SELECT path,size,code FROM records"
	switch filter {
	case "synced":
		query += " WHERE code='same'"
	case "unsynced":
		query += " WHERE code IN " + unsyncedProjectCodes
	case "checking":
		query += " WHERE code IN ('unknown','work','held')"
	}
	return query + " ORDER BY path LIMIT @limit"
}

func projectSyncCounts(ctx context.Context, root, pid string) (SyncDetailCounts, error) {
	counts := SyncDetailCounts{}
	db, err := openDetailsDB(mirrorIndexPath(root, pid))
	if errors.Is(err, os.ErrNotExist) {
		counts.Note = "等待首次盘点，文件总数尚未确定。"
		return counts, nil
	}
	if err != nil {
		return counts, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return counts, err
	}
	defer tx.Rollback()
	full, confirmed, err := projectDetailInventory(ctx, tx)
	if err != nil {
		return counts, err
	}
	if !full {
		counts.Note = "首次盘点尚未完成，文件总数尚未确定。"
		return counts, nil
	}
	var total int64
	query := "WITH records AS (" + projectDetailRecords("all", false) + `)
        SELECT COUNT(*),COUNT(*) FILTER(WHERE code='same'),COUNT(*) FILTER(WHERE code IN ` + unsyncedProjectCodes + "), COUNT(*) FILTER(WHERE code='removed') FROM records"
	err = tx.QueryRowContext(ctx, query, sql.Named("confirmed", confirmed)).Scan(&total, &counts.Synced, &counts.Unsynced, &counts.removed)
	if err != nil {
		return SyncDetailCounts{}, err
	}
	counts.Checking = total - counts.Synced - counts.Unsynced
	counts.Complete = confirmed
	counts.describeRemovals()
	if !confirmed {
		counts.Note = "云端清单尚未确认，当前已盘点文件暂列为待核对。"
	}
	return counts, nil
}
