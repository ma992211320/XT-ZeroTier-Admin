// Package meshwake preserves wake requests made while a watcher is busy.
package meshwake

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"time"
)

// Snapshot must be taken before work, so a save during that work is not lost.
func Snapshot(path string) []byte {
	value, _ := os.ReadFile(path)
	return value
}

func Signal(path string) error {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(time.Now().UTC().Format(time.RFC3339Nano)+"/"+hex.EncodeToString(nonce[:])), 0600)
}

// Wait returns immediately for a pending request, or polls until timeout.
// Requests are not deleted, so a newer writer cannot be erased by a reader.
func Wait(path string, observed []byte, timeout, poll time.Duration) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		if !bytes.Equal(Snapshot(path), observed) {
			return
		}
		select {
		case <-deadline.C:
			return
		case <-ticker.C:
		}
	}
}
