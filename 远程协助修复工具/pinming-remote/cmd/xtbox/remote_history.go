package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"pinming-remote/internal/remoteassist"
	"time"
)

type remotePeer struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	AttemptedAt string `json:"attemptedAt"`
	Favorite    bool   `json:"favorite"`
}

func remoteConnectArgs(id, mode, password, kind string) ([]string, error) {
	if kind != "desktop" && kind != "file" {
		return nil, errors.New("请选择远程桌面或文件传输")
	}
	if password != "" {
		return nil, errors.New("请在会话窗口输入对方密码")
	}
	if mode == "password" {
		// Start the viewer without credentials; authentication uses its native prompt.
		mode = "consent"
	}
	args, err := remoteassist.ConnectArgs(id, mode, "")
	if err != nil {
		return nil, err
	}
	if kind == "file" {
		args[0] = "--file-transfer"
	}
	return args, nil
}
func loadRemoteHistory(path string) ([]remotePeer, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return []remotePeer{}, nil
	}
	if err != nil {
		return nil, err
	}
	var peers []remotePeer
	if err = json.Unmarshal(b, &peers); err != nil {
		return nil, errors.New("连接记录无法读取")
	}
	if peers == nil {
		peers = []remotePeer{}
	}
	return peers, nil
}
func saveRemoteHistory(path string, peers []remotePeer) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.Marshal(peers)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".remote-history-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func recordRemoteAttempt(path, id, kind string) error {
	peers, err := loadRemoteHistory(path)
	if err != nil {
		return err
	}
	entry := remotePeer{ID: id, Kind: kind, AttemptedAt: time.Now().Format(time.RFC3339)}
	out := []remotePeer{}
	for _, p := range peers {
		if p.ID == id {
			entry.Favorite = p.Favorite
		} else {
			out = append(out, p)
		}
	}
	out = append([]remotePeer{entry}, out...)
	if len(out) > 100 {
		out = out[:100]
	}
	return saveRemoteHistory(path, out)
}
func favoriteRemote(path, id string, favorite bool) error {
	normalized, err := remoteassist.NormalizeID(id)
	if err != nil {
		return err
	}
	peers, err := loadRemoteHistory(path)
	if err != nil {
		return err
	}
	for i := range peers {
		if peers[i].ID == normalized {
			peers[i].Favorite = favorite
			return saveRemoteHistory(path, peers)
		}
	}
	return errors.New("请先连接该设备再收藏")
}
