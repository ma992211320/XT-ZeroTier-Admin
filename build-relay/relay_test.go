package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBuildProcess(t *testing.T) {
	if os.Getenv("XT_BUILD_JOB") == "" {
		return
	}
	fmtOutput := "native compiler output: 中文日志\n"
	_, _ = io.WriteString(os.Stdout, fmtOutput)
	if os.Args[len(os.Args)-1] == "timeout" {
		time.Sleep(30 * time.Second)
	}
	if os.Args[len(os.Args)-1] == "failure" {
		os.Exit(17)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("XT_BUILD_OUTPUT"), "installer.txt"), []byte("native artifact\n"), 0600); err != nil {
		os.Exit(18)
	}
	os.Exit(0)
}
func testBroker(t *testing.T) (*broker, Connection, AgentConfig) {
	t.Helper()
	config := ServerConfig{Data: filepath.Join(t.TempDir(), "data"), AdminToken: token(), Workers: []WorkerKey{{ID: "test-worker", Token: token(), Platform: runtime.GOOS}, {ID: "other-worker", Token: token(), Platform: runtime.GOOS}}}
	b, err := newBroker(config)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(b)
	t.Cleanup(server.Close)
	agent := AgentConfig{Connection: Connection{Server: server.URL, Token: config.Workers[0].Token}, ID: "test-worker", Work: t.TempDir(), Recipes: map[string]Recipe{
		"success": {Commands: [][]string{{os.Args[0], "-test.run=TestBuildProcess", "--", "success"}}, Timeout: 10},
		"failure": {Commands: [][]string{{os.Args[0], "-test.run=TestBuildProcess", "--", "failure"}}, Timeout: 10},
		"timeout": {Commands: [][]string{{os.Args[0], "-test.run=TestBuildProcess", "--", "timeout"}}, Timeout: 1},
	}}
	return b, Connection{Server: server.URL, Token: config.AdminToken}, agent
}
func enqueue(t *testing.T, c Connection, recipe, arch string) Job {
	t.Helper()
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "main.txt"), []byte("source snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "source.zip")
	if err := zipSource(source, archive); err != nil {
		t.Fatal(err)
	}
	hash, err := fileSHA(archive)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := c.request(context.Background(), "POST", "/v1/jobs", f, map[string]string{"X-Platform": runtime.GOOS, "X-Recipe": recipe, "X-Arch": arch, "X-SHA256": hash})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var job Job
	if err := json.NewDecoder(r.Body).Decode(&job); err != nil {
		t.Fatal(err)
	}
	return job
}
func claimTest(t *testing.T, c AgentConfig, recipes []string, arch string) *Assignment {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"platform": runtime.GOOS, "arch": arch, "recipes": recipes})
	r, err := shortRequest(c.Connection, "POST", "/v1/claim", bytes.NewReader(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode == 204 {
		return nil
	}
	var a Assignment
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		t.Fatal(err)
	}
	return &a
}
func TestNativeRoundTrip(t *testing.T) {
	for _, recipe := range []string{"success", "failure", "timeout"} {
		t.Run(recipe, func(t *testing.T) {
			b, admin, agent := testBroker(t)
			job := enqueue(t, admin, recipe, runtime.GOARCH)
			a := claimTest(t, agent, []string{recipe}, runtime.GOARCH)
			if a == nil || a.Job.ID != job.ID {
				t.Fatal("job was not assigned")
			}
			if err := buildJob(agent, *a); err != nil {
				t.Fatal(err)
			}
			completed, err := getJob(admin, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			expected := "succeeded"
			if recipe != "success" {
				expected = "failed"
			}
			if completed.Status != expected {
				t.Fatalf("status=%s want=%s", completed.Status, expected)
			}
			output := t.TempDir()
			if err := fetchResult(admin, completed, output); err != nil {
				t.Fatal(err)
			}
			log, err := os.ReadFile(filepath.Join(output, job.ID, "build.log"))
			if err != nil || !bytes.Contains(log, []byte("中文日志")) {
				t.Fatalf("log missing: %v %s", err, log)
			}
			if recipe == "success" {
				data, err := os.ReadFile(filepath.Join(output, job.ID, "artifacts", "installer.txt"))
				if err != nil || string(data) != "native artifact\n" {
					t.Fatal("artifact mismatch", err)
				}
			}
			if err := fetchResult(admin, completed, output); err == nil {
				t.Fatal("existing result overwritten")
			}
			// A repeated upload after a lost acknowledgement must be harmless.
			pendingPath := filepath.Join(agent.Work, job.ID, "pending.json")
			var done pendingResult
			if err := loadJSON(filepath.Join(agent.Work, job.ID, "done.json"), &done); err != nil {
				t.Fatal(err)
			}
			if err := saveJSON(pendingPath, done); err != nil {
				t.Fatal(err)
			}
			if err := uploadPending(agent, filepath.Join(agent.Work, job.ID)); err != nil {
				t.Fatal(err)
			}
			// Restarting the broker preserves completed tasks and checksums.
			reloaded, err := newBroker(b.config)
			if err != nil {
				t.Fatal(err)
			}
			if reloaded.jobs[job.ID].Job.ResultSHA256 != completed.ResultSHA256 {
				t.Fatal("persistent state mismatch")
			}
		})
	}
}
func TestDispatchAndAuthorization(t *testing.T) {
	b, admin, agent := testBroker(t)
	job := enqueue(t, admin, "success", "arm64")
	if a := claimTest(t, agent, []string{"success"}, "amd64"); a != nil {
		t.Fatal("wrong CPU architecture assigned")
	}
	if a := claimTest(t, agent, []string{"unconfigured"}, "arm64"); a != nil {
		t.Fatal("unconfigured recipe assigned")
	}
	a := claimTest(t, agent, []string{"success"}, "arm64")
	if a == nil || a.Job.ID != job.ID {
		t.Fatal("matching job not assigned")
	}
	if _, err := agent.Connection.request(context.Background(), "GET", "/v1/jobs", nil, nil); err == nil {
		t.Fatal("worker accessed admin listing")
	}
	other := Connection{Server: admin.Server, Token: b.config.Workers[1].Token}
	if _, err := other.request(context.Background(), "GET", "/v1/jobs/"+job.ID+"/source", nil, map[string]string{"X-Lease": a.Lease}); err == nil {
		t.Fatal("another worker downloaded source")
	}
	if _, err := agent.Connection.request(context.Background(), "GET", "/v1/jobs/"+job.ID+"/source", nil, map[string]string{"X-Lease": "wrong"}); err == nil {
		t.Fatal("invalid lease accepted")
	}
	unauthorized := Connection{Server: admin.Server, Token: token()}
	if _, err := unauthorized.request(context.Background(), "GET", "/v1/jobs", nil, nil); err == nil {
		t.Fatal("invalid token accepted")
	}
}
func TestExpiredLeaseAcceptsCachedResultWithoutReplaying(t *testing.T) {
	b, admin, agent := testBroker(t)
	job := enqueue(t, admin, "success", runtime.GOARCH)
	a := claimTest(t, agent, []string{"success"}, runtime.GOARCH)
	b.mu.Lock()
	r := b.jobs[job.ID]
	r.Expires = time.Now().Add(-time.Minute)
	err := b.commit(r)
	b.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	status, err := getJob(admin, job.ID)
	if err != nil || status.Status != "failed" {
		t.Fatal("expired lease not reported", err)
	}
	if a := claimTest(t, agent, []string{"success"}, runtime.GOARCH); a != nil {
		t.Fatal("expired task replayed")
	}
	dir := filepath.Join(agent.Work, job.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "build.log"), []byte("cached log"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := makeResult(*a, dir, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := recoverResults(agent); err != nil {
		t.Fatal(err)
	}
	status, err = getJob(admin, job.ID)
	if err != nil || status.Status != "succeeded" {
		t.Fatal("cached result not returned", err)
	}
}
func TestInterruptedAgentReturnsFailureLog(t *testing.T) {
	_, admin, agent := testBroker(t)
	job := enqueue(t, admin, "success", runtime.GOARCH)
	a := claimTest(t, agent, []string{"success"}, runtime.GOARCH)
	dir := filepath.Join(agent.Work, job.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := saveJSON(filepath.Join(dir, "assignment.json"), a); err != nil {
		t.Fatal(err)
	}
	if err := recoverResults(agent); err != nil {
		t.Fatal(err)
	}
	status, err := getJob(admin, job.ID)
	if err != nil || status.Status != "failed" || status.ResultSHA256 == "" {
		t.Fatal("interrupted task did not return failure log", err)
	}
}
func TestUnsafeArchives(t *testing.T) {
	for _, name := range []string{"../escape", "/absolute", "C:/drive", "a\\b", "CON.txt", "a./b", "a/../b", "a\nfile"} {
		t.Run(strings.ReplaceAll(name, "/", "_"), func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "bad.zip")
			if err := writeArchive(file, func(z *zip.Writer) error {
				w, err := z.Create(name)
				if err != nil {
					return err
				}
				_, err = w.Write([]byte("x"))
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := validateZip(file); err == nil {
				t.Fatal("unsafe archive accepted", name)
			}
		})
	}
	for _, names := range [][]string{{"A.txt", "a.txt"}, {"file", "file/child"}} {
		file := filepath.Join(t.TempDir(), "bad.zip")
		if err := writeArchive(file, func(z *zip.Writer) error {
			for _, name := range names {
				if _, err := z.Create(name); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := validateZip(file); err == nil {
			t.Fatal("ambiguous archive accepted")
		}
	}
}
func TestSourceChecksumAndHTTPS(t *testing.T) {
	_, admin, _ := testBroker(t)
	if _, err := admin.request(context.Background(), "POST", "/v1/jobs", strings.NewReader("invalid"), map[string]string{"X-Platform": runtime.GOOS, "X-Recipe": "success", "X-SHA256": "wrong"}); err == nil {
		t.Fatal("checksum mismatch accepted")
	}
	if err := (Connection{Server: "http://example.com", Token: token()}).validate(); err == nil {
		t.Fatal("remote plain HTTP accepted")
	}
	if err := (Connection{Server: "http://127.0.0.1:8787", Token: token()}).validate(); err != nil {
		t.Fatal(err)
	}
}
func TestSubmitWaitDownloadsAutomatically(t *testing.T) {
	_, admin, agent := testBroker(t)
	configPath := filepath.Join(t.TempDir(), "submit.json")
	if err := saveJSON(configPath, admin); err != nil {
		t.Fatal(err)
	}
	source, output := t.TempDir(), t.TempDir()
	result := make(chan error, 1)
	go func() {
		for i := 0; i < 100; i++ {
			body, _ := json.Marshal(map[string]any{"platform": runtime.GOOS, "arch": runtime.GOARCH, "recipes": []string{"success"}})
			r, err := shortRequest(agent.Connection, "POST", "/v1/claim", bytes.NewReader(body), nil)
			if err != nil {
				result <- err
				return
			}
			if r.StatusCode != http.StatusNoContent {
				var a Assignment
				err := json.NewDecoder(r.Body).Decode(&a)
				r.Body.Close()
				if err != nil {
					result <- err
					return
				}
				result <- buildJob(agent, a)
				return
			}
			r.Body.Close()
			time.Sleep(50 * time.Millisecond)
		}
		result <- context.DeadlineExceeded
	}()
	if err := submitMain([]string{"--config", configPath, "--source", source, "--platform", runtime.GOOS, "--recipe", "success", "--wait", "--timeout", "15", "--output", output}); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(output, "job-*", "artifacts", "installer.txt"))
	if err != nil || len(files) != 1 {
		t.Fatal("automatic return failed", files, err)
	}
}
func TestExclusiveProcessLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	unlock, err := lockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lockFile(path); err == nil {
		second()
		t.Fatal("second lock accepted")
	}
	unlock()
	third, err := lockFile(path)
	if err != nil {
		t.Fatal("lock not released", err)
	}
	third()
}

func TestSourceSnapshotExcludesOwnArchiveAndPrivateMetadata(t *testing.T) {
	source := t.TempDir()
	for _, name := range []string{"main.txt", ".git", ".env", ".env.production"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(source, "snapshot.zip")
	if err := zipSource(source, archive); err != nil {
		t.Fatal(err)
	}
	r, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 1 || r.File[0].Name != "main.txt" {
		t.Fatalf("unexpected snapshot entries: %v", r.File)
	}
}
