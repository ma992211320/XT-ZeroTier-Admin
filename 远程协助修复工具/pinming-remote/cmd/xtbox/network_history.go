package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var networkHistoryMu sync.Mutex
var networkActionMu sync.Mutex

func networkHistoryPath() string { return filepath.Join(dataDir(), "left-networks.json") }
func readNetworkHistory() []networkItem {
	var items []networkItem
	b, err := os.ReadFile(networkHistoryPath())
	if err != nil || json.Unmarshal(b, &items) != nil {
		return []networkItem{}
	}
	out := []networkItem{}
	seen := map[string]bool{}
	for _, n := range items {
		n.ID = strings.ToLower(n.ID)
		if !validNetworkID(n.ID) || seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		n.Addresses = nil
		n.MAC = ""
		n.Paused = false
		n.CanPause = false
		n.Status = "LEFT"
		out = append(out, n)
		if len(out) >= 50 {
			break
		}
	}
	return out
}

// Keep names and IDs only: a former IP must never look like a current assignment.
func leftNetworks(joined []networkItem) []networkItem {
	networkHistoryMu.Lock()
	defer networkHistoryMu.Unlock()
	active := map[string]bool{}
	for _, n := range joined {
		active[strings.ToLower(n.ID)] = true
	}
	out := []networkItem{}
	for _, n := range readNetworkHistory() {
		if !active[n.ID] {
			out = append(out, n)
		}
	}
	return out
}
func updateNetworkHistory(item networkItem, left bool) error {
	networkHistoryMu.Lock()
	defer networkHistoryMu.Unlock()
	item.ID = strings.ToLower(item.ID)
	if !validNetworkID(item.ID) {
		return os.ErrInvalid
	}
	out := []networkItem{}
	if left {
		item.Status = "LEFT"
		item.Addresses = nil
		item.MAC = ""
		item.Paused = false
		item.CanPause = false
		out = append(out, item)
	}
	for _, n := range readNetworkHistory() {
		if n.ID != item.ID && len(out) < 50 {
			out = append(out, n)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dataDir(), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dataDir(), "left-networks-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, networkHistoryPath())
}
