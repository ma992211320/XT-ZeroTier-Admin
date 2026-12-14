package pmclient

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// PendingUpload 没传完的上传，关掉用户端后仍留在本机。
type PendingUpload struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	LocalPath string       `json:"localPath"`
	Size      int64        `json:"size"`
	Target    UploadTarget `json:"target"`
	Paused    bool         `json:"paused"`
	Server    string       `json:"server,omitempty"`    // 所属储存端，旧记录为空表示当前这台
	CloudOp   string       `json:"cloudOp,omitempty"`   // 已转云端上传的操作 ID
	CloudPick bool         `json:"cloudPick,omitempty"` // 在云端页主动选的上传
}

// PendingPath 未完成上传记录，与 client.json 同目录。
func PendingPath() string {
	return filepath.Join(filepath.Dir(ConfigPath()), "uploads.json")
}

// LoadPending 读取未完成上传。文件不存在时返回空列表。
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

// SavePending 原子写入未完成上传。空列表会写成 []。
func SavePending(items []PendingUpload) {
	if items == nil {
		items = []PendingUpload{}
	}
	path := PendingPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	b, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// newCloudOp 云端上传的操作 ID（32 位十六进制），网站据此认出同一次上传的重试。
func newCloudOp() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
