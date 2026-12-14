package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type WorkerStatus struct {
	ID           string    `json:"id"`
	Platform     string    `json:"platform"`
	Arch         string    `json:"arch,omitempty"`
	LastSeen     time.Time `json:"last_seen"`
	Health       string    `json:"health,omitempty"`
	Checked      time.Time `json:"checked,omitempty"`
	Hostname     string    `json:"hostname,omitempty"`
	MachineID    string    `json:"machine_id,omitempty"`
	Recipes      []string  `json:"recipes,omitempty"`
	Environments []string  `json:"environments,omitempty"`
	Busy         bool      `json:"busy"`
	Online       bool      `json:"online"`
	JobID        string    `json:"job_id,omitempty"`
	Version      string    `json:"agent_version,omitempty"`
	Drained      bool      `json:"drained,omitempty"`
}

const disconnectedError = "worker disconnected; task was not automatically replayed"
const cancelledError = "task cancelled by operator"

func acceptsResult(r Record) bool {
	return r.Job.Status == "running" || (r.Job.Status == "failed" && r.Job.ResultSHA256 == "" && (r.Job.Error == disconnectedError || r.Job.Error == cancelledError))
}

type broker struct {
	config   ServerConfig
	mu       sync.Mutex
	jobs     map[string]Record
	workers  map[string]WorkerStatus
	health   map[string]HealthReport
	tools    map[string]CachedTool
	handoffs map[string]agentHandoff
}

func newBroker(config ServerConfig) (*broker, error) {
	if len(config.AdminToken) < 32 {
		return nil, errors.New("admin token too short")
	}
	seen := map[string]bool{config.AdminToken: true}
	ids := map[string]bool{}
	for _, worker := range config.Workers {
		if !identifier.MatchString(worker.ID) || ids[worker.ID] || len(worker.Token) < 32 || seen[worker.Token] || (worker.Platform != "windows" && worker.Platform != "darwin" && worker.Platform != "linux") {
			return nil, errors.New("invalid or duplicate worker credentials")
		}
		seen[worker.Token], ids[worker.ID] = true, true
	}
	if err := os.MkdirAll(config.Data, 0700); err != nil {
		return nil, err
	}
	b := &broker{config: config, jobs: map[string]Record{}, workers: map[string]WorkerStatus{}, health: map[string]HealthReport{}, tools: map[string]CachedTool{}}
	b.handoffs = map[string]agentHandoff{}
	if err := loadJSON(filepath.Join(config.Data, "agent-handoffs.json"), &b.handoffs); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err := b.loadHealthAndTools(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(config.Data)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "job-") {
			continue
		}
		var r Record
		if err := loadJSON(filepath.Join(config.Data, entry.Name(), "state.json"), &r); err != nil {
			return nil, err
		}
		if r.Job.ID != entry.Name() {
			return nil, errors.New("job directory and state ID differ")
		}
		b.jobs[r.Job.ID] = r
	}
	return b, nil
}
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func (b *broker) worker(req *http.Request) *WorkerKey {
	value := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	for _, w := range b.config.Workers {
		if same(value, w.Token) {
			return &w
		}
	}
	return nil
}
func jsonReply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
func (b *broker) commit(record Record) error {
	if err := saveJSON(filepath.Join(b.config.Data, record.Job.ID, "state.json"), record); err != nil {
		return err
	}
	b.jobs[record.Job.ID] = record
	return nil
}
func (b *broker) expire() error {
	for _, record := range b.jobs {
		if record.Job.Status == "running" && time.Now().After(record.Expires) {
			record.Job.Status, record.Job.Error, record.Job.Updated = "failed", disconnectedError, time.Now().UTC()
			if err := b.commit(record); err != nil {
				return err
			}
		}
	}
	return nil
}
func receiveFile(w http.ResponseWriter, req *http.Request, directory string) (string, string, error) {
	f, err := os.CreateTemp(directory, ".upload-*")
	if err != nil {
		return "", "", err
	}
	name := f.Name()
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), http.MaxBytesReader(w, req.Body, maxArchive))
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(name)
		return "", "", err
	}
	return name, hex.EncodeToString(h.Sum(nil)), nil
}
func (b *broker) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	admin := same(req.Header.Get("Authorization"), "Bearer "+b.config.AdminToken)
	worker := b.worker(req)
	if !admin && worker == nil {
		http.Error(w, "unauthorized", 401)
		return
	}
	path := strings.TrimPrefix(req.URL.Path, "/v1/")
	if path == req.URL.Path {
		http.NotFound(w, req)
		return
	}
	if path == "jobs" && req.Method == "POST" && admin {
		b.submit(w, req)
		return
	}
	if path == "claim" && req.Method == "POST" && worker != nil {
		b.claim(w, req, *worker)
		return
	}
	if path == "health" && req.Method == "POST" && worker != nil {
		b.receiveHealth(w, req, *worker)
		return
	}
	if strings.HasPrefix(path, "tools/") && req.Method == "GET" && worker != nil {
		b.serveTool(w, req, strings.TrimPrefix(path, "tools/"))
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) == 3 && parts[0] == "jobs" && parts[2] == "result" && req.Method == "POST" && worker != nil {
		b.result(w, req, parts[1], *worker)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.expire(); err != nil {
		http.Error(w, "could not persist state", 500)
		return
	}
	if len(parts) == 3 && parts[0] == "workers" && parts[2] == "resume" && req.Method == "POST" && admin {
		delete(b.handoffs, parts[1])
		if err := saveJSON(filepath.Join(b.config.Data, "agent-handoffs.json"), b.handoffs); err != nil {
			http.Error(w, "could not resume worker", 500)
			return
		}
		jsonReply(w, map[string]bool{"ok": true})
		return
	}
	if path == "workers" && req.Method == "GET" && admin {
		values := []WorkerStatus{}
		for _, key := range b.config.Workers {
			status := b.workers[key.ID]
			status.ID, status.Platform = key.ID, key.Platform
			status.Online = !status.LastSeen.IsZero() && time.Since(status.LastSeen) < 45*time.Second
			_, status.Drained = b.handoffs[key.ID]
			status.Busy, status.JobID = false, ""
			for _, r := range b.jobs {
				if occupyingMachine(r) && (r.Job.Worker == key.ID || (status.MachineID != "" && r.Job.MachineID == status.MachineID)) {
					status.Busy, status.JobID = true, r.Job.ID
					break
				}
			}
			if report, ok := b.health[key.ID]; ok {
				status.Health, status.Checked, status.Hostname = report.Status, report.Checked, report.Hostname
			}
			values = append(values, status)
		}
		jsonReply(w, values)
		return
	}
	if path == "cleanup" && req.Method == "GET" && worker != nil {
		jsonReply(w, b.cleanupPlan(worker.ID))
		return
	}
	if len(parts) == 3 && parts[0] == "workers" && parts[2] == "health" && req.Method == "GET" && admin {
		if report, ok := b.health[parts[1]]; ok {
			jsonReply(w, report)
		} else {
			http.NotFound(w, req)
		}
		return
	}
	if path == "jobs" && req.Method == "GET" && admin {
		jobs := []Job{}
		for _, r := range b.jobs {
			jobs = append(jobs, r.Job)
		}
		sort.Slice(jobs, func(i, j int) bool { return jobs[i].Created.Before(jobs[j].Created) })
		jsonReply(w, jobs)
		return
	}
	if len(parts) < 2 || len(parts) > 3 || parts[0] != "jobs" {
		http.NotFound(w, req)
		return
	}
	r, ok := b.jobs[parts[1]]
	if !ok {
		http.NotFound(w, req)
		return
	}
	if len(parts) == 2 && req.Method == "GET" && admin {
		jsonReply(w, r.Job)
		return
	}
	if len(parts) != 3 {
		http.Error(w, "forbidden", 403)
		return
	}
	if parts[2] == "accept" && req.Method == "POST" && admin {
		b.acceptBuild(w, req, r)
		return
	}
	if parts[2] == "cleaned" && req.Method == "POST" && worker != nil && r.Job.Worker == worker.ID {
		if !b.cleanupEligible(r.Job.ID) {
			http.Error(w, "build is still retained", 409)
			return
		}
		r.Job.WorkerCleaned = true
		if err := b.commit(r); err != nil {
			http.Error(w, "could not persist cleanup", 500)
			return
		}
		jsonReply(w, map[string]bool{"ok": true})
		return
	}
	if parts[2] == "cancel" && req.Method == "POST" && admin {
		if r.Job.Status != "queued" && r.Job.Status != "running" {
			http.Error(w, "task is already finished", http.StatusConflict)
			return
		}
		r.Job.Status, r.Job.Error, r.Job.Updated = "failed", cancelledError, time.Now().UTC()
		if err := b.commit(r); err != nil {
			http.Error(w, "could not persist cancellation", 500)
			return
		}
		jsonReply(w, r.Job)
		return
	}
	owned := worker != nil && r.Job.Worker == worker.ID && same(req.Header.Get("X-Lease"), r.Lease)
	switch {
	case parts[2] == "handoff" && req.Method == "POST" && owned && r.Job.Status == "running":
		version := req.Header.Get("X-Agent-Version")
		if !identifier.MatchString(version) {
			http.Error(w, "invalid upgrade version", 400)
			return
		}
		b.handoffs[worker.ID] = agentHandoff{Job: r.Job.ID, Version: version}
		if err := saveJSON(filepath.Join(b.config.Data, "agent-handoffs.json"), b.handoffs); err != nil {
			http.Error(w, "could not pause assignments for upgrade", 500)
			return
		}
		jsonReply(w, map[string]bool{"ok": true})
	case parts[2] == "heartbeat" && req.Method == "POST" && owned && r.Job.Status == "running":
		r.Expires = time.Now().Add(leaseDuration)
		r.Job.Updated = time.Now().UTC()
		if err := b.commit(r); err != nil {
			http.Error(w, "could not persist heartbeat", 500)
			return
		}
		status := b.workers[worker.ID]
		status.LastSeen = time.Now().UTC()
		b.workers[worker.ID] = status
		jsonReply(w, map[string]bool{"ok": true})
	case parts[2] == "source" && req.Method == "GET" && owned && r.Job.Status == "running":
		f, err := os.Open(filepath.Join(b.config.Data, r.Job.ID, "source.zip"))
		if err != nil {
			http.Error(w, "source missing", 500)
			return
		}
		defer f.Close()
		b.mu.Unlock()
		defer b.mu.Lock()
		w.Header().Set("X-SHA256", r.Job.SourceSHA256)
		http.ServeContent(w, req, "source.zip", r.Job.Created, f)
	case parts[2] == "result" && req.Method == "GET" && admin && r.Job.ResultSHA256 != "":
		if r.Job.Pruned {
			http.Error(w, "older build material was pruned after accepting a newer build", http.StatusGone)
			return
		}
		f, err := os.Open(filepath.Join(b.config.Data, r.Job.ID, "result.zip"))
		if err != nil {
			http.Error(w, "result missing", 500)
			return
		}
		defer f.Close()
		b.mu.Unlock()
		defer b.mu.Lock()
		w.Header().Set("X-SHA256", r.Job.ResultSHA256)
		http.ServeContent(w, req, "result.zip", r.Job.Updated, f)
	default:
		http.Error(w, "forbidden or task lease expired", 403)
	}
}
func (b *broker) submit(w http.ResponseWriter, req *http.Request) {
	platform, arch, recipe, target := req.Header.Get("X-Platform"), req.Header.Get("X-Arch"), req.Header.Get("X-Recipe"), req.Header.Get("X-Worker")
	project, version, environment := req.Header.Get("X-Project"), req.Header.Get("X-Version"), req.Header.Get("X-Environment")
	for _, value := range []string{project, version, environment} {
		if value != "" && !identifier.MatchString(value) {
			http.Error(w, "invalid project, version or environment", 400)
			return
		}
	}
	if (project == "") != (version == "") {
		http.Error(w, "project and version must be supplied together", 400)
		return
	}
	var sourceJobs []string
	if value := req.Header.Get("X-Source-Jobs"); value != "" {
		sourceJobs = strings.Split(value, ",")
		if len(sourceJobs) > 16 {
			http.Error(w, "too many source dependencies", 400)
			return
		}
		for _, id := range sourceJobs {
			if !identifier.MatchString(id) || !strings.HasPrefix(id, "job-") {
				http.Error(w, "invalid source dependency", 400)
				return
			}
		}
	}
	if (platform != "windows" && platform != "darwin" && platform != "linux") || (arch != "" && arch != "amd64" && arch != "arm64" && arch != "386") || !identifier.MatchString(recipe) {
		http.Error(w, "invalid platform, arch or recipe", 400)
		return
	}
	if target != "" {
		found := false
		for _, key := range b.config.Workers {
			if key.ID == target && key.Platform == platform {
				found = true
			}
		}
		if !found {
			http.Error(w, "unknown target or platform mismatch", 400)
			return
		}
	}
	dir, err := os.MkdirTemp(b.config.Data, ".incoming-*")
	if err != nil {
		http.Error(w, "storage error", 500)
		return
	}
	defer os.RemoveAll(dir)
	file, sha, err := receiveFile(w, req, dir)
	if err != nil {
		http.Error(w, "source upload failed or exceeds 2 GiB", 400)
		return
	}
	if !same(sha, req.Header.Get("X-SHA256")) {
		http.Error(w, "source checksum mismatch", 400)
		return
	}
	if err := validateZip(file); err != nil {
		http.Error(w, "invalid source archive: "+err.Error(), 400)
		return
	}
	if err := os.Rename(file, filepath.Join(dir, "source.zip")); err != nil {
		http.Error(w, "storage error", 500)
		return
	}
	now := time.Now().UTC()
	r := Record{Assignment: Assignment{Job: Job{ID: "job-" + token()[:24], Platform: platform, Arch: arch, Target: target, Recipe: recipe, Status: "queued", SourceSHA256: sha, Created: now, Updated: now}}}
	r.Job.Project, r.Job.Version, r.Job.Environment, r.Job.SourceJobs = project, version, environment, sourceJobs
	if err := saveJSON(filepath.Join(dir, "state.json"), r); err != nil {
		http.Error(w, "storage error", 500)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range sourceJobs {
		if source, ok := b.jobs[id]; !ok || source.Job.Pruned {
			http.Error(w, "source dependency is missing or pruned", 409)
			return
		}
	}
	if err := os.Rename(dir, filepath.Join(b.config.Data, r.Job.ID)); err != nil {
		http.Error(w, "storage error", 500)
		return
	}
	b.jobs[r.Job.ID] = r
	jsonReply(w, r.Job)
}
func (b *broker) claim(w http.ResponseWriter, req *http.Request, worker WorkerKey) {
	var hello struct {
		Platform     string   `json:"platform"`
		Arch         string   `json:"arch"`
		Recipes      []string `json:"recipes"`
		MachineID    string   `json:"machine_id"`
		Environments []string `json:"environments"`
		Version      string   `json:"agent_version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 65536)).Decode(&hello); err != nil || hello.Platform != worker.Platform {
		http.Error(w, "invalid worker platform", 400)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.expire(); err != nil {
		http.Error(w, "could not persist state", 500)
		return
	}
	if hello.MachineID != "" && (len(hello.MachineID) != 64 || !identifier.MatchString(hello.MachineID)) {
		http.Error(w, "invalid machine identity", 400)
		return
	}
	status := b.workers[worker.ID]
	status.ID, status.Platform, status.Arch, status.LastSeen = worker.ID, hello.Platform, hello.Arch, time.Now().UTC()
	status.MachineID, status.Recipes, status.Environments = hello.MachineID, hello.Recipes, hello.Environments
	status.Version = hello.Version
	b.workers[worker.ID] = status
	if handoff, paused := b.handoffs[worker.ID]; paused {
		finished := b.jobs[handoff.Job].Job
		if hello.Version != handoff.Version || finished.Status != "succeeded" || finished.ResultSHA256 == "" {
			w.WriteHeader(204)
			return
		}
		delete(b.handoffs, worker.ID)
		if err := saveJSON(filepath.Join(b.config.Data, "agent-handoffs.json"), b.handoffs); err != nil {
			b.handoffs[worker.ID] = handoff
			http.Error(w, "could not finish upgrade", 500)
			return
		}
	}
	var selected *Record
	for _, record := range b.jobs {
		if occupyingMachine(record) && (record.Job.Worker == worker.ID || (hello.MachineID != "" && record.Job.MachineID == hello.MachineID)) {
			w.WriteHeader(204)
			return
		}
		job := record.Job
		if job.Status != "queued" || job.Platform != hello.Platform || (job.Arch != "" && job.Arch != hello.Arch) || (job.Target != "" && job.Target != worker.ID) {
			continue
		}
		if job.Environment != "" && !contains(hello.Environments, job.Environment) {
			continue
		}
		allowed := false
		for _, name := range hello.Recipes {
			if name == job.Recipe {
				allowed = true
			}
		}
		if allowed && (selected == nil || job.Created.Before(selected.Job.Created)) {
			copy := record
			selected = &copy
		}
	}
	if selected == nil {
		w.WriteHeader(204)
		return
	}
	selected.Job.Status, selected.Job.Worker, selected.Job.Updated = "running", worker.ID, time.Now().UTC()
	selected.Job.MachineID = hello.MachineID
	selected.Lease, selected.Expires = token(), time.Now().Add(leaseDuration)
	if err := b.commit(*selected); err != nil {
		http.Error(w, "could not persist assignment", 500)
		return
	}
	jsonReply(w, selected.Assignment)
}
func (b *broker) result(w http.ResponseWriter, req *http.Request, id string, worker WorkerKey) {
	b.mu.Lock()
	r, ok := b.jobs[id]
	owned := ok && r.Job.Worker == worker.ID && same(req.Header.Get("X-Lease"), r.Lease)
	b.mu.Unlock()
	if !owned {
		http.Error(w, "invalid lease", 403)
		return
	}
	if r.Job.Pruned {
		http.Error(w, "older build already retired", 409)
		return
	}
	if r.Job.ResultSHA256 != "" && same(r.Job.ResultSHA256, req.Header.Get("X-SHA256")) {
		jsonReply(w, r.Job)
		return
	}
	if !acceptsResult(r) {
		http.Error(w, "task lease expired", 409)
		return
	}
	file, sha, err := receiveFile(w, req, filepath.Join(b.config.Data, id))
	if err != nil {
		http.Error(w, "result upload failed", 400)
		return
	}
	defer os.Remove(file)
	if !same(sha, req.Header.Get("X-SHA256")) {
		http.Error(w, "result checksum mismatch", 400)
		return
	}
	if err := validateZip(file); err != nil {
		http.Error(w, "invalid result archive", 400)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	r = b.jobs[id]
	if r.Job.ResultSHA256 != "" && same(r.Job.ResultSHA256, sha) {
		jsonReply(w, r.Job)
		return
	}
	if !acceptsResult(r) {
		http.Error(w, "task lease expired", 409)
		return
	}
	if err := os.Rename(file, filepath.Join(b.config.Data, id, "result.zip")); err != nil {
		http.Error(w, "storage error", 500)
		return
	}
	cancelled := r.Job.Error == cancelledError
	r.Job.Status, r.Job.ResultSHA256, r.Job.Updated = "succeeded", sha, time.Now().UTC()
	r.Job.Error = ""
	if req.Header.Get("X-Build-Success") != "true" {
		r.Job.Status, r.Job.Error = "failed", "build failed; see build.log in returned archive"
	}
	if cancelled {
		r.Job.Status, r.Job.Error = "failed", cancelledError
	}
	if err := b.commit(r); err != nil {
		http.Error(w, "could not persist result", 500)
		return
	}
	jsonReply(w, r.Job)
}
func serve(args []string) error {
	f := flag.NewFlagSet("server", flag.ContinueOnError)
	path := f.String("config", filepath.Join(defaultConfigDir(), "server.json"), "server config")
	if err := f.Parse(args); err != nil {
		return err
	}
	var config ServerConfig
	if err := loadJSON(*path, &config); err != nil {
		return err
	}
	if config.Listen == "" || config.Data == "" {
		return errors.New("server requires listen and data")
	}
	config.Data = relativeTo(*path, config.Data)
	if config.Tools != "" {
		config.Tools = relativeTo(*path, config.Tools)
	}
	b, err := newBroker(config)
	if err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(config.Data, ".server-lock"))
	if err != nil {
		return fmt.Errorf("another server is using this data directory: %w", err)
	}
	defer unlock()
	server := &http.Server{Addr: config.Listen, Handler: b, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Minute, WriteTimeout: 30 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	log.Println("Build relay listening on", config.Listen)
	return server.ListenAndServe()
}
