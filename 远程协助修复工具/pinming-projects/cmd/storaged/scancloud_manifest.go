package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"pinming-projects/internal/cloudio"
)

// Keep the existing JSON format. Streaming each entry avoids a second in-memory
// copy of both the encoded document and its decoded file list.
func writeScanManifest(name, snapshot, binding string, files []scanCloudFile) error {
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), "scan-manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	buf := bufio.NewWriterSize(f, 64<<10)
	head, err := json.Marshal(struct{ Snapshot, Binding string }{snapshot, binding})
	if err != nil {
		return err
	}
	buf.Write(head[:len(head)-1])
	buf.WriteString(`,"Entries":[`)
	enc := json.NewEncoder(buf)
	for i := range files {
		if i != 0 {
			buf.WriteByte(',')
		}
		if err := enc.Encode(&files[i]); err != nil {
			return err
		}
	}
	buf.WriteString("]}\n")
	if err := buf.Flush(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

// Files and the on-disk entries are both sorted. Merge them without a path map.
// Only a fully decoded manifest for the website's active snapshot can supply IDs.
func applyScanManifest(name, snapshot, binding string, files []scanCloudFile) (valid, identical bool) {
	return matchScanManifest(context.Background(), name, snapshot, binding, files)
}

func matchScanManifest(ctx context.Context, name, snapshot, binding string, files []scanCloudFile) (valid, identical bool) {
	matched, next := 0, 0
	all := true
	_, err := visitScanManifest(ctx, name, snapshot, &binding, func(entry scanCloudFile) error {
		for next < len(files) && files[next].Path < entry.Path {
			next++
		}
		if next < len(files) && sameScanFile(files[next], entry) && (entry.Dir || entry.FileID > 0) {
			files[next].FileID = entry.FileID
			matched++
			next++
		} else {
			all = false
		}
		return nil
	})
	if err != nil {
		for i := range files {
			files[i].FileID = 0
		}
		return false, false
	}
	return true, all && matched == len(files)
}

// A manifest becomes evidence only after its ordered entries and end of file
// have been validated. Callers must discard callback effects on error.
func visitScanManifest(ctx context.Context, name, snapshot string, expectedBinding *string, visit func(scanCloudFile) error) (string, error) {
	invalid := errors.New("本地扫描清单不完整或与活动版本不匹配")
	if snapshot == "" {
		return "", invalid
	}
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	dec := json.NewDecoder(bufio.NewReaderSize(cloudio.Reader(ctx, f), 64<<10))
	token := func(want any) bool {
		got, err := dec.Token()
		return err == nil && got == want
	}
	var got, binding string
	if !token(json.Delim('{')) || !token("Snapshot") || dec.Decode(&got) != nil || got != snapshot ||
		!token("Binding") || dec.Decode(&binding) != nil || (expectedBinding != nil && binding != *expectedBinding) || !token("Entries") {
		return "", invalid
	}
	// Old releases could write null for an empty directory.
	start, err := dec.Token()
	if err != nil || (start != nil && start != json.Delim('[')) {
		return "", invalid
	}
	last := ""
	if start != nil {
		var entry scanCloudFile
		for dec.More() {
			entry = scanCloudFile{}
			if dec.Decode(&entry) != nil || entry.Path <= last {
				return "", invalid
			}
			last = entry.Path
			if err := visit(entry); err != nil {
				return "", err
			}
		}
		if !token(json.Delim(']')) {
			return "", invalid
		}
	}
	if !token(json.Delim('}')) {
		return "", invalid
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return "", invalid
	}
	return binding, nil
}
