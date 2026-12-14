package scansync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testSource struct {
	snapshot Snapshot
	contents map[string]string
	err      error
	openErr  error
	opened   []string
	before   func()
}

func (s *testSource) Snapshot(context.Context, Config) (Snapshot, error) {
	return s.snapshot, s.err
}

func (s *testSource) OpenDownload(_ context.Context, id string) (io.ReadCloser, int64, error) {
	if s.before != nil {
		s.before()
	}
	s.opened = append(s.opened, id)
	if s.openErr != nil {
		return nil, 0, s.openErr
	}
	return io.NopCloser(strings.NewReader(s.contents[id])), -1, nil
}

type syncFixture struct {
	t      *testing.T
	cfg    Config
	db     string
	source testSource
}

func newFixture(t *testing.T) *syncFixture {
	return &syncFixture{
		t:      t,
		cfg:    Config{LocalDir: t.TempDir(), Rules: map[string]bool{"": true}},
		db:     filepath.Join(t.TempDir(), "同步记录.sqlite"),
		source: testSource{snapshot: Snapshot{Binding: "storage-directory", AllowDeletes: true}, contents: map[string]string{}},
	}
}

func (f *syncFixture) remote(path, content, stamp string) {
	id := path + "#" + stamp
	f.source.contents[id] = content
	f.source.snapshot.Files = append(f.source.snapshot.Files, Entry{ID: id, Path: path, Size: int64(len(content)), ModifiedAt: stamp})
}

func (f *syncFixture) run(downloaded, removed, conflicts int) {
	f.t.Helper()
	got, err := Run(context.Background(), &f.source, f.cfg, f.db)
	want := Result{Downloaded: downloaded, Removed: removed, Conflicts: conflicts, AllowDeletes: f.source.snapshot.AllowDeletes && f.source.snapshot.Binding != ""}
	if err != nil || got != want {
		f.t.Fatalf("run = %+v, %v, want %+v", got, err, want)
	}
}

func (f *syncFixture) write(rel, contents string) {
	f.t.Helper()
	path := filepath.Join(f.cfg.LocalDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *syncFixture) check(rel, contents string) {
	f.t.Helper()
	body, err := os.ReadFile(filepath.Join(f.cfg.LocalDir, filepath.FromSlash(rel)))
	if err != nil || string(body) != contents {
		f.t.Fatalf("%s: got %q, %v; want %q", rel, body, err, contents)
	}
}

func (f *syncFixture) absent(rel string) {
	f.t.Helper()
	if _, err := os.Lstat(filepath.Join(f.cfg.LocalDir, filepath.FromSlash(rel))); !errors.Is(err, os.ErrNotExist) {
		f.t.Fatalf("%s should be absent; got %v", rel, err)
	}
}

func TestDownloadUpdateRestoreAndRemove(t *testing.T) {
	f := newFixture(t)
	f.remote("档案/计划.txt", "OLD", "1")
	f.source.snapshot.Dirs = []string{"档案", "空目录"}
	f.write("档案/解压的文件.txt", "local")
	f.run(1, 0, 0)
	f.check("档案/计划.txt", "OLD")
	if info, err := os.Stat(filepath.Join(f.cfg.LocalDir, "空目录")); err != nil || !info.IsDir() {
		t.Fatalf("empty folder: %v, %v", info, err)
	}
	f.run(0, 0, 0)
	if err := os.Remove(filepath.Join(f.cfg.LocalDir, "档案", "计划.txt")); err != nil {
		t.Fatal(err)
	}
	f.run(1, 0, 0)
	f.source.snapshot.Files = nil
	f.remote("档案/计划.txt", "NEW", "2")
	f.run(1, 0, 0)
	f.check("档案/计划.txt", "NEW")
	f.source.snapshot.Files = nil
	f.run(0, 1, 0)
	f.absent("档案/计划.txt")
	f.check("档案/解压的文件.txt", "local")
}

func TestKeepDeletedAndExcludeChildren(t *testing.T) {
	f := newFixture(t)
	f.cfg.Rules = map[string]bool{"": true, "Archive": false, "archive/Subset": true}
	f.remote("archive/other.txt", "disabled", "1")
	f.remote("ARCHIVE/subset/file.txt", "enabled", "1")
	f.remote("single.txt", "keep", "1")
	f.run(2, 0, 0)
	f.absent("archive/other.txt")
	f.check("ARCHIVE/subset/file.txt", "enabled")

	f.cfg.KeepDeleted = true
	f.source.snapshot.Files = nil
	f.run(0, 0, 0)
	f.cfg.KeepDeleted = false
	f.run(0, 0, 0)
	f.check("single.txt", "keep")
	f.check("ARCHIVE/subset/file.txt", "enabled")

	f.remote("latest/gone.txt", "retain while disabled", "1")
	f.run(1, 0, 0)
	f.cfg.Rules["latest"] = false
	f.source.snapshot.Files = nil
	f.run(0, 0, 0)
	f.check("latest/gone.txt", "retain while disabled")
	f.cfg.Rules["latest"] = true
	f.run(0, 1, 0)
	f.absent("latest/gone.txt")
}

func TestTrustedSnapshotRequiredForDeletion(t *testing.T) {
	f := newFixture(t)
	f.remote("file.txt", "data", "1")
	f.run(1, 0, 0)

	f.source.snapshot.Files = nil
	f.source.err = errors.New("source disappeared")
	f.source.snapshot.Dirs = []string{"unexpected"}
	if _, err := Run(context.Background(), &f.source, f.cfg, f.db); err != f.source.err {
		t.Fatalf("snapshot error: %v", err)
	}
	f.absent("unexpected")
	f.check("file.txt", "data")

	f.source.err = nil
	f.source.snapshot.AllowDeletes = false
	f.run(0, 0, 0)
	f.check("file.txt", "data")

	f.source.snapshot.AllowDeletes = true
	f.remote("A.txt", "one", "1")
	f.remote("a.TXT", "two", "1")
	if _, err := Run(context.Background(), &f.source, f.cfg, f.db); err == nil {
		t.Fatal("accepted ambiguous file names")
	}
	f.absent("A.txt")
	f.check("file.txt", "data")

	f.source.snapshot.Files = nil
	f.run(0, 1, 0)
	f.absent("file.txt")
}

func TestLocalConflictAndInterruptedDownloadPreserveData(t *testing.T) {
	f := newFixture(t)
	f.remote("existing.txt", "server", "1")
	f.remote("tracked.txt", "before", "1")
	f.remote("edited.txt", "same", "1")
	f.write("existing.txt", "local")
	f.run(2, 0, 1)
	f.write("edited.txt", "edit")
	f.check("existing.txt", "local")

	f.source.snapshot.Files = nil
	f.remote("tracked.txt", "change", "2")
	f.remote("edited.txt", "data", "2")
	for _, entry := range f.source.snapshot.Files {
		if entry.Path == "tracked.txt" {
			f.source.contents[entry.ID] = "cut"
		}
	}
	got, err := Run(context.Background(), &f.source, f.cfg, f.db)
	if err == nil || got.Downloaded != 0 || got.Conflicts != 1 {
		t.Fatalf("short download: %+v, %v", got, err)
	}
	f.check("tracked.txt", "before")
	f.check("edited.txt", "edit")
	if matches, _ := filepath.Glob(filepath.Join(f.cfg.LocalDir, stagingPrefix+"*")); len(matches) != 0 {
		t.Fatalf("temporary file remains: %v", matches)
	}

	f.source.snapshot.Files = nil
	f.run(0, 1, 1)
	f.check("edited.txt", "edit")
	f.check("existing.txt", "local")
	f.absent("tracked.txt")
}

func TestConcurrentLocalCreationIsNotOverwritten(t *testing.T) {
	f := newFixture(t)
	f.remote("file.txt", "remote", "1")
	f.source.before = func() { f.write("file.txt", "created while downloading") }
	f.run(0, 0, 1)
	f.check("file.txt", "created while downloading")
	f.source.snapshot.Files = nil
	f.run(0, 0, 0)
	f.check("file.txt", "created while downloading")
}

func TestManagedFileCanBeReplacedByRemoteDirectory(t *testing.T) {
	f := newFixture(t)
	f.remote("old.txt", "old", "1")
	f.run(1, 0, 0)
	f.source.snapshot.Files = nil
	f.source.snapshot.Dirs = []string{"old.txt"}
	f.remote("old.txt/new.txt", "new", "2")
	f.run(1, 1, 0)
	f.check("old.txt/new.txt", "new")
}

func TestNoLocalSymbolicLinkTraversal(t *testing.T) {
	f := newFixture(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(f.cfg.LocalDir, "link")); err != nil {
		t.Skipf("cannot make symlink: %v", err)
	}
	f.remote("link/file.txt", "remote", "1")
	got, err := Run(context.Background(), &f.source, f.cfg, f.db)
	if got.Downloaded != 0 || (err == nil && got.Conflicts == 0) {
		t.Fatalf("symlink: %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(outside, "file.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside file check: %v", err)
	}
}

func TestRecoverPublishedDownloadBeforeManifestCommit(t *testing.T) {
	f := newFixture(t)
	f.remote("pending.txt", "data", "1")
	hash := sha256.Sum256([]byte("data"))
	pending := pendingFile{
		fileRecord: fileRecord{path: "pending.txt", size: 4, modifiedAt: "1"},
		temp:       stagingPrefix + strings.Repeat("a", 32) + stagingSuffix,
	}
	db, err := openManifest(f.db, f.cfg.LocalDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := beginPending(db, pending); err != nil {
		t.Fatal(err)
	}
	if err := savePendingHash(db, hex.EncodeToString(hash[:])); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	f.write(pending.temp, "data")
	root, err := os.OpenRoot(f.cfg.LocalDir)
	if err != nil {
		t.Fatal(err)
	}
	err = publishNew(root, pending.temp, pending.path)
	root.Close()
	if err != nil {
		t.Fatal(err)
	}
	f.run(0, 0, 0)
	f.absent(pending.temp)
	f.check("pending.txt", "data")
	f.source.snapshot.Files = nil
	f.run(0, 1, 0)
}

func TestCaseInsensitiveFolderRulesAndInvalidNames(t *testing.T) {
	cfg := Config{Rules: map[string]bool{"": true, "Root": false, "Root/Sub": true}}
	if cfg.Enabled("root") || cfg.Enabled("ROOt/sibling") || !cfg.Enabled("root/suB/deeper") || !cfg.ShouldVisit("ROOT") {
		t.Fatal("unexpected effective folder rules")
	}
	for _, name := range []string{"../x", "A//B", "CON.txt", "COM¹.log", "folder./file", "folder /file", "/root", "bad:name"} {
		if _, err := FolderPath(name); err == nil {
			t.Errorf("accepted invalid path %q", name)
		}
	}
}

func TestSourceRebindLeavesPreviousCopiesAndAllowsNewTarget(t *testing.T) {
	f := newFixture(t)
	f.remote("tracked.txt", "old", "1")
	f.remote("old-only.txt", "preserve", "1")
	f.run(2, 0, 0)

	f.source.snapshot.Binding = "different-directory"
	f.source.snapshot.Files = nil
	f.source.snapshot.Dirs = []string{"new"}
	f.remote("tracked.txt", "new", "2")
	f.remote("new/file.txt", "new file", "2")
	got, err := Run(context.Background(), &f.source, f.cfg, f.db)
	if err == nil || !strings.Contains(err.Error(), "已更换此共享的扫描目录") || got != (Result{}) {
		t.Fatalf("source rebind: %+v, %v", got, err)
	}
	f.check("tracked.txt", "old")
	f.check("old-only.txt", "preserve")
	f.absent("new")

	f.cfg.LocalDir = t.TempDir()
	f.db = filepath.Join(t.TempDir(), "fresh.sqlite")
	f.run(2, 0, 0)
	f.check("tracked.txt", "new")
	f.check("new/file.txt", "new file")
}

func TestLegacySourceCanDownloadWithoutMirroringDeletion(t *testing.T) {
	f := newFixture(t)
	f.source.snapshot.Binding = ""
	f.remote("legacy.txt", "legacy", "1")
	f.run(1, 0, 0)
	f.source.snapshot.Files = nil
	f.run(0, 0, 0)
	f.check("legacy.txt", "legacy")
}

func TestSourceUnavailableStopsOtherDownloads(t *testing.T) {
	f := newFixture(t)
	f.remote("one.txt", "one", "1")
	f.remote("two.txt", "two", "1")
	f.source.openErr = errors.Join(ErrSourceUnavailable, errors.New("connection closed"))
	got, err := Run(context.Background(), &f.source, f.cfg, f.db)
	if !errors.Is(err, ErrSourceUnavailable) || got.Downloaded != 0 || len(f.source.opened) != 1 {
		t.Fatalf("disconnected sync: %+v, %v, attempted %v", got, err, f.source.opened)
	}
	f.absent("one.txt")
	f.absent("two.txt")

	f.source.openErr = nil
	f.run(2, 0, 0)
}
