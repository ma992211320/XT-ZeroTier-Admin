package main

import (
	"bytes"
	"crypto/sha512"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRangeCacheResumesAndChecksCompleteHash(t *testing.T) {
	data := bytes.Repeat([]byte("verified tool bytes"), 350000)
	hash := fmt.Sprintf("%x", sha512.Sum512(data))
	var firstPart atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int64
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if start == 0 && end > 0 {
			firstPart.Add(1)
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.WriteHeader(206)
		w.Write(data[start : end+1])
	}))
	defer server.Close()
	root := t.TempDir()
	cache := filepath.Join(root, ".xt-assets", hash)
	os.MkdirAll(cache, 0700)
	os.WriteFile(filepath.Join(cache, "0"), data[:4<<20], 0600)
	output := filepath.Join(root, "asset.zip")
	if err := downloadRanges(server.Client(), server.URL, hash, output); err != nil {
		t.Fatal(err)
	}
	received, _ := os.ReadFile(output)
	if !bytes.Equal(data, received) || firstPart.Load() != 0 {
		t.Fatal("existing verified-length chunk was not reused")
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("range material left after successful join")
	}
	wrong := strings.Repeat("0", 128)
	if err := downloadRanges(server.Client(), server.URL, wrong, filepath.Join(root, "wrong.zip")); err == nil {
		t.Fatal("wrong official SHA512 accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "wrong.zip")); !os.IsNotExist(err) {
		t.Fatal("unverified final output exists")
	}
}
func TestWrongRangeAndTruncatedResponsesAreRejected(t *testing.T) {
	for _, wrongMetadata := range []bool{true, false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			end := "2"
			if wrongMetadata {
				end = "9"
			}
			w.Header().Set("Content-Range", "bytes 0-"+end+"/3")
			w.Header().Set("Content-Length", strconv.Itoa(1))
			w.WriteHeader(206)
			w.Write([]byte("x"))
		}))
		output := filepath.Join(t.TempDir(), "part")
		if err := downloadRange(server.Client(), server.URL, output, 0, 2, 3); err == nil {
			t.Fatal("bad range accepted")
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Fatal("bad part retained")
		}
		server.Close()
	}
}
