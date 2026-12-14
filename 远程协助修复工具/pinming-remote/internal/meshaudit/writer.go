// Package meshaudit keeps bounded, restart-persistent connection logs.
package meshaudit

import (
	"os"
	"sync"
)

type Writer struct {
	mu    sync.Mutex
	file  *os.File
	path  string
	limit int64
	size  int64
}

func Open(path string, limit int64) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &Writer{file: f, path: path, limit: limit, size: info.Size()}, nil
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.size > 0 && w.size+int64(len(p)) > w.limit {
		if err := w.file.Close(); err != nil {
			return 0, err
		}
		if err := os.Remove(w.path + ".previous"); err != nil && !os.IsNotExist(err) {
			return 0, err
		}
		if err := os.Rename(w.path, w.path+".previous"); err != nil {
			return 0, err
		}
		f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return 0, err
		}
		w.file, w.size = f, 0
	}
	// exec's copy buffer is bounded; cap even a single oversized write.
	original := len(p)
	if int64(len(p)) > w.limit {
		p = p[len(p)-int(w.limit):]
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	if err != nil {
		return n, err
	}
	return original, nil
}

func (w *Writer) Close() error { w.mu.Lock(); defer w.mu.Unlock(); return w.file.Close() }
