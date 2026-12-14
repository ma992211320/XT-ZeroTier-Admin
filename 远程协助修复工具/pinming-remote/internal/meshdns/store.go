package meshdns

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type FileStore struct{ Path string }

func (s FileStore) Load() (Journal, error) {
	var j Journal
	b, e := os.ReadFile(s.Path)
	if os.IsNotExist(e) {
		return j, ErrNoJournal
	}
	if e != nil {
		return j, e
	}
	if e = json.Unmarshal(b, &j); e != nil {
		return j, fmt.Errorf("DNS 恢复记录损坏，保留现有保护：%w", e)
	}
	return j, nil
}
func (s FileStore) Save(j Journal) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), "dns-journal-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.Path)
}
func (s FileStore) Clear() error {
	e := os.Remove(s.Path)
	if os.IsNotExist(e) {
		return nil
	}
	return e
}
