package pmclient

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// PendingUpload 是本机保存的未完成传输。旧记录省略 Kind，表示上传。
type PendingUpload struct {
	ID            string       `json:"id"`
	Kind          string       `json:"kind,omitempty"`
	Name          string       `json:"name"`
	LocalPath     string       `json:"localPath"`
	Size          int64        `json:"size"`
	Target        UploadTarget `json:"target"`
	Paused        bool         `json:"paused"`
	Server        string       `json:"server,omitempty"` // 所属储存端，旧记录为空表示当前这台
	Account       int          `json:"account,omitempty"`
	FileID        string       `json:"fileId,omitempty"`
	VersionID     string       `json:"versionId,omitempty"`
	DrivePath     string       `json:"drivePath,omitempty"`
	ProjectID     string       `json:"projectId,omitempty"`
	ShareID       string       `json:"shareId,omitempty"`
	Category      string       `json:"category,omitempty"`
	ZipPath       string       `json:"zipPath,omitempty"`
	FileIDs       []string     `json:"fileIds,omitempty"`
	OpenAfter     bool         `json:"openAfter,omitempty"`
	CloudOp       string       `json:"cloudOp,omitempty"`   // 已转云端上传的操作 ID
	CloudPick     bool         `json:"cloudPick,omitempty"` // 在云端页主动选的上传
	CloudFile     int64        `json:"cloudFile,omitempty"`
	CloudSnapshot string       `json:"cloudSnapshot,omitempty"`
	CloudSHA      string       `json:"cloudSha,omitempty"`
}

// PendingPath 未完成传输记录，与 client.json 同目录。
func PendingPath() string {
	return filepath.Join(filepath.Dir(ConfigPath()), "uploads.json")
}

// LoadPending 读取未完成传输。文件不存在时返回空列表。
func LoadPending() ([]PendingUpload, error) {
	b, err := os.ReadFile(PendingPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []PendingUpload
	if err := json.Unmarshal(b, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// SavePending 保留原有队列回调的签名。
func SavePending(items []PendingUpload) {
	_ = SavePendingChecked(items)
}

// SavePendingChecked 原子写入未完成传输。空列表会写成 []。
func SavePendingChecked(items []PendingUpload) error {
	if items == nil {
		items = []PendingUpload{}
	}
	path := PendingPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "uploads-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(b)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// newCloudOp 云端上传的操作 ID（32 位十六进制），网站据此认出同一次上传的重试。
func newCloudOp() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
