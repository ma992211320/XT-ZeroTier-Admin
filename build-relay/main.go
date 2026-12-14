package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const maxArchive int64 = 2 << 30
const leaseDuration = 120 * time.Second
const appVersion = "0.2.0"

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`)

type WorkerKey struct {
	ID       string `json:"id"`
	Token    string `json:"token"`
	Platform string `json:"platform"`
}
type ServerConfig struct {
	Listen     string      `json:"listen"`
	Data       string      `json:"data"`
	AdminToken string      `json:"admin_token"`
	Workers    []WorkerKey `json:"workers"`
	Tools      string      `json:"tools_directory,omitempty"`
}
type Connection struct {
	Server    string `json:"server"`
	Token     string `json:"token"`
	AllowHTTP bool   `json:"allow_http,omitempty"`
}
type Recipe struct {
	Commands  [][]string `json:"commands"`
	Directory string     `json:"directory,omitempty"`
	Timeout   int        `json:"timeout_seconds"`
}
type AgentConfig struct {
	Connection
	ID             string              `json:"id"`
	Work           string              `json:"work"`
	Recipes        map[string]Recipe   `json:"recipes"`
	Environments   map[string]string   `json:"environments,omitempty"`
	ProjectOutputs map[string][]string `json:"project_outputs,omitempty"`
}
type Job struct {
	ID            string    `json:"id"`
	Platform      string    `json:"platform"`
	Arch          string    `json:"arch,omitempty"`
	Target        string    `json:"target,omitempty"`
	Recipe        string    `json:"recipe"`
	Status        string    `json:"status"`
	Worker        string    `json:"worker,omitempty"`
	SourceSHA256  string    `json:"source_sha256"`
	ResultSHA256  string    `json:"result_sha256,omitempty"`
	Created       time.Time `json:"created"`
	Updated       time.Time `json:"updated"`
	Error         string    `json:"error,omitempty"`
	Project       string    `json:"project,omitempty"`
	Version       string    `json:"version,omitempty"`
	Environment   string    `json:"environment,omitempty"`
	MachineID     string    `json:"machine_id,omitempty"`
	Accepted      time.Time `json:"accepted,omitempty"`
	Pruned        bool      `json:"pruned,omitempty"`
	WorkerCleaned bool      `json:"worker_cleaned,omitempty"`
	SourceJobs    []string  `json:"source_jobs,omitempty"`
}
type Assignment struct {
	Job   Job    `json:"job"`
	Lease string `json:"lease"`
}
type Record struct {
	Assignment
	Expires time.Time `json:"expires"`
}

func token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func loadJSON(path string, value any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}
func saveJSON(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func relativeTo(configPath, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(filepath.Dir(configPath), path)
}

func defaultConfigDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "xt-build-private")
	}
	return filepath.Join(dir, "xt-build")
}
func (c Connection) validate() error {
	u, err := url.Parse(c.Server)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid server URL")
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && (local || c.AllowHTTP)) {
		return errors.New("remote server requires HTTPS; allow_http is only for a trusted private network")
	}
	if len(c.Token) < 32 {
		return errors.New("token must contain at least 32 characters")
	}
	return nil
}

var client = &http.Client{
	Timeout:       30 * time.Minute,
	CheckRedirect: func(req *http.Request, via []*http.Request) error { return errors.New("redirects are not permitted") },
}

func (c Connection) request(ctx context.Context, method, path string, body io.Reader, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Server, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return resp, nil
}
func initConfigs(args []string) error {
	f := flag.NewFlagSet("init", flag.ContinueOnError)
	dir := f.String("dir", defaultConfigDir(), "new private config directory (outside web root)")
	serverURL := f.String("url", "http://127.0.0.1:8787", "HTTPS URL reachable from agents")
	allow := f.Bool("allow-http", false, "allow plain HTTP on a trusted private network")
	if err := f.Parse(args); err != nil {
		return err
	}
	if err := (Connection{Server: *serverURL, Token: token(), AllowHTTP: *allow}).validate(); err != nil {
		return err
	}
	if err := os.Mkdir(*dir, 0700); err != nil {
		return err
	}
	admin, win, mac := token(), token(), token()
	server := ServerConfig{Listen: "127.0.0.1:8787", Data: "data", AdminToken: admin, Workers: []WorkerKey{{"windows-1", win, "windows"}, {"mac-1", mac, "darwin"}}}
	for name, value := range map[string]any{
		"server.json":        server,
		"submit.json":        Connection{*serverURL, admin, *allow},
		"windows-agent.json": AgentConfig{Connection: Connection{*serverURL, win, *allow}, ID: "windows-1", Work: "work", Recipes: map[string]Recipe{"demo": {Commands: [][]string{{"{relay}", "demo"}}, Timeout: 60}}},
		"mac-agent.json":     AgentConfig{Connection: Connection{*serverURL, mac, *allow}, ID: "mac-1", Work: "work", Recipes: map[string]Recipe{"demo": {Commands: [][]string{{"{relay}", "demo"}}, Timeout: 60}}},
	} {
		if err := saveJSON(filepath.Join(*dir, name), value); err != nil {
			return err
		}
	}
	fmt.Println("Created private configs in", *dir, "(keep server.json and submit.json on the initiating server)")
	return nil
}
func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: xt-build init|server|agent|submit|status|fetch|demo [options]")
	}
	switch args[0] {
	case "version":
		fmt.Println("XT Build Relay", appVersion, runtime.GOOS, runtime.GOARCH)
		return nil
	case "init":
		return initConfigs(args[1:])
	case "server":
		return serve(args[1:])
	case "agent":
		return agentMain(args[1:])
	case "submit":
		return submitMain(args[1:])
	case "status":
		return statusMain(args[1:])
	case "fetch":
		return fetchMain(args[1:])
	case "demo":
		output := os.Getenv("XT_BUILD_OUTPUT")
		if output == "" {
			return errors.New("demo must be run by an agent")
		}
		fmt.Println("Native build round trip:", runtime.GOOS, runtime.GOARCH)
		return os.WriteFile(filepath.Join(output, "demo.txt"), []byte("Built on "+runtime.GOOS+"/"+runtime.GOARCH+"\n"), 0600)
	default:
		return errors.New("unknown command: " + args[0])
	}
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
