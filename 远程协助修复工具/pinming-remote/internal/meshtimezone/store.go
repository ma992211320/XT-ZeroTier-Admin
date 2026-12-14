package meshtimezone

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type FileStore struct{ Path string }

func (s FileStore) Load() (Journal, error) {
	var j Journal
	raw, err := os.ReadFile(s.Path)
	if os.IsNotExist(err) {
		return j, ErrNoJournal
	}
	if err != nil {
		return j, err
	}
	if err = json.Unmarshal(raw, &j); err != nil {
		return j, fmt.Errorf("时区恢复记录损坏：%w", err)
	}
	return j, nil
}
func (s FileStore) Save(j Journal) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), "timezone-*.tmp")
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
	return os.Rename(name, s.Path)
}
func (s FileStore) Clear() error {
	err := os.Remove(s.Path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
