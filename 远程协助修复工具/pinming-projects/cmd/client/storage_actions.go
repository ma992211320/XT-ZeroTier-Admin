package main

import (
	"encoding/json"
	"fmt"
	"pinming-projects/internal/pmclient"
	"reflect"
	"strings"
)

type storageEvent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Data any    `json:"data"`
}

type tabProgress struct {
	pmclient.Progress
	StorageTabID string `json:"storageTabId,omitempty"`
	ServerName   string `json:"serverName"`
	account      int
}

// These are the existing application actions available from a storage tab.
// Window, account, update, and configuration lifecycle actions use the root binding.
var storageTabActions = strings.Fields(`
  ApproveMember AssigneesJSON ClearDriveFolder ClearPlaces CloudArchiveProject
  CloudCreateProject CloudDownload CloudList CloudPickUpload CloudSpeedTest CloudStatus ConfirmDriveDeletes
  CreateProject DeleteFile DeleteProject DownloadFiles DownloadScanZip DownloadVersion DownloadZip
  DragOutCategory DragOutFiles DragOutProject DriveDelete DriveDownloadFiles DriveList DriveMkdir
  DriveOpen DriveSettings DriveUploadFiles DropUpload Files LastSaveDir ListRecycle MembersJSON
  MkdirCategory MoveFile MoveProject MyTasks OpenFolder OpenScanSyncFile OpenScanSyncFolder
  ParkPlaces PickAndUpload PickDriveFolder PickDriveUploadDir PickDriveUploadFiles PickFolderAndUpload
  PickFolderAndUploadScan PickScanFiles PickScanFolder PickScanSyncDirectory PlaceDoctor PlaceSettings
  PlanScanUpload PreviewFile PreviewImageData PreviewVersion ProjectTasksJSON Projects PurgeRecycle
  RefreshMe RejectMember RenameFile RenameProject RestoreRecycle RestoreVersion RevealScanSyncFile
  RunScanSync SaveProjectSteps ScanDelete ScanFolderCount ScanList ScanMkdir ScanRename ScanSyncFileStatus
  ScanSyncSettings SearchCatalog SearchCatalogFor SetDeputies SetDriveSync SetLocation SetMemberPerms SetProjectType
  SetScanFileSync SetScanFolderSync SetScanLocation SetScanSyncTarget SetShareNetworkPlace SetTaskStatus
  ScanCloudShares ScanCloudBrowse ScanCloudFind DownloadScanCloudZip DownloadScanCloudFiles Shares SwitchUploadToCloud SyncPlaces Transfers UploadPaths UploadScanPaths UploadScanResolved Versions VideoURL
`)

// CallStorageTab routes a call to the session present at dispatch. The target is
// immutable even when a native picker or a request outlives a visual tab switch.
func (a *App) CallStorageTab(id, method string, args []json.RawMessage) (any, error) {
	m := a.tabs
	if m == nil {
		return nil, fmt.Errorf("储存端标签还未就绪")
	}
	m.mu.Lock()
	tab := m.findLocked(id)
	if tab == nil || tab.closing || tab.account != m.account {
		m.mu.Unlock()
		return nil, fmt.Errorf("该储存端标签已关闭")
	}
	m.mu.Unlock()
	if tab.account != a.accountID() {
		return nil, fmt.Errorf("账号已切换，请重新打开储存端")
	}
	if method == "GetState" {
		return m.refresh(tab), nil
	}
	if !storageActionAllowed(method) {
		return nil, fmt.Errorf("无效的储存端操作")
	}
	if !tab.app.isTabAccountProven() && !storageActionWithoutApproval(method) && !(tab.app.scanCloudRoute() && scanCloudTabAction(method)) {
		return nil, fmt.Errorf("请等待储存端连接并完成授权")
	}
	fn := reflect.ValueOf(tab.app).MethodByName(method)
	if !fn.IsValid() || fn.Type().NumIn() != len(args) {
		return nil, fmt.Errorf("储存端操作参数不匹配")
	}
	values := make([]reflect.Value, len(args))
	for i, arg := range args {
		value := reflect.New(fn.Type().In(i))
		if err := json.Unmarshal(arg, value.Interface()); err != nil {
			return nil, fmt.Errorf("储存端操作参数无效：%w", err)
		}
		values[i] = value.Elem()
	}
	if tab.app.workerContext().Err() != nil {
		return nil, fmt.Errorf("该储存端标签已关闭")
	}
	var result any
	for _, output := range fn.Call(values) {
		if output.Type() == reflect.TypeFor[error]() {
			if !output.IsNil() {
				return nil, output.Interface().(error)
			}
		} else {
			result = output.Interface()
		}
	}
	return result, nil
}

func storageActionWithoutApproval(method string) bool {
	switch method {
	case "Transfers", "LastSaveDir", "OpenFolder", "ParkPlaces", "ClearPlaces",
		"CloudStatus", "CloudList", "CloudCreateProject", "CloudPickUpload", "CloudDownload", "CloudSpeedTest":
		return true // local operations, or the website's own account-scoped cloud API
	default:
		return false
	}
}

func storageActionAllowed(method string) bool {
	for _, allowed := range storageTabActions {
		if allowed == method {
			return true
		}
	}
	return false
}

func (m *storageTabs) emitProgress(id string, progress pmclient.Progress) {
	m.mu.Lock()
	tab := m.findLocked(id)
	if tab == nil || tab.closing {
		m.mu.Unlock()
		return
	}
	view := tabProgress{Progress: progress, StorageTabID: id, ServerName: tab.view.Name}
	view.Server = storageTargetKey(tab.record.KnownServer)
	m.mu.Unlock()
	m.app.emit("transfer", view)
}

func (a *App) ListTransfers() []tabProgress {
	m := a.tabs
	if m == nil {
		return []tabProgress{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]tabProgress, 0)
	seen := make(map[string]bool)
	for _, tab := range m.open {
		for _, p := range tab.app.q.List() {
			p.Server = storageTargetKey(tab.record.KnownServer)
			out = append(out, tabProgress{Progress: p, StorageTabID: tab.record.ID, ServerName: tab.view.Name})
			seen[p.ID] = true
		}
	}
	for _, task := range m.pending {
		if task.Account != m.account || seen[task.ID] {
			continue
		}
		kind := task.Kind
		if kind == "" {
			kind = "upload"
		}
		out = append(out, tabProgress{
			Progress:   pmclient.Progress{ID: task.ID, Kind: pmclient.TransferKind(kind), Name: task.Name, Server: task.Server, State: "paused", Message: "重新添加储存端后可以继续"},
			ServerName: a.cli.ServerName(task.Server),
		})
	}
	for _, item := range m.finished {
		if item.account == m.account {
			out = append(out, item)
		}
	}
	return out
}

func (m *storageTabs) queueForTask(id string) *pmclient.Queue {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.account != m.app.accountID() {
		return nil
	}
	for _, tab := range m.open {
		if tab.closing {
			continue
		}
		for _, progress := range tab.app.q.List() {
			if progress.ID == id {
				return tab.app.q
			}
		}
	}
	return nil
}

func (m *storageTabs) cancelDetachedTask(id string) {
	m.journal.Lock()
	defer m.journal.Unlock()
	m.mu.Lock()
	for i, task := range m.pending {
		if task.Account == m.account && task.ID == id {
			m.pending = append(m.pending[:i], m.pending[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	if err := m.writePending(); err != nil {
		m.app.emit("toast", map[string]any{"msg": "保存传输记录失败：" + err.Error(), "err": true})
	}
	m.app.emit("storage-transfers", nil)
}

func (m *storageTabs) clearFinished() {
	m.mu.Lock()
	kept := m.finished[:0]
	for _, item := range m.finished {
		if item.account != m.account {
			kept = append(kept, item)
		}
	}
	m.finished = kept
	tabs := append([]*managedStorageTab(nil), m.open...)
	m.mu.Unlock()
	for _, tab := range tabs {
		tab.app.q.ClearFinished()
	}
	m.app.emit("storage-transfers", nil)
}

func scanCloudTabAction(method string) bool {
	switch method {
	case "ScanCloudShares", "ScanCloudBrowse", "ScanCloudFind", "DownloadScanCloudZip", "DownloadScanCloudFiles", "ScanSyncSettings", "ScanSyncFileStatus", "PickScanSyncDirectory", "SetScanSyncTarget", "SetScanFolderSync", "SetScanFileSync", "RunScanSync", "OpenScanSyncFile", "OpenScanSyncFolder", "RevealScanSyncFile", "SyncPlaces", "PlaceSettings", "SetShareNetworkPlace":
		return true
	default:
		return false
	}
}
