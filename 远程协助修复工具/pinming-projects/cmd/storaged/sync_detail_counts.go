package main

import (
	"context"
	"fmt"
	"time"
)

type SyncDetailCounts struct {
	removed int64 // cloud deletions included in Unsynced

	Synced       int64  `json:"synced"`
	Unsynced     int64  `json:"unsynced"`
	Checking     int64  `json:"checking"`
	Complete     bool   `json:"complete"`
	Note         string `json:"note"`
	TransferLeft *int   `json:"transferLeft,omitempty"`
}

// GetSyncDetailCounts always covers the selected scope, irrespective of the
// search or cursor in the independently loaded file list.
func (a *App) GetSyncDetailCounts(kind, id string) (SyncDetailCounts, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	source, err := a.resolveSyncDetails(ctx, kind, id)
	if err != nil {
		return SyncDetailCounts{}, err
	}
	if source.note != "" {
		return SyncDetailCounts{Note: source.note}, nil
	}
	if kind == "scan" {
		active := source.scope.retained[id]
		counts, err := scanSyncCounts(ctx, source.scope.root, id, active)
		if err != nil {
			return SyncDetailCounts{}, err
		}
		progress := readScanCloudProgress(source.scope.root, id, active)
		counts.TransferLeft = scanTransferRemaining(progress, time.Now())
		if counts.Unsynced > 0 {
			counts.Note = "未同步包含已传完、等待发布的文件。"
		} else if !counts.Complete && counts.Checking > 0 {
			counts.Note = "当前云端版本仍待核对，暂时无法确定未同步数量。"
		}
		return counts, nil
	}
	if kind == "project" {
		return projectSyncCounts(ctx, source.scope.root, id)
	}
	return sharedSyncCounts(ctx, source, id)
}

func sharedSyncCounts(ctx context.Context, source syncDetailSource, shareID string) (SyncDetailCounts, error) {
	var counts SyncDetailCounts
	var projects, incomplete int
	for _, p := range source.projects {
		if _, enabled := source.scope.retained[p.ID]; !enabled || p.ShareID != shareID {
			continue
		}
		project, err := projectSyncCounts(ctx, source.scope.root, p.ID)
		if err != nil {
			return SyncDetailCounts{}, fmt.Errorf("读取项目「%s」的文件统计失败：%w", p.Name, err)
		}
		projects++
		if !project.Complete {
			incomplete++
		}
		counts.Synced += project.Synced
		counts.Unsynced += project.Unsynced
		counts.Checking += project.Checking
		counts.removed += project.removed
	}
	switch {
	case projects == 0:
		counts.Note = "本共享还没有已开启云端保留的项目。"
	case incomplete > 0:
		counts.Note = fmt.Sprintf("按当前已知记录统计，仍有 %d 个项目未完成盘点或云端核对。", incomplete)
	default:
		counts.Complete = true
		counts.Note = fmt.Sprintf("已统计本共享开启云端保留的 %d 个项目。", projects)
	}
	counts.describeRemovals()
	return counts, nil
}

func (c *SyncDetailCounts) describeRemovals() {
	if c.removed > 0 {
		c.Note += fmt.Sprintf("未同步中有 %d 个新增或修改的文件，%d 个待确认删除。", c.Unsynced-c.removed, c.removed)
	}
}

// Once reuse and directory registration have finished, Count and Ready include
// the same directories. Their difference counts only file bodies still to process.
// Verification and publication occur after all those files have been handled.
func scanTransferRemaining(p ScanCloudProgress, now time.Time) *int {
	age := now.Sub(p.Updated)
	if p.Updated.IsZero() || age < 0 || age > 2*time.Minute {
		return nil
	}
	var left int
	switch p.State {
	case "syncing":
		if p.Count < 0 || p.Ready < 0 || p.Ready > p.Count {
			return nil
		}
		left = p.Count - p.Ready
	case "verifying", "publishing":
	default:
		return nil
	}
	return &left
}
