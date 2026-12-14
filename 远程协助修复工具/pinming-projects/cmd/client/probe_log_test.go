package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestConnectionLogRetainsSevenCalendarDays(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, time.December, 3, 0, 1, 0, 0, time.FixedZone("local", -8*60*60))
	remove := []string{"connection-2026-11-26.jsonl", "connection-2026-11-26.previous.jsonl"}
	keep := []string{"connection-2026-11-27.jsonl", "connection-2026-11-27.previous.jsonl", "connection-2026-12-03.jsonl",
		"other-2026-11-26.jsonl", "connection-2026-02-29.jsonl", "connection-2026-11-26.jsonl.bak"}
	for _, name := range append(append([]string{}, remove...), keep...) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	otherDir := filepath.Join(dir, "connection-2026-11-24.jsonl")
	if err := os.Mkdir(otherDir, 0o700); err != nil {
		t.Fatal(err)
	}
	w := connectionLogWriter{}
	w.prune(dir, now)
	for _, name := range remove {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("expected expired file %s to be removed, got %v", name, err)
		}
	}
	for _, name := range keep {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected %s to be retained: %v", name, err)
		}
	}
	if info, err := os.Stat(otherDir); err != nil || !info.IsDir() {
		t.Errorf("expected diagnostic-looking directory to be untouched: %v", err)
	}
	w.prune(dir, now.AddDate(0, 0, 1))
	if _, err := os.Stat(filepath.Join(dir, keep[0])); !os.IsNotExist(err) {
		t.Errorf("expected next day's cleanup to remove the previous cutoff, got %v", err)
	}
}

func TestConnectionLogKeepsOneBackup(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, time.December, 3, 0, 1, 0, 0, time.UTC)
	path := filepath.Join(dir, "connection-2026-12-03.jsonl")
	backup := filepath.Join(dir, "connection-2026-12-03.previous.jsonl")
	w := connectionLogWriter{}
	if err := w.append(dir, now, "first"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"second", "third"} {
		if err := os.Truncate(path, connectionLogMaxSize); err != nil {
			t.Fatal(err)
		}
		if err := w.append(dir, now, text); err != nil {
			t.Fatal(err)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "\"third\"\n" {
		t.Fatalf("current log got %q, %v", data, err)
	}
	f, err := os.Open(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil || line != "\"second\"\n" {
		t.Fatalf("backup did not replace the previous rotation: %q, %v", line, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("wanted one current file and one backup, got %v, %v", entries, err)
	}
}

func TestConnectionLogConcurrentJSONLines(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, time.December, 3, 0, 1, 0, 0, time.UTC)
	w := connectionLogWriter{}
	var wg sync.WaitGroup
	const count = 16
	for i := 0; i < count; i++ {
		wg.Go(func() {
			if err := w.append(dir, now, i); err != nil {
				t.Errorf("append: %v", err)
			}
		})
	}
	wg.Wait()
	f, err := os.Open(filepath.Join(dir, "connection-2026-12-03.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	seen := make(map[int]bool)
	for scanner.Scan() {
		var record int
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil || seen[record] {
			t.Fatalf("invalid or duplicate record %q: %v", scanner.Text(), err)
		}
		seen[record] = true
	}
	if err := scanner.Err(); err != nil || len(seen) != count {
		t.Fatalf("expected %d records, got %d, %v", count, len(seen), err)
	}
}
