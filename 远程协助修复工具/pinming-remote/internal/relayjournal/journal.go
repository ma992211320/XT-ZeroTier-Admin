package relayjournal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Each event has only enumerated values, node IDs and numeric fields. At 1024
// bytes per entry the old and temporary snapshots combined stay under 16 MiB.
const maxEntries = 4096
const maxSnapshot = 6 << 20
const maxPending = 1024

type row struct {
	Network string `json:"net"`
	Owner   string `json:"owner,omitempty"`
	Event   Event  `json:"event"`
	Pending bool   `json:"pending,omitempty"`
}
type session struct {
	token, owner string
	expiry       time.Time
}
type Journal struct {
	mu               sync.Mutex
	dir              string
	rows             []row
	sessions         map[string]session
	engines          map[string]engineState
	localUnavailable bool
	localIssue       string
	checkedAt        int64
	firewallState    string
	serverHandoff    ServerHandoff
	revision         uint64
	saved            uint64
	dropped          uint64
	pending          int
	peers            int
	tx, rx           uint64
}

// Summary deliberately omits network IDs, member IDs, session credentials and
// application data. It is the only part the ordinary window needs to read.
type Summary struct {
	Updated           int64              `json:"updated"`
	Networks          int                `json:"networks"`
	Active            int                `json:"active"`
	Queued            int                `json:"queued"`
	Dropped           uint64             `json:"dropped"`
	Tx                uint64             `json:"tx"`
	Rx                uint64             `json:"rx"`
	Engines           map[string]int     `json:"engines,omitempty"`
	MemberSetupIssues []MemberSetupIssue `json:"memberSetupIssues,omitempty"`
	ServerHandoff     *ServerHandoff     `json:"serverHandoff,omitempty"`
	LocalUnavailable  bool               `json:"localUnavailable,omitempty"`
	CheckedAt         int64              `json:"checkedAt,omitempty"`
	LocalIssue        string             `json:"localIssue,omitempty"`
	FirewallState     string             `json:"firewallState,omitempty"`
	Trials            int                `json:"trials"`
	Verified          int                `json:"verified"`
	LastKind          string             `json:"lastKind,omitempty"`
	LastReason        string             `json:"lastReason,omitempty"`
	LastAt            int64              `json:"lastAt,omitempty"`
}

type engineState struct {
	state            string
	trials, verified int
	setupIssue       MemberSetupIssue
}

// The interface index is local to this Windows PC. No network IDs or raw
// error strings are written to the status file visible to the UI.
type MemberSetupIssue struct {
	InterfaceIndex int    `json:"interfaceIndex,omitempty"`
	Stage          string `json:"stage"`
	WindowsCode    uint32 `json:"windowsCode,omitempty"`
}

// Only the last completed handoff on this service run is included in local
// status.json. Handoffs are never added to the upload queue or event history.
type ServerHandoff struct {
	InterfaceIndex int    `json:"interfaceIndex"`
	Result         string `json:"result"`
	At             int64  `json:"at"`
}

func (j *Journal) RecordServerHandoff(ifIndex int, result string) {
	if ifIndex <= 0 {
		return
	}
	switch result {
	case "wait_fresh_syn_timeout", "listener_synack_timeout", "listener_accept_timeout", "listener_accepted",
		"gateway_failed", "listener_open_failed", "packet_inject_failed", "capture_failed", "listener_accept_failed", "owner_changed":
		j.mu.Lock()
		j.serverHandoff = ServerHandoff{InterfaceIndex: ifIndex, Result: result, At: time.Now().Unix()}
		j.mu.Unlock()
	}
}

func (j *Journal) SetMemberSetupFailure(network string, index int, stage string, code uint32) {
	switch stage {
	case "capture_filter", "udp_socket", "udp_receive_buffer", "udp_send_buffer", "driver_load", "driver_open", "driver_queue":
		j.setEngineState(network, engineState{state: "driver_unavailable", setupIssue: MemberSetupIssue{max(index, 0), stage, code}})
	default:
		j.SetEngineState(network, "driver_unavailable", 0, 0)
	}
}

func (j *Journal) SetLocalCheck(issue string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch issue {
	case "", "service_unavailable", "config_unavailable", "token_unavailable", "port_unavailable", "endpoint_unverified", "api_unavailable", "adapter_unavailable", "invalid_response", "no_eligible_network":
		j.localIssue = issue
		j.localUnavailable = issue != "" && issue != "no_eligible_network"
		j.checkedAt = time.Now().UnixMilli()
	}
}

func (j *Journal) SetFirewallState(ready, failed bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case ready:
		j.firewallState = ""
	case failed:
		j.firewallState = "unavailable"
		j.checkedAt = time.Now().UnixMilli()
	default:
		j.firewallState = "waiting_adapter"
		j.checkedAt = time.Now().UnixMilli()
	}
}

func (j *Journal) SetEngineState(network, state string, trials, verified int) {
	j.setEngineState(network, engineState{state: state, trials: trials, verified: verified})
}

func (j *Journal) setEngineState(network string, engine engineState) {
	if !networkID.MatchString(network) || engine.trials < 0 || engine.verified < 0 {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	switch engine.state {
	case "":
		delete(j.engines, network)
	case "ready", "no_peers", "directory_unavailable", "identity_unavailable", "identity_directory_unavailable", "identity_file_unavailable", "identity_permissions_unverified", "identity_key_mismatch", "driver_unavailable", "engine_unavailable":
		if _, exists := j.engines[network]; exists || len(j.engines) < 64 {
			j.engines[network] = engine
		}
	}
}

func Open(dir string) (*Journal, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	j := &Journal{dir: dir, sessions: make(map[string]session), engines: make(map[string]engineState)}
	f, err := os.Open(filepath.Join(dir, "events.json"))
	if errors.Is(err, os.ErrNotExist) {
		return j, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > maxSnapshot {
		j.revision++
		return j, nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxSnapshot+1))
	if err != nil {
		return nil, err
	}
	var rows []row
	if err = json.Unmarshal(raw, &rows); err != nil || len(rows) > maxEntries {
		// A truncated snapshot must not take connectivity down. Replace it
		// atomically on maintenance, without retaining oversized backups.
		j.revision++
		return j, nil
	}
	now := time.Now()
	for _, r := range rows {
		r.Event.NetworkID = r.Network
		if r.Event.At == 0 || r.Event.ID == "" || r.Event.prepare(now) != nil {
			j.revision++
			continue
		}
		if r.Pending && (j.pending >= maxPending || !nodeID.MatchString(r.Owner)) {
			r.Pending = false
			j.revision++
		}
		if r.Pending {
			j.pending++
		}
		j.rows = append(j.rows, r)
	}
	return j, nil
}

func (j *Journal) SetSession(network, token string, expires time.Time, node string) {
	if !networkID.MatchString(network) {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if token == "" || !expires.After(time.Now()) {
		delete(j.sessions, network)
		return
	}
	if !nodeID.MatchString(node) {
		return
	}
	now := time.Now()
	for k, s := range j.sessions {
		if !s.expiry.After(now) {
			delete(j.sessions, k)
		}
	}
	if _, exists := j.sessions[network]; !exists && len(j.sessions) >= 64 {
		return
	}
	j.sessions[network] = session{token, node, expires}
}

func (j *Journal) SetUsage(active int, sent, received uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.peers = active
	j.tx = sent
	j.rx = received
}

func (j *Journal) Append(e Event) error {
	if err := e.prepare(time.Now()); err != nil {
		return err
	}
	if e.LatencyMS != nil {
		v := *e.LatencyMS
		e.LatencyMS = &v
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.rows) >= maxEntries {
		if j.rows[0].Pending {
			j.pending--
			j.dropped++
		}
		j.rows[0] = row{}
		j.rows = j.rows[1:]
	}
	owner := j.sessions[e.NetworkID].owner
	if owner != "" && j.pending >= maxPending {
		for i := range j.rows {
			if j.rows[i].Pending {
				j.rows[i].Pending = false
				j.pending--
				j.dropped++
				break
			}
		}
	}
	j.rows = append(j.rows, row{Network: e.NetworkID, Owner: owner, Event: e, Pending: owner != ""})
	if owner != "" {
		j.pending++
	}
	j.revision++
	return nil
}

// Checkpoint is only called by the single maintenance loop. Bound the amount
// of data copied under the mutex and perform filesystem I/O outside it.
func (j *Journal) checkpoint(now time.Time) error {
	j.mu.Lock()
	cutoff := now.Add(-retention).Unix()
	kept := j.rows[:0]
	for _, r := range j.rows {
		if r.Event.At <= cutoff {
			if r.Pending {
				j.pending--
				j.dropped++
			}
			j.revision++
			continue
		}
		kept = append(kept, r)
	}
	j.rows = kept
	rev := j.revision
	changed := j.saved != rev
	var snapshot []row
	if changed {
		snapshot = append(snapshot, j.rows...)
	}
	live := 0
	for k, s := range j.sessions {
		if s.expiry.After(now) {
			live++
		} else {
			delete(j.sessions, k)
		}
	}
	status := Summary{Updated: now.Unix(), Networks: live, Active: j.peers, Queued: j.pending, Dropped: j.dropped, Tx: j.tx, Rx: j.rx}
	status.Engines = make(map[string]int)
	status.LocalUnavailable = j.localUnavailable
	status.LocalIssue = j.localIssue
	status.CheckedAt = j.checkedAt
	status.FirewallState = j.firewallState
	if j.serverHandoff.Result != "" {
		handoff := j.serverHandoff
		status.ServerHandoff = &handoff
	}
	for _, engine := range j.engines {
		status.Engines[engine.state]++
		if engine.setupIssue.Stage != "" {
			status.MemberSetupIssues = append(status.MemberSetupIssues, engine.setupIssue)
		}
		status.Trials += engine.trials
		status.Verified += engine.verified
	}
	if len(j.rows) > 0 {
		e := j.rows[len(j.rows)-1].Event
		status.LastKind = e.Kind
		status.LastReason = e.Reason
		status.LastAt = e.At
	}
	j.mu.Unlock()
	sort.Slice(status.MemberSetupIssues, func(i, k int) bool {
		return status.MemberSetupIssues[i].InterfaceIndex < status.MemberSetupIssues[k].InterfaceIndex
	})
	if changed {
		if err := writeJSON(j.dir, "events.json", snapshot); err != nil {
			return err
		}
		j.saved = rev
	}
	return writeJSON(j.dir, "status.json", status)
}

func writeJSON(dir, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > maxSnapshot {
		return errors.New("中转记录已达大小上限")
	}
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

type BatchSender func(context.Context, string, []Event) (time.Duration, error)

// Run persists diagnostics even offline. Each network is independently backed
// off; at most one batch is attempted per tick across all networks.
func (j *Journal) Run(ctx context.Context, send BatchSender) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	j.maintain(ctx, send, ticker.C)
}

func (j *Journal) maintain(ctx context.Context, send BatchSender, ticks <-chan time.Time) {
	defer func() { _ = j.checkpoint(time.Now()) }()
	type retry struct {
		next  time.Time
		delay time.Duration
	}
	backoff := make(map[string]retry)
	var nextUpload time.Time
	batchSize := make(map[string]int)
	type eventKey struct{ net, owner, id string }
	delayed := make(map[eventKey]time.Time)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticks:
			if err := j.checkpoint(now); err != nil {
				continue
			}
			for n, b := range backoff {
				if b.next.Before(now.Add(-time.Hour)) {
					delete(backoff, n)
				}
			}
			if send == nil || now.Before(nextUpload) {
				continue
			}
			for k, until := range delayed {
				if !until.After(now) {
					delete(delayed, k)
				}
			}
			j.mu.Lock()
			var netID, token, owner string
			var batch []Event
			for _, r := range j.rows {
				s := j.sessions[r.Network]
				if !r.Pending || r.Owner != s.owner || !s.expiry.After(now) || backoff[r.Network].next.After(now) || delayed[eventKey{r.Network, r.Owner, r.Event.ID}].After(now) {
					continue
				}
				if netID == "" {
					netID = r.Network
					token = s.token
					owner = s.owner
				}
				if netID == r.Network {
					batch = append(batch, r.Event)
					if len(batch) == 16 || len(batch) == batchSize[netID] {
						break
					}
				}
			}
			j.mu.Unlock()
			if len(batch) == 0 {
				continue
			}
			// Batch uploads are bounded per device across all joined networks.
			// Jitter comes from a random event ID and staggers outage recovery.
			nextUpload = now.Add(30*time.Second + time.Duration(batch[0].ID[0]%11)*time.Second)
			wait, err := send(ctx, token, batch)
			if err != nil {
				var status httpFailure
				if errors.As(err, &status) {
					switch status {
					case 409, 413, 422:
						if len(batch) > 1 {
							batchSize[netID] = (len(batch) + 1) / 2
						} else {
							delayed[eventKey{netID, owner, batch[0].ID}] = now.Add(time.Hour)
							delete(batchSize, netID)
						}
						continue
					case 401, 403:
						j.mu.Lock()
						if j.sessions[netID].token == token {
							delete(j.sessions, netID)
						}
						j.mu.Unlock()
						delete(backoff, netID)
						continue
					}
				}
				d := backoff[netID].delay * 2
				if d < 15*time.Second {
					d = 15 * time.Second
				}
				if d > 15*time.Minute {
					d = 15 * time.Minute
				}
				if wait > d {
					d = wait
				}
				backoff[netID] = retry{now.Add(d), d}
				continue
			}
			delete(backoff, netID)
			delete(batchSize, netID)
			ack := make(map[string]bool, len(batch))
			for _, e := range batch {
				ack[e.ID] = true
			}
			j.mu.Lock()
			for i, r := range j.rows {
				if r.Pending && r.Network == netID && r.Owner == owner && ack[r.Event.ID] {
					j.rows[i].Pending = false
					j.pending--
					j.revision++
				}
			}
			j.mu.Unlock()
		}
	}
}
