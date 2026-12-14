package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type pendingResult struct {
	Assignment Assignment `json:"assignment"`
	Success    bool       `json:"success"`
	SHA256     string     `json:"sha256"`
}
type cappedLog struct {
	mu        sync.Mutex
	output    io.Writer
	remaining int
}

func (w *cappedLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	if w.remaining > 0 {
		data := p
		if len(data) > w.remaining {
			data = data[:w.remaining]
		}
		written, err := w.output.Write(data)
		w.remaining -= written
		if err != nil {
			return written, err
		}
		if w.remaining == 0 {
			_, _ = io.WriteString(w.output, "\n[log limit reached; remaining command output discarded]\n")
		}
	}
	return n, nil
}
func shortRequest(c Connection, method, path string, body io.Reader, headers map[string]string) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	// Read the small response before canceling its request context.
	defer cancel()
	r, err := c.request(ctx, method, path, body, headers)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	r.Body.Close()
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	return r, nil
}
func heartbeat(c Connection, a Assignment, cancelBuild context.CancelFunc) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		lastOK := time.Now()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				r, err := shortRequest(c, "POST", "/v1/jobs/"+a.Job.ID+"/heartbeat", nil, map[string]string{"X-Lease": a.Lease})
				if err == nil {
					r.Body.Close()
					lastOK = time.Now()
				} else {
					log.Println("heartbeat:", err)
				}
				if time.Since(lastOK) > 75*time.Second {
					cancelBuild()
					return
				}
			}
		}
	}()
	return func() { close(stop); <-done }
}
func download(ctx context.Context, c Connection, path, destination, expected string, headers map[string]string) error {
	r, err := c.request(ctx, "GET", path, nil, headers)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(r.Body, maxArchive+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxArchive {
		return errors.New("download exceeds 2 GiB")
	}
	actual, err := fileSHA(destination)
	if err != nil {
		return err
	}
	if !same(actual, expected) {
		return errors.New("download checksum mismatch")
	}
	return nil
}
func executeRecipe(ctx context.Context, config AgentConfig, a Assignment, dir string, output io.Writer) error {
	source := filepath.Join(dir, "source")
	archive := filepath.Join(dir, "source.zip")
	if err := download(ctx, config.Connection, "/v1/jobs/"+a.Job.ID+"/source", archive, a.Job.SourceSHA256, map[string]string{"X-Lease": a.Lease}); err != nil {
		return err
	}
	if err := extractZip(archive, source); err != nil {
		return err
	}
	recipe, ok := config.Recipes[a.Job.Recipe]
	if !ok {
		return errors.New("recipe is not configured")
	}
	cwd := source
	if recipe.Directory != "" {
		if _, err := archivePath(filepath.ToSlash(recipe.Directory)); err != nil {
			return err
		}
		cwd = filepath.Join(source, filepath.FromSlash(recipe.Directory))
	}
	relay, err := os.Executable()
	if err != nil {
		return err
	}
	destination := filepath.Join(dir, "output")
	replace := strings.NewReplacer("{source}", source, "{output}", destination, "{relay}", relay)
	limit := recipe.Timeout
	if limit <= 0 {
		limit = 3600
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(limit)*time.Second)
	defer cancel()
	for index, step := range recipe.Commands {
		if len(step) == 0 {
			return errors.New("empty build command")
		}
		args := make([]string, len(step))
		for i, arg := range step {
			args[i] = replace.Replace(arg)
		}
		fmt.Fprintf(output, "\n[%s] step %d: %s\n", time.Now().UTC().Format(time.RFC3339), index+1, filepath.Base(args[0]))
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Dir, cmd.Stdout, cmd.Stderr = cwd, output, output
		cmd.Env = append(os.Environ(), "XT_BUILD_OUTPUT="+destination, "XT_BUILD_SOURCE="+source, "XT_BUILD_JOB="+a.Job.ID)
		configureProcess(cmd)
		cmd.WaitDelay = 5 * time.Second
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("step %d failed: %w (context: %v)", index+1, err, ctx.Err())
		}
	}
	if len(recipe.Commands) == 0 {
		return errors.New("recipe has no commands")
	}
	return nil
}

type artifactEntry struct {
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func collectArtifacts(dir string) ([]artifactEntry, error) {
	entries := []artifactEntry{}
	root := filepath.Join(dir, "output")
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if file == root {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || (!entry.IsDir() && !info.Mode().IsRegular()) {
			return errors.New("output must contain regular files; package .app bundles into ZIP/DMG first")
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		if _, err := archivePath(filepath.ToSlash(rel)); err != nil {
			return err
		}
		hash, err := fileSHA(file)
		if err != nil {
			return err
		}
		entries = append(entries, artifactEntry{filepath.ToSlash(rel), info.Size(), hash})
		return nil
	})
	return entries, err
}
func makeResult(a Assignment, dir string, success bool, entries []artifactEntry) error {
	manifest := struct {
		Job       Job             `json:"job"`
		Success   bool            `json:"success"`
		Platform  string          `json:"platform"`
		Arch      string          `json:"arch"`
		Artifacts []artifactEntry `json:"artifacts"`
	}{a.Job, success, runtime.GOOS, runtime.GOARCH, entries}
	manifest.Job.Status = "failed"
	if success {
		manifest.Job.Status = "succeeded"
	}
	if err := saveJSON(filepath.Join(dir, "manifest.json"), manifest); err != nil {
		return err
	}
	file := filepath.Join(dir, "result.zip")
	if err := writeArchive(file, func(z *zip.Writer) error {
		if err := addFile(z, filepath.Join(dir, "build.log"), "build.log"); err != nil {
			return err
		}
		if err := addFile(z, filepath.Join(dir, "manifest.json"), "manifest.json"); err != nil {
			return err
		}
		for _, entry := range entries {
			if err := addFile(z, filepath.Join(dir, "output", filepath.FromSlash(entry.File)), "artifacts/"+entry.File); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		os.Remove(file)
		return err
	}
	if err := validateZip(file); err != nil {
		os.Remove(file)
		return err
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	if info.Size() > maxArchive {
		os.Remove(file)
		return errors.New("result exceeds 2 GiB")
	}
	hash, err := fileSHA(file)
	if err != nil {
		return err
	}
	return saveJSON(filepath.Join(dir, "pending.json"), pendingResult{a, success, hash})
}
func uploadPending(config AgentConfig, dir string) error {
	var pending pendingResult
	if err := loadJSON(filepath.Join(dir, "pending.json"), &pending); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(dir, "result.zip"))
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := config.Connection.request(context.Background(), "POST", "/v1/jobs/"+pending.Assignment.Job.ID+"/result", f, map[string]string{"X-Lease": pending.Assignment.Lease, "X-SHA256": pending.SHA256, "X-Build-Success": fmt.Sprint(pending.Success)})
	if err != nil {
		return err
	}
	r.Body.Close()
	if err := saveJSON(filepath.Join(dir, "done.json"), pending); err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, "pending.json"))
}
func buildJob(config AgentConfig, a Assignment) error {
	dir := filepath.Join(config.Work, a.Job.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	if err := saveJSON(filepath.Join(dir, "assignment.json"), a); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(dir, "output"), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, "build.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	output := &cappedLog{output: file, remaining: 16 << 20}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := heartbeat(config.Connection, a, cancel)
	defer stop()
	err = executeRecipe(ctx, config, a, dir, output)
	entries, collectErr := collectArtifacts(dir)
	if collectErr != nil {
		err = collectErr
		entries = nil
	}
	if err == nil && len(entries) == 0 {
		err = errors.New("no artifacts produced in XT_BUILD_OUTPUT")
	}
	fmt.Fprintf(output, "\nBuild completed; success=%t; error=%v\n", err == nil, err)
	if closeErr := file.Close(); closeErr != nil {
		return closeErr
	}
	if resultErr := makeResult(a, dir, err == nil, entries); resultErr != nil {
		return resultErr
	}
	return uploadPending(config, dir)
}
func recoverResults(config AgentConfig) error {
	entries, err := os.ReadDir(config.Work)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "job-") {
			continue
		}
		dir := filepath.Join(config.Work, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, "done.json")); err == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "pending.json")); errors.Is(err, os.ErrNotExist) {
			var assignment Assignment
			if err := loadJSON(filepath.Join(dir, "assignment.json"), &assignment); err != nil {
				return err
			}
			// Never rerun an interrupted recipe: report it, preserving available logs.
			file, err := os.OpenFile(filepath.Join(dir, "build.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			fmt.Fprintln(file, "\nAgent stopped before completion; this task was not replayed.")
			file.Close()
			os.Remove(filepath.Join(dir, "result.zip"))
			if err := makeResult(assignment, dir, false, nil); err != nil {
				return err
			}
		}
		if err := uploadPending(config, dir); err != nil {
			// If the server already expired this lease, retain its local files and let other tasks proceed.
			if strings.HasPrefix(err.Error(), "HTTP 409:") || strings.HasPrefix(err.Error(), "HTTP 403:") || strings.HasPrefix(err.Error(), "HTTP 404:") {
				if err := saveJSON(filepath.Join(dir, "done.json"), map[string]string{"delivery_error": err.Error()}); err != nil {
					return err
				}
				log.Println(entry.Name(), "could not be returned; local files retained:", err)
				continue
			}
			return err
		}
	}
	return nil
}
func agentMain(args []string) error {
	f := flag.NewFlagSet("agent", flag.ContinueOnError)
	path := f.String("config", "agent.json", "worker config")
	once := f.Bool("once", false, "process at most one task, then exit")
	skipCheck := f.Bool("skip-startup-check", false, "skip the Windows startup compiler check for troubleshooting")
	if err := f.Parse(args); err != nil {
		return err
	}
	var config AgentConfig
	if err := loadJSON(*path, &config); err != nil {
		return err
	}
	if err := config.Connection.validate(); err != nil {
		return err
	}
	if !identifier.MatchString(config.ID) || config.Work == "" || len(config.Recipes) == 0 {
		return errors.New("agent requires id, work and recipes")
	}
	work, err := filepath.Abs(relativeTo(*path, config.Work))
	if err != nil {
		return err
	}
	config.Work = work
	for id, file := range config.Environments {
		config.Environments[id] = relativeTo(*path, file)
	}
	if err := os.MkdirAll(work, 0700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(work, ".agent-lock"))
	if err != nil {
		return fmt.Errorf("another agent is using this work directory: %w", err)
	}
	defer unlock()
	var names []string
	for name := range config.Recipes {
		if !identifier.MatchString(name) {
			return errors.New("invalid recipe name")
		}
		names = append(names, name)
	}
	sort.Strings(names)
	log.Printf("Agent %s: %s/%s; recipes=%v", config.ID, runtime.GOOS, runtime.GOARCH, names)
	if runtime.GOOS == "windows" && !*skipCheck {
		configPath, err := filepath.Abs(*path)
		if err != nil {
			return err
		}
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		if err := startupCheck(config, configPath, filepath.Dir(executable)); err != nil {
			log.Println(err)
			log.Println("Agent remains connected so the error can be reported and retried")
		}
	}
	machine, err := machineIdentity()
	if err != nil {
		return err
	}
	for {
		if runtime.GOOS == "windows" {
			if err := pendingHealth(config); err != nil {
				log.Println("health retry:", err)
			}
		}
		err := recoverResults(config)
		if err == nil {
			if cleanupErr := cleanupDeliveredBuilds(config); cleanupErr != nil {
				log.Println("build cleanup:", cleanupErr)
			}
			hello, _ := json.Marshal(map[string]any{"platform": runtime.GOOS, "arch": runtime.GOARCH, "recipes": names, "machine_id": machine, "environments": preparedEnvironments(config), "agent_version": appVersion})
			var response *http.Response
			response, err = shortRequest(config.Connection, "POST", "/v1/claim", bytes.NewReader(hello), nil)
			if err == nil {
				if response.StatusCode == 204 {
					response.Body.Close()
					if *once {
						return nil
					}
				} else {
					var a Assignment
					err = json.NewDecoder(response.Body).Decode(&a)
					response.Body.Close()
					if err == nil && (!identifier.MatchString(a.Job.ID) || a.Job.Worker != config.ID || a.Job.Platform != runtime.GOOS || (a.Job.Arch != "" && a.Job.Arch != runtime.GOARCH)) {
						err = errors.New("server returned mismatched assignment")
					}
					if err == nil {
						log.Println("Building", a.Job.ID, a.Job.Recipe)
						err = buildJob(config, a)
					}
					if *once {
						return err
					}
				}
			}
		}
		if err != nil {
			if *once {
				return err
			}
			log.Println("agent:", err)
		}
		time.Sleep(5 * time.Second)
	}
}
