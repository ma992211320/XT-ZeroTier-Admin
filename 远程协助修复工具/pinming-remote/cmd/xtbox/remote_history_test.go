package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteConnectArgs(t *testing.T) {
	args, err := remoteConnectArgs("123 456 789", "consent", "", "file")
	if err != nil || len(args) != 2 || args[0] != "--file-transfer" || args[1] != "123456789" {
		t.Fatal(args, err)
	}
	args, err = remoteConnectArgs("123456789", "password", "", "desktop")
	if err != nil || len(args) != 2 || args[0] != "--connect" {
		t.Fatal(args, err)
	}
	for _, c := range [][4]string{{"--service", "consent", "", "desktop"}, {"123456789", "consent", "", "shell"}, {"123456789", "password", "secret88", "desktop"}, {"123456789", "unknown", "", "file"}} {
		if _, err = remoteConnectArgs(c[0], c[1], c[2], c[3]); err == nil {
			t.Fatal(c)
		}
	}
}
func TestRemoteHistoryDoesNotStoreCredentials(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.json")
	if err := recordRemoteAttempt(p, "123456789", "desktop"); err != nil {
		t.Fatal(err)
	}
	if err := favoriteRemote(p, "123456789", true); err != nil {
		t.Fatal(err)
	}
	if err := recordRemoteAttempt(p, "123456789", "file"); err != nil {
		t.Fatal(err)
	}
	peers, err := loadRemoteHistory(p)
	if err != nil || len(peers) != 1 || !peers[0].Favorite || peers[0].Kind != "file" {
		t.Fatal(peers, err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "password") || strings.Contains(string(b), "connected") {
		t.Fatal(string(b))
	}
	if err := favoriteRemote(p, "987654321", true); err == nil {
		t.Fatal("unknown favorite accepted")
	}
}
