// Package meshtraffic aggregates the connection counters exposed by Mihomo.
// Counters cover observed connections, including their bytes at first sight.
// Connections that finish between samples cannot be attributed to a program.
package meshtraffic

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"time"
)

type Metadata struct {
	Network         string `json:"network"`
	SourceIP        string `json:"sourceIP"`
	DestinationIP   string `json:"destinationIP"`
	DestinationPort string `json:"destinationPort"`
	Host            string `json:"host"`
	ProcessPath     string `json:"processPath"`
	Process         string `json:"process"`
}

type Connection struct {
	ID       string   `json:"id"`
	Metadata Metadata `json:"metadata"`
	Upload   int64    `json:"upload"`
	Download int64    `json:"download"`
	Start    string   `json:"start"`
	Chains   []string `json:"chains"`
	Rule     string   `json:"rule"`
}

type Snapshot struct {
	UploadTotal   int64        `json:"uploadTotal"`
	DownloadTotal int64        `json:"downloadTotal"`
	Connections   []Connection `json:"connections"`
}

type ConnectionView struct {
	ID       string  `json:"id"`
	Host     string  `json:"host"`
	IP       string  `json:"ip"`
	Port     string  `json:"port"`
	Network  string  `json:"network"`
	Route    string  `json:"route"`
	Start    string  `json:"start"`
	Upload   int64   `json:"upload"`
	Download int64   `json:"download"`
	Up       float64 `json:"up"`
	Down     float64 `json:"down"`
	Active   bool    `json:"active"`
}

type Program struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Path            string           `json:"path"`
	Upload          int64            `json:"upload"`
	Download        int64            `json:"download"`
	Up              float64          `json:"up"`
	Down            float64          `json:"down"`
	Active          int              `json:"active"`
	Connections     []ConnectionView `json:"connections"`
	ConnectionCount int              `json:"connectionCount"`
}

type View struct {
	Available    bool      `json:"available"`
	Source       string    `json:"source"`
	Message      string    `json:"message"`
	StartedAt    string    `json:"startedAt"`
	UpdatedAt    string    `json:"updatedAt"`
	Upload       int64     `json:"upload"`
	Download     int64     `json:"download"`
	Up           float64   `json:"up"`
	Down         float64   `json:"down"`
	Active       int       `json:"active"`
	ProgramCount int       `json:"programCount"`
	Programs     []Program `json:"programs"`
	Truncated    bool      `json:"truncated"`
}

type observed struct {
	connection Connection
	view       ConnectionView
	key        string
	name       string
	path       string
	lastSeen   time.Time
}

type Tracker struct {
	source       string
	started      time.Time
	lastUpload   int64
	lastDownload int64
	records      map[string]*observed
	archived     map[string]*Program
}

// Keep recent targets bounded, retaining older byte totals by program.
const (
	maxRecords  = 4096
	maxArchives = 512
	maxPrograms = 256
	maxTargets  = 40
)

func (t *Tracker) Update(sourceID, sourceName string, snapshot Snapshot, now time.Time) View {
	if t.records == nil || sourceID != t.source || snapshot.UploadTotal < t.lastUpload || snapshot.DownloadTotal < t.lastDownload {
		*t = Tracker{source: sourceID, started: now, records: make(map[string]*observed), archived: make(map[string]*Program)}
	}
	t.lastUpload, t.lastDownload = snapshot.UploadTotal, snapshot.DownloadTotal
	for _, record := range t.records {
		record.view.Active, record.view.Up, record.view.Down = false, 0, 0
	}
	seen := make(map[string]bool, len(snapshot.Connections))
	for _, connection := range snapshot.Connections {
		if connection.ID == "" || connection.Upload < 0 || connection.Download < 0 {
			continue
		}
		id := connection.ID + "|" + connection.Start
		if seen[id] {
			continue
		}
		seen[id] = true
		record := t.records[id]
		if record != nil && (connection.Upload < record.connection.Upload || connection.Download < record.connection.Download) {
			// A per-flow reset must not erase bytes already observed.
			t.archive(record)
			record = nil
		}
		if record == nil {
			record = &observed{}
			t.records[id] = record
		}
		up, down := float64(0), float64(0)
		if seconds := now.Sub(record.lastSeen).Seconds(); !record.lastSeen.IsZero() && seconds > 0 && connection.Upload >= record.connection.Upload && connection.Download >= record.connection.Download {
			up = float64(connection.Upload-record.connection.Upload) / seconds
			down = float64(connection.Download-record.connection.Download) / seconds
		}
		record.connection, record.lastSeen = connection, now
		record.key, record.name, record.path = programIdentity(connection.Metadata)
		route := strings.Join(connection.Chains, " → ")
		if route == "" {
			route = connection.Rule
		}
		record.view = ConnectionView{ID: connection.ID, Host: connection.Metadata.Host, IP: connection.Metadata.DestinationIP,
			Port: connection.Metadata.DestinationPort, Network: strings.ToUpper(connection.Metadata.Network), Route: route,
			Start: connection.Start, Upload: connection.Upload, Download: connection.Download, Up: up, Down: down, Active: true}
	}
	t.archiveOldRecords(now)
	return t.buildView(sourceName, now)
}

func programIdentity(metadata Metadata) (key, name, path string) {
	path = strings.TrimSpace(metadata.ProcessPath)
	name = strings.TrimSpace(metadata.Process)
	if path != "" {
		parts := strings.Split(strings.ReplaceAll(path, `\`, "/"), "/")
		if name == "" {
			name = parts[len(parts)-1]
		}
		key = "path:" + strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
	} else if name != "" {
		key = "name:" + strings.ToLower(name)
	} else {
		key, name = "unknown", "未识别程序"
	}
	return
}

func (t *Tracker) archiveOldRecords(now time.Time) {
	var closed []*observed
	for _, record := range t.records {
		if !record.view.Active {
			closed = append(closed, record)
		}
	}
	sort.Slice(closed, func(i, j int) bool { return closed[i].lastSeen.Before(closed[j].lastSeen) })
	for _, record := range closed {
		if len(t.records) <= maxRecords && now.Sub(record.lastSeen) < 15*time.Minute {
			break
		}
		t.archive(record)
		delete(t.records, record.connection.ID+"|"+record.connection.Start)
	}
}

func (t *Tracker) archive(record *observed) {
	key := record.key
	if _, exists := t.archived[key]; !exists && len(t.archived) >= maxArchives {
		key = "older-programs"
	}
	program := t.archived[key]
	if program == nil {
		program = &Program{Name: record.name, Path: record.path}
		if key == "older-programs" {
			program.Name, program.Path = "其他程序的较早记录", ""
		}
		t.archived[key] = program
	}
	program.Upload += record.view.Upload
	program.Download += record.view.Download
	program.ConnectionCount++
}

func (t *Tracker) buildView(sourceName string, now time.Time) View {
	view := View{Available: true, Source: sourceName, StartedAt: t.started.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339), Programs: []Program{}}
	groups := make(map[string]*Program)
	for key, archived := range t.archived {
		copy := *archived
		groups[key] = &copy
	}
	for _, record := range t.records {
		program := groups[record.key]
		if program == nil {
			program = &Program{Name: record.name, Path: record.path}
			groups[record.key] = program
		}
		program.Upload += record.view.Upload
		program.Download += record.view.Download
		program.ConnectionCount++
		if record.view.Active {
			program.Active++
			program.Up += record.view.Up
			program.Down += record.view.Down
		}
		if record.view.Active || now.Sub(record.lastSeen) < 5*time.Minute {
			program.Connections = append(program.Connections, record.view)
		}
	}
	view.ProgramCount = len(groups)
	for key, program := range groups {
		program.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(key)))[:16]
		view.Upload += program.Upload
		view.Download += program.Download
		view.Up += program.Up
		view.Down += program.Down
		view.Active += program.Active
		sort.Slice(program.Connections, func(i, j int) bool {
			a, b := program.Connections[i], program.Connections[j]
			if a.Active != b.Active {
				return a.Active
			}
			if a.Down != b.Down {
				return a.Down > b.Down
			}
			return a.Download > b.Download
		})
		if len(program.Connections) > maxTargets {
			program.Connections = program.Connections[:maxTargets]
		}
		view.Programs = append(view.Programs, *program)
	}
	sort.Slice(view.Programs, func(i, j int) bool {
		a, b := view.Programs[i], view.Programs[j]
		if a.Down != b.Down {
			return a.Down > b.Down
		}
		if a.Up != b.Up {
			return a.Up > b.Up
		}
		if a.Download != b.Download {
			return a.Download > b.Download
		}
		return a.ID < b.ID
	})
	if len(view.Programs) > maxPrograms {
		view.Programs, view.Truncated = view.Programs[:maxPrograms], true
	}
	return view
}
