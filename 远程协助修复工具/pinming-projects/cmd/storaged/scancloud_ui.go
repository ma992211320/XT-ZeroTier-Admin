package main

import (
	"context"
	"errors"
	"log"
	"os"
	"time"

	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
)

type ScanCloudView struct {
	pmcloud.ScanRetainState
	Progress     map[string]ScanCloudProgress `json:"progress"`
	ServiceState string                       `json:"service_state,omitempty"`
}

func (a *App) ScanCloudState() (ScanCloudView, error) {
	return a.scanCloudRetain("", nil)
}
func (a *App) SetScanCloudRetain(id string, on bool) (ScanCloudView, error) {
	shares, err := a.ListShares()
	if err != nil {
		return ScanCloudView{}, err
	}
	for _, sh := range shares {
		if sh.ID == id && sh.Kind == store.ShareKindScan {
			return a.scanCloudRetain(id, &on)
		}
	}
	return ScanCloudView{}, errors.New("未找到这个扫描共享")
}
func (a *App) scanCloudRetain(id string, on *bool) (ScanCloudView, error) {
	a.scanCloudMu.Lock()
	defer a.scanCloudMu.Unlock()
	api, err := a.cloudStorage()
	if err != nil {
		return ScanCloudView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if on != nil && *on {
		if err := writeScanJSON(scanCloudFilePath(a.bs.Root, id, "enabled"), true); err != nil {
			return ScanCloudView{}, err
		}
	}
	st, err := api.ScanRetain(ctx, id, on)
	if err != nil {
		// An uncertain call can have reached the website. Keep the local guard until
		// an authenticated read or an explicit disable confirms the actual setting.
		return ScanCloudView{}, err
	}
	a.detailScopes.remember("scan", a.bs.Root, st.Enabled, st.Shares, st.Active)
	if on != nil && !*on {
		_ = os.Remove(scanCloudFilePath(a.bs.Root, id, "enabled"))
		_ = os.Remove(scanCloudFilePath(a.bs.Root, id, "status"))
		_ = os.Remove(scanCloudFilePath(a.bs.Root, id, "manifest"))
		_ = os.Remove(scanCloudFilePath(a.bs.Root, id, "pending"))
		_ = os.Remove(scanCloudFilePath(a.bs.Root, id, "schedule"))
		if err := forgetScanDetails(ctx, a.bs.Root, id); err != nil {
			log.Printf("无法清除已关闭共享的同步明细（%s）：%v", id, err)
		}
	}
	v := ScanCloudView{ScanRetainState: st, Progress: map[string]ScanCloudProgress{}}
	if len(st.Shares) > 0 {
		v.ServiceState = serviceState()
	}
	for _, id := range st.Shares {
		v.Progress[id] = readScanCloudProgress(a.bs.Root, id, st.Active[id])
	}
	// Reconcile guard files after an interrupted enable or a remote disable.
	if on == nil {
		if shares, e := a.ListShares(); e == nil {
			for _, sh := range shares {
				if sh.Kind != store.ShareKindScan {
					continue
				}
				marker := scanCloudFilePath(a.bs.Root, sh.ID, "enabled")
				if containsStr(st.Shares, sh.ID) {
					if _, err := os.Stat(marker); os.IsNotExist(err) {
						_ = writeScanJSON(marker, true)
					}
				} else {
					_ = os.Remove(marker)
				}
			}
		}
	}
	if id != "" && !containsStr(st.Shares, id) {
		_ = os.Remove(scanCloudFilePath(a.bs.Root, id, "enabled"))
	}
	return v, nil
}

// A local progress file describes the worker. Only the website can confirm publication.
func readScanCloudProgress(root, id, active string) ScanCloudProgress {
	var progress ScanCloudProgress
	err := readScanJSON(scanCloudFilePath(root, id, "status"), &progress)
	if err == nil && (progress.State != "ready" || (active != "" && progress.Snapshot == active)) {
		return progress
	}
	if err != nil && !os.IsNotExist(err) {
		return ScanCloudProgress{State: "status_unavailable"}
	}
	pending := ScanCloudProgress{State: "pending"}
	if marker, err := os.Stat(scanCloudFilePath(root, id, "enabled")); err == nil {
		pending.Updated = marker.ModTime()
	}
	return pending
}

func scanCloudChangeCheck(root, id string) error {
	_, err := os.Stat(scanCloudFilePath(root, id, "enabled"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("请先在此共享的“更多”菜单关闭云端，然后更换路径或删除共享")
}
