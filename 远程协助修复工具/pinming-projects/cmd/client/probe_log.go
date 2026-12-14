package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/winui"
)

const (
	connectionLogDate    = "2006-01-02"
	connectionLogPrefix  = "connection-"
	connectionLogMaxSize = 8 * 1024 * 1024
)

var connectionLog connectionLogWriter

type connectionLogWriter struct {
	mu        sync.Mutex
	prunedDay string
}

func connectionLogDir() string {
	return filepath.Join(filepath.Dir(winui.ClientLogPath()), "connection-diagnostics")
}

func appendConnectionLog(record any) {
	_ = connectionLog.append(connectionLogDir(), time.Now(), record)
}

func cleanConnectionLogs() {
	connectionLog.mu.Lock()
	defer connectionLog.mu.Unlock()
	connectionLog.prune(connectionLogDir(), time.Now())
}

func (w *connectionLogWriter) append(dir string, now time.Time, record any) error {
	line, err := json.Marshal(record)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if len(line) > connectionLogMaxSize {
		return fmt.Errorf("connection log record exceeds file size limit")
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	w.prune(dir, now)
	base := filepath.Join(dir, connectionLogPrefix+now.Format(connectionLogDate))
	path := base + ".jsonl"
	size, err := connectionLogFileSize(path)
	if err != nil {
		return err
	}
	if size+int64(len(line)) > connectionLogMaxSize {
		backup := base + ".previous.jsonl"
		if _, err := connectionLogFileSize(backup); err != nil {
			return err
		}
		if err := os.Rename(path, backup); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}

func connectionLogFileSize(path string) (int64, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("connection log path is not a regular file")
	}
	return info.Size(), nil
}

// prune is called with the writer lock held. Dates are local calendar days.
func (w *connectionLogWriter) prune(dir string, now time.Time) {
	day := now.Format(connectionLogDate)
	if w.prunedDay == day {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -6).Format(connectionLogDate)
	pruned := true
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		stem, ok := strings.CutSuffix(entry.Name(), ".jsonl")
		if !ok {
			continue
		}
		date, ok := strings.CutPrefix(strings.TrimSuffix(stem, ".previous"), connectionLogPrefix)
		if !ok || date >= cutoff {
			continue
		}
		if parsed, err := time.Parse(connectionLogDate, date); err == nil && parsed.Format(connectionLogDate) == date {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !os.IsNotExist(err) {
				pruned = false // Retry if a file is temporarily in use.
			}
		}
	}
	if pruned {
		w.prunedDay = day
	}
}
