package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type HealthReport struct {
	Platform    string          `json:"platform"`
	Arch        string          `json:"arch"`
	Hostname    string          `json:"hostname,omitempty"`
	Status      string          `json:"status"`
	Checked     time.Time       `json:"checked"`
	Error       string          `json:"error,omitempty"`
	Environment json.RawMessage `json:"environment,omitempty"`
	Log         string          `json:"log,omitempty"`
}
type CachedTool struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

func (b *broker) loadHealthAndTools() error {
	dir := filepath.Join(b.config.Data, "worker-health")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, worker := range b.config.Workers {
		var report HealthReport
		if err := loadJSON(filepath.Join(dir, worker.ID+".json"), &report); err == nil {
			b.health[worker.ID] = report
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if b.config.Tools == "" {
		return nil
	}
	var tools []CachedTool
	if err := loadJSON(filepath.Join(b.config.Tools, "tools.json"), &tools); err != nil {
		return err
	}
	for _, tool := range tools {
		if !identifier.MatchString(tool.File) || len(tool.SHA256) != 64 {
			return errors.New("invalid cached tool manifest")
		}
		path := filepath.Join(b.config.Tools, tool.File)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("cached tool must be a regular file")
		}
		hash, err := fileSHA(path)
		if err != nil {
			return err
		}
		if !same(hash, tool.SHA256) {
			return errors.New("cached tool checksum mismatch: " + tool.File)
		}
		b.tools[tool.File] = tool
	}
	return nil
}
func (b *broker) receiveHealth(w http.ResponseWriter, req *http.Request, worker WorkerKey) {
	var report HealthReport
	d := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(&report); err != nil {
		http.Error(w, "invalid health report", 400)
		return
	}
	if report.Platform != worker.Platform || (report.Status != "checking" && report.Status != "ready" && report.Status != "failed") || len(report.Hostname) > 255 || len(report.Log) > 256<<10 || len(report.Error) > 8192 {
		http.Error(w, "invalid health fields", 400)
		return
	}
	report.Checked = time.Now().UTC()
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := saveJSON(filepath.Join(b.config.Data, "worker-health", worker.ID+".json"), report); err != nil {
		http.Error(w, "could not persist health", 500)
		return
	}
	b.health[worker.ID] = report
	status := b.workers[worker.ID]
	status.ID, status.Platform, status.Arch, status.LastSeen = worker.ID, report.Platform, report.Arch, report.Checked
	b.workers[worker.ID] = status
	jsonReply(w, map[string]bool{"ok": true})
}
func (b *broker) serveTool(w http.ResponseWriter, req *http.Request, name string) {
	tool, ok := b.tools[name]
	if !ok {
		http.NotFound(w, req)
		return
	}
	f, err := os.Open(filepath.Join(b.config.Tools, name))
	if err != nil {
		http.Error(w, "tool unavailable", 500)
		return
	}
	defer f.Close()
	w.Header().Set("X-SHA256", tool.SHA256)
	http.ServeContent(w, req, name, time.Time{}, f)
}
func pendingHealth(config AgentConfig) error {
	file := filepath.Join(config.Work, "health-pending.json")
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	r, err := shortRequest(config.Connection, "POST", "/v1/health", bytes.NewReader(data), map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return err
	}
	r.Body.Close()
	return os.Remove(file)
}
func publishHealth(config AgentConfig, report HealthReport) {
	if err := saveJSON(filepath.Join(config.Work, "health-pending.json"), report); err != nil {
		log.Println("health cache:", err)
		return
	}
	if err := pendingHealth(config); err != nil {
		log.Println("health upload will retry:", err)
	}
}
func readEnvironmentReport(path string) (json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if len(data) > 64<<10 {
		return nil, errors.New("environment report too large")
	}
	var report struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	if report.Status != "verified" {
		return data, errors.New("compiler check did not pass")
	}
	return data, nil
}
func startupCheck(config AgentConfig, configPath, relayDir string) (returnErr error) {
	hostname, _ := os.Hostname()
	report := HealthReport{Platform: runtime.GOOS, Arch: runtime.GOARCH, Hostname: hostname, Status: "checking", Checked: time.Now().UTC()}
	finished := false
	defer func() {
		if !finished && returnErr != nil {
			report.Status = "failed"
			report.Error = returnErr.Error()
			publishHealth(config, report)
		}
	}()
	publishHealth(config, report)
	base := filepath.Join(config.Work, "startup-checks")
	if err := os.MkdirAll(base, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(base, "check-")
	if err != nil {
		return err
	}
	output := filepath.Join(dir, "output")
	if err := os.Mkdir(output, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "startup.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	logger := &cappedLog{output: f, remaining: 64 << 10}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				publishHealth(config, report)
			}
		}
	}()
	log.Println("Checking Windows compiler environment; progress follows below")
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(relayDir, "startup-check.ps1"), "-OutputDirectory", output, "-AgentConfig", configPath)
	cmd.Dir = relayDir
	cmd.Stdout, cmd.Stderr = io.MultiWriter(logger, os.Stdout), io.MultiWriter(logger, os.Stderr)
	cmd.Env = append(os.Environ(), "XT_BUILD_AGENT_CONFIG="+configPath)
	configureProcess(cmd)
	cmd.WaitDelay = 5 * time.Second
	runErr := cmd.Run()
	f.Close()
	close(stop)
	<-done
	report.Status, report.Checked = "ready", time.Now().UTC()
	data, checkErr := readEnvironmentReport(filepath.Join(output, "environment.json"))
	report.Environment = data
	if runErr != nil {
		report.Status, report.Error = "failed", runErr.Error()
	} else if checkErr != nil {
		report.Status, report.Error = "failed", checkErr.Error()
	}
	if data, err := os.ReadFile(filepath.Join(dir, "startup.log")); err == nil {
		report.Log = strings.ToValidUTF8(string(data), "�")
	}
	publishHealth(config, report)
	finished = true
	if report.Status != "ready" {
		return fmt.Errorf("startup compiler check failed: %s; log: %s", report.Error, filepath.Join(dir, "startup.log"))
	}
	log.Println("Compiler check PASSED: Windows EXE and installer compiled; result reported to server")
	return nil
}
