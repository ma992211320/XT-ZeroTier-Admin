package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
	"testing"
	"time"
)

func TestScanManifestCompatibilityAndIncompleteData(t *testing.T) {
	name := filepath.Join(t.TempDir(), "manifest")
	base := []scanCloudFile{{Path: "a", Size: 1, Change: "original", FileID: 25}, {Path: "b", Dir: true}, {Path: "c", Change: "new", FileID: 26}}
	for _, oldFormat := range []bool{true, false} {
		var err error
		if oldFormat {
			err = writeScanJSON(name, scanCloudManifest{Snapshot: "snap", Binding: "binding", Entries: base})
		} else {
			err = writeScanManifest(name, "snap", "binding", base)
		}
		if err != nil {
			t.Fatal(err)
		}
		files := append([]scanCloudFile(nil), base...)
		for i := range files {
			files[i].FileID = 0
		}
		if ok, same := applyScanManifest(name, "different", "binding", files); ok || same || files[0].FileID != 0 {
			t.Fatal("wrong active snapshot")
		}
		if ok, _ := applyScanManifest(name, "snap", "another", files); ok {
			t.Fatal("wrong root")
		}
		if ok, same := applyScanManifest(name, "snap", "binding", files); !ok || !same || files[0].FileID != 25 {
			t.Fatal("lost matching file")
		}
		files[2].Change = "same-size replacement"
		files[2].FileID = 0
		if ok, same := applyScanManifest(name, "snap", "binding", files); !ok || same || files[0].FileID != 25 || files[2].FileID != 0 {
			t.Fatal("wrong incremental reuse")
		}
		f, err := os.OpenFile(name, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString("!")
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if ok, same := applyScanManifest(name, "snap", "binding", files); ok || same || files[0].FileID != 0 {
			t.Fatal("reused partial manifest")
		}
	}
}

func TestScanCommitLostResponseRecoversWithoutNewBatch(t *testing.T) {
	for _, confirmImmediately := range []bool{false, true} {
		t.Run(fmt.Sprint(confirmImmediately), func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			src := t.TempDir()
			if err = os.WriteFile(filepath.Join(src, "example"), []byte("example"), 0600); err != nil {
				t.Fatal(err)
			}
			sh, err := st.CreateScanShare("test", src)
			if err != nil {
				t.Fatal(err)
			}
			const snap = "0123456789abcdef0123456789abcdef"
			begins, inits := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch filepath.Base(r.URL.Path) {
				case "begin":
					begins++
					io.WriteString(w, `{"ok":true,"data":{"snapshot":"`+snap+`"}}`)
				case "entries":
					io.WriteString(w, `{"ok":true}`)
				case "init":
					inits++
					io.WriteString(w, `{"ok":true,"data":{"file_id":7,"done":true}}`)
				case "commit":
					http.Error(w, "connection closed before confirmation", 502)
				case "retain":
					if confirmImmediately {
						fmt.Fprintf(w, `{"ok":true,"data":{"enabled":true,"active_snapshots":{"%s":"%s"}}}`, sh.ID, snap)
					} else {
						http.Error(w, "network unavailable", 503)
					}
				default:
					t.Errorf("unexpected upload or request %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			api := &pmcloud.Storage{API: pmcloud.API{Base: server.URL, HTTP: server.Client()}}
			rt := &Runtime{st: st}
			err = rt.syncScanShare(context.Background(), api, sh.ID, "")
			if (err == nil) != confirmImmediately {
				t.Fatalf("unexpected initial result %v", err)
			}
			var progress ScanCloudProgress
			if err := readScanJSON(scanCloudFilePath(st.Root(), sh.ID, "status"), &progress); err != nil {
				t.Fatal(err)
			}
			if (progress.State == "ready") != confirmImmediately {
				t.Fatal("unconfirmed success")
			}
			active, expected := "", "unsynced"
			if confirmImmediately {
				active, expected = snap, "synced"
			}
			page := readScanPage(t, st.Root(), sh.ID, active, "all", "", "", 5)
			if len(page.Rows) != 1 || page.Rows[0].Path != "example" || page.Rows[0].Status != expected {
				t.Fatalf("service detail publication: %+v", page)
			}
			rt = &Runtime{st: st}
			if err := rt.syncScanShare(context.Background(), api, sh.ID, snap); err != nil {
				t.Fatal(err)
			}
			if begins != 1 || inits != 1 {
				t.Fatalf("repeated full registration: begin %d, init %d", begins, inits)
			}
			if err := readScanJSON(scanCloudFilePath(st.Root(), sh.ID, "status"), &progress); err != nil || progress.State != "ready" || progress.Snapshot != snap {
				t.Fatal("did not recover")
			}
		})
	}
}

func BenchmarkScanManifestReuse210500(b *testing.B) {
	files := make([]scanCloudFile, 210500)
	for i := range files {
		files[i] = scanCloudFile{Path: fmt.Sprintf("demo/%04d/project-report-%06d.pdf", i/100, i), Size: 1024, MTimeNS: time.Unix(1600000000, 0).UnixNano(), Change: fmt.Sprintf("0000:a:%x:1234567", i), FileID: int64(i) + 1}
	}
	name := filepath.Join(b.TempDir(), "manifest")
	if err := writeScanManifest(name, "snapshot", "binding", files); err != nil {
		b.Fatal(err)
	}
	files[len(files)-1].Change = "replacement"
	b.Run("CS1.0.49", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			var old scanCloudManifest
			if err := readScanJSON(name, &old); err != nil {
				b.Fatal(err)
			}
			prior := make(map[string]scanCloudFile)
			for _, entry := range old.Entries {
				prior[entry.Path] = entry
			}
			for i := range files {
				f := &files[i]
				f.FileID = 0
				if prev, ok := prior[f.Path]; ok && sameScanFile(*f, prev) {
					f.FileID = prev.FileID
				}
			}
		}
	})
	b.Run("stream", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if ok, same := applyScanManifest(name, "snapshot", "binding", files); !ok || same {
				b.Fatal("unexpected comparison")
			}
		}
	})
}
