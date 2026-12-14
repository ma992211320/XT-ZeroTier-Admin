package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"pinming-projects/internal/cloudio"
	"pinming-projects/internal/pmcloud"
)

func mirrorRefreshRemote(ctx context.Context, db *sql.DB, api *pmcloud.Storage, pid string) error {
	head, err := api.MirrorHead(ctx, pid)
	if err != nil {
		return err
	}
	if head == "" {
		return errors.New("网站未确认项目云端清单")
	}
	prev, err := mirrorMeta(ctx, db, "remote")
	if err != nil || prev == head {
		return err
	}
	// Own completed puts, moves and drops update the local remote table
	// transactionally. Confirm its ordered IDs without downloading its pages.
	if prev == "changed" {
		rows, err := db.QueryContext(ctx, "SELECT id FROM remote ORDER BY id")
		if err != nil {
			return err
		}
		digest := pmcloud.MirrorManifestDigest(pid)
		i := 0
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			pmcloud.AppendMirrorID(digest, id)
			i++
			if i%500 == 0 {
				if err = cloudio.Wait(ctx, 0); err != nil {
					rows.Close()
					return err
				}
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if hex.EncodeToString(digest.Sum(nil)) == head {
			return setMirrorMeta(ctx, db, "remote", head)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `CREATE TEMP TABLE IF NOT EXISTS incoming(path TEXT PRIMARY KEY,id INTEGER NOT NULL,size INTEGER NOT NULL,sha TEXT NOT NULL,category TEXT NOT NULL);DELETE FROM incoming;`); err != nil {
		return err
	}
	digest := pmcloud.MirrorManifestDigest(pid)
	var after, upper int64
	for {
		if err = cloudio.Wait(ctx, 0); err != nil {
			return err
		}
		page, err := api.MirrorListPage(ctx, pid, after, upper)
		if err != nil {
			return err
		}
		if upper != 0 && upper != page.UpperID {
			return errors.New("分页期间云端清单已变更")
		}
		upper = page.UpperID
		for _, r := range page.Files {
			pmcloud.AppendMirrorID(digest, r.FileID)
			k := path.Join(r.Category, r.RelDir, r.Name)
			if !fs.ValidPath(k) || k == "." || (r.Category != "" && !fs.ValidPath(r.Category)) || r.Category == "." || strings.ContainsAny(r.Category, "/\\") || !fs.ValidPath(r.Name) || r.Name == "." || strings.ContainsAny(r.Name, "/\\") ||
				(r.RelDir != "" && (!fs.ValidPath(r.RelDir) || r.RelDir == ".")) || strings.Contains(k, "\\") || r.Size < 0 || r.FileID <= 0 || len(r.SHA256) != 64 {
				return fmt.Errorf("云端镜像清单含无效文件记录 (%d)", r.FileID)
			}
			// A physical path can only have one cloud representation. Never
			// use an ambiguous page to infer which remote object to remove.
			_, err = tx.ExecContext(ctx, `INSERT INTO incoming VALUES(?,?,?,?,?)`, k, r.FileID, r.Size, strings.ToLower(r.SHA256), r.Category)
			if err != nil {
				return err
			}
		}
		if !page.HasMore {
			break
		}
		if page.NextID <= after || page.NextID > upper {
			return errors.New("网站分页游标未前进")
		}
		after = page.NextID
	}
	end, err := api.MirrorHead(ctx, pid)
	if err != nil {
		return err
	}
	if end != head || hex.EncodeToString(digest.Sum(nil)) != head {
		return errors.New("云端清单在读取期间发生变化，将重新核对")
	}
	_, err = tx.ExecContext(ctx, `
DELETE FROM remote WHERE NOT EXISTS (SELECT 1 FROM incoming i WHERE i.path=remote.path);
INSERT INTO pending SELECT i.path FROM incoming i LEFT JOIN remote_targets t ON t.path=i.path WHERE (t.id IS NULL OR t.id<>i.id OR t.category<>i.category) AND NOT EXISTS(SELECT 1 FROM pending p WHERE p.path=i.path);
INSERT INTO remote(path,id,size,sha) SELECT path,id,size,sha FROM incoming WHERE true ON CONFLICT(path) DO UPDATE SET id=excluded.id,size=excluded.size,sha=excluded.sha WHERE remote.id<>excluded.id OR remote.size<>excluded.size OR remote.sha<>excluded.sha;
DELETE FROM remote_targets WHERE NOT EXISTS(SELECT 1 FROM incoming i WHERE i.path=remote_targets.path);
INSERT INTO remote_targets SELECT path,id,category FROM incoming WHERE true ON CONFLICT(path) DO UPDATE SET id=excluded.id,category=excluded.category WHERE remote_targets.id<>excluded.id OR remote_targets.category<>excluded.category;
DELETE FROM incoming;`)
	if err != nil {
		return err
	}
	if err = setMirrorMeta(ctx, tx, "remote", head); err != nil {
		return err
	}
	return tx.Commit()
}
