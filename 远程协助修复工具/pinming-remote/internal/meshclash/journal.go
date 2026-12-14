package meshclash

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type ProxyState struct {
	Enabled bool   `json:"enabled"`
	Server  string `json:"server"`
	PAC     string `json:"pac"`
}
type Journal struct {
	Version    int        `json:"version"`
	ConfigPath string     `json:"configPath"`
	CorePath   string     `json:"corePath"`
	Tun        bool       `json:"tun"`
	Proxy      ProxyState `json:"proxy"`
	Phase      string     `json:"phase"`
}

func Load(path string) (Journal, error) {
	var j Journal
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return j, nil
	}
	if err != nil {
		return j, err
	}
	if err = json.Unmarshal(b, &j); err != nil || j.Version != 1 || j.ConfigPath == "" || j.CorePath == "" || (j.Phase != "taking" && j.Phase != "standby" && j.Phase != "restoring") {
		return j, fmt.Errorf("Clash 协调恢复记录无效，未改写 Clash")
	}
	return j, nil
}
func Save(path string, j Journal) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "clash-recovery-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(name, path)
}
