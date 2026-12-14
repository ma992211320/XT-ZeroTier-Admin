//go:build windows && amd64

package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"net/netip"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"pinming-remote/internal/boxrelay"
	"pinming-remote/internal/boxrelayclient"
	"pinming-remote/internal/boxrelaydriver"
	"pinming-remote/internal/boxrelaystream"
	"pinming-remote/internal/relayjournal"
)

type networkTask struct {
	local      boxrelayclient.Local
	cancel     context.CancelFunc
	done       chan struct{}
	active     atomic.Int32
	memberLink atomic.Pointer[packetLink]
}

const maxLocalNetworks = 16

var interfaceChanged = make(chan struct{}, 1)

// Register the callback once. The OS owns notification rows only while the
// callback runs; only an edge is queued, never an OS-owned pointer.
var adapterCallback = windows.NewCallback(func(_, _, _ uintptr) uintptr {
	select {
	case interfaceChanged <- struct{}{}:
	default:
	}
	return 0
})

func watchAdapters() func() {
	var ip, iface windows.Handle
	_ = windows.NotifyUnicastIpAddressChange(windows.AF_INET, adapterCallback, nil, false, &ip)
	_ = windows.NotifyIpInterfaceChange(windows.AF_INET, adapterCallback, nil, false, &iface)
	return func() {
		if ip != 0 {
			_ = windows.CancelMibChangeNotify2(ip)
		}
		if iface != 0 {
			_ = windows.CancelMibChangeNotify2(iface)
		}
	}
}

func runRelay(ctx context.Context, j *relayjournal.Journal, refresh <-chan struct{}, memberReady *atomic.Bool) error {
	tasks := map[string]*networkTask{}
	limits := &hostLimits{probes: make(chan struct{}, 4), register: make(chan struct{}, 4), serverFlows: make(chan struct{}, 16), memberReady: memberReady}
	defer func() {
		for _, t := range tasks {
			t.cancel()
		}
		for _, t := range tasks {
			<-t.done
		}
	}()
	unwatch := watchAdapters()
	defer unwatch()
	metrics := time.NewTicker(5 * time.Second)
	defer metrics.Stop()
	for ctx.Err() == nil {
		scan, stop := context.WithTimeout(ctx, 8*time.Second)
		networks, err := boxrelayclient.Discover(scan)
		stop()
		// Local identity or adapter unavailable: close the filter and let Windows
		// immediately resume its own path. An unreachable website uses lease expiry.
		if err != nil {
			networks = nil
		}
		owners := make(map[netip.Addr]int)
		for _, n := range networks {
			owners[n.IP]++
		}
		for k, t := range tasks {
			newLocal, ok := networks[k]
			if !ok || owners[newLocal.IP] != 1 || t.local.Node != newLocal.Node || t.local.IP != newLocal.IP || t.local.IfIndex != newLocal.IfIndex {
				t.cancel()
				<-t.done
				delete(tasks, k)
			}
		}
		ids := make([]string, 0, len(networks))
		for id := range networks {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			n := networks[id]
			if tasks[id] != nil || owners[n.IP] != 1 || len(tasks) >= maxLocalNetworks {
				continue
			}
			child, cancel := context.WithCancel(ctx)
			t := &networkTask{local: n, cancel: cancel, done: make(chan struct{})}
			tasks[id] = t
			go func() { defer close(t.done); runNetwork(child, t, j, limits) }()
		}
		interval := 45 * time.Second
		if err != nil {
			interval = 10 * time.Second
		}
		issue := ""
		if err != nil {
			issue = err.Error()
		} else if len(tasks) == 0 {
			issue = "no_eligible_network"
		}
		j.SetLocalCheck(issue)
		firstRetry := time.Now().Add(3 * time.Second)
		deadline := time.NewTimer(interval)
	wait:
		for {
			select {
			case <-ctx.Done():
				deadline.Stop()
				return nil
			case <-deadline.C:
				break wait
			case <-refresh:
				if delay := time.Until(firstRetry); delay > 0 {
					deadline.Reset(delay)
					select {
					case <-ctx.Done():
						deadline.Stop()
						return nil
					case <-deadline.C:
					}
				}
				break wait
			case <-interfaceChanged:
				// Debounce bursts of Windows notifications for the same change.
				deadline.Reset(1500 * time.Millisecond)
				select {
				case <-ctx.Done():
					deadline.Stop()
					return nil
				case <-deadline.C:
				}
				break wait
			case <-metrics.C:
				active := 0
				for _, t := range tasks {
					active += int(t.active.Load())
				}
				j.SetUsage(active, limits.sent.Load(), limits.received.Load())
			}
		}
		deadline.Stop()
	}
	return nil
}

type directoryResult struct {
	roster boxrelayclient.Roster
	err    error
}

func runNetwork(ctx context.Context, t *networkTask, j *relayjournal.Journal, limits *hostLimits) {
	local := t.local
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return
	}
	results := make(chan directoryResult, 1)
	var refresh sync.WaitGroup
	defer refresh.Wait()
	request := func() {
		refresh.Add(1)
		go func() {
			defer refresh.Done()
			select {
			case limits.register <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-limits.register }()
			call, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			r, err := boxrelayclient.Register(call, local, key.PublicKey().Bytes())
			select {
			case results <- directoryResult{r, err}:
			case <-ctx.Done():
			}
		}()
	}
	server := boxrelaystream.NewClient(boxrelaystream.DefaultEndpoint)
	var proxy *serverProxy
	var targets []netip.AddrPort
	var prefix netip.Prefix
	var targetLease, nextTargets, nextProxyOpen time.Time
	type targetList struct {
		id    uint64
		token string
		scope boxrelaystream.TargetScope
		err   error
	}
	targetReplies := make(chan targetList, 1)
	var lookup context.CancelFunc
	var targetRequest uint64
	stopProxy := func() {
		if proxy != nil {
			proxy.close()
			proxy = nil
		}
	}
	revokeServer := func() {
		targetRequest++
		server.UpdateToken("", time.Time{})
		if lookup != nil {
			lookup()
			lookup = nil
		}
		stopProxy()
		targets = nil
		prefix = netip.Prefix{}
		targetLease = time.Time{}
		nextTargets = time.Time{}
	}
	var link *packetLink
	var engine *boxrelay.Engine
	var roster boxrelayclient.Roster
	var installed []boxrelay.Member
	names := make(map[netip.Addr]string)
	incidents := make(map[netip.AddrPort]incident)
	stop := func() {
		if link != nil {
			t.memberLink.Store(nil)
			link.close()
			link = nil
		}
		t.active.Store(0)
	}
	reset := func() {
		revokeServer()
		stop()
		engine = nil
		installed = nil
		roster = boxrelayclient.Roster{}
		clear(incidents)
		clear(names)
		j.SetSession(local.Network, "", time.Time{}, local.Node)
	}
	defer func() { reset(); j.SetEngineState(local.Network, "", 0, 0) }()
	backendAvailable := false
	j.SetEngineState(local.Network, "directory_unavailable", 0, 0)
	timer := time.NewTicker(300 * time.Millisecond)
	defer timer.Stop()
	var nextRefresh, validUntil, nextOpen, nextStatus time.Time
	pending, changed := false, false
	for ctx.Err() == nil {
		now := time.Now()
		if !pending && !now.Before(nextRefresh) {
			request()
			pending = true
		}
		if !roster.Expires.IsZero() && !now.Before(roster.Expires) {
			reset()
		}
		if !roster.Expires.IsZero() && now.Before(roster.Expires) && (changed || !now.Before(validUntil)) {
			changed = false
			members := make([]boxrelay.Member, 0, len(roster.Members))
			validUntil = roster.Expires
			for _, m := range roster.Members {
				if now.Before(m.Expires) {
					members = append(members, m.Member)
					if m.Expires.Before(validUntil) {
						validUntil = m.Expires
					}
				}
			}
			sort.Slice(members, func(i, k int) bool { return members[i].ID < members[k].ID })
			if !sameMembers(installed, members) || engine == nil {
				// A removed or rekeyed member is no longer allowed to capture or send.
				stop()
				var e error
				if engine == nil {
					engine, e = boxrelay.New(local.Network, local.Node, key.Bytes(), members)
				} else {
					e = engine.UpdateMembers(members)
				}
				if e != nil {
					reset()
					j.SetEngineState(local.Network, "engine_unavailable", 0, 0)
				} else {
					installed = members
					if len(members) < 2 {
						j.SetEngineState(local.Network, "no_peers", 0, 0)
					}
					clear(names)
					for _, m := range members {
						names[m.IP] = m.ID
					}
					nextOpen = time.Time{}
				}
			}
			if link != nil {
				until := validUntil
				link.lease.Store(&until)
			}
		}
		if link != nil && (link.ctx.Err() != nil || !limits.memberReady.Load()) {
			stop()
			nextOpen = now.Add(3 * time.Second)
		}
		if limits.memberReady.Load() && link == nil && engine != nil && len(installed) > 1 && now.Before(validUntil) && !now.Before(nextOpen) {
			peers := make([]netip.Addr, 0, len(installed)-1)
			for _, m := range installed {
				if m.ID != local.Node {
					peers = append(peers, m.IP)
				}
			}
			filters, e := boxrelaydriver.Filters(local.IfIndex, local.IP, peers)
			if e != nil {
				e = &boxrelaydriver.SetupFailure{Stage: "capture_filter", Cause: e}
			} else {
				link, e = openLink(ctx, local, engine, filters, validUntil, limits)
				if e == nil {
					t.memberLink.Store(link)
				}
			}
			if e != nil {
				nextOpen = now.Add(8 * time.Second)
				var failure *boxrelaydriver.SetupFailure
				if errors.As(e, &failure) {
					var code syscall.Errno
					errors.As(e, &code)
					j.SetMemberSetupFailure(local.Network, local.IfIndex, failure.Stage, uint32(code))
				} else {
					j.SetEngineState(local.Network, "driver_unavailable", 0, 0)
				}
			}
		}
		if roster.ServerRelay && now.Before(roster.Expires) && lookup == nil && !now.Before(nextTargets) {
			call, cancel := context.WithTimeout(ctx, 8*time.Second)
			lookup = cancel
			token := roster.Token
			targetRequest++
			id := targetRequest
			refresh.Add(1)
			go func() {
				defer refresh.Done()
				defer cancel()
				scope, err := server.Scope(call)
				select {
				case targetReplies <- targetList{id, token, scope, err}:
				case <-ctx.Done():
				}
			}()
		}
		if proxy != nil && (proxy.ctx.Err() != nil || !now.Before(targetLease)) {
			stopProxy()
			nextProxyOpen = now.Add(time.Second)
		}
		if proxy == nil && (len(targets) > 0 || prefix.IsValid()) && now.Before(targetLease) && !now.Before(nextProxyOpen) {
			proxy, _ = openServerProxy(ctx, t, server, targets, prefix, limits, j.RecordServerHandoff)
			nextProxyOpen = now.Add(8 * time.Second)
		}
		if link != nil {
			sent := link.tick(now)
			if len(sent) > 0 || !now.Before(nextStatus) {
				trials, verified := recordStates(local.Network, engine.Status(now), sent, names, incidents, j, now)
				t.active.Store(int32(trials + verified))
				state := "ready"
				if !backendAvailable {
					state = "directory_unavailable"
				}
				j.SetEngineState(local.Network, state, trials, verified)
				nextStatus = now.Add(time.Second)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case result := <-targetReplies:
			// An older completion may arrive after a capability/lease was replaced.
			if result.id != targetRequest || result.token != roster.Token {
				continue
			}
			if lookup != nil {
				lookup()
				lookup = nil
			}
			nextTargets = now.Add(8 * time.Second)
			if result.err == nil && roster.ServerRelay && now.Before(roster.Expires) {
				scopePrefix := result.scope.Prefix
				if !scopePrefix.Addr().Is4() || scopePrefix.Bits() == 0 || !scopePrefix.Contains(local.IP) {
					scopePrefix = netip.Prefix{}
				}
				list := result.scope.Targets[:0]
				for _, entry := range result.scope.Targets {
					if entry.Addr() != local.IP {
						list = append(list, entry)
					}
				}
				slices.SortFunc(list, func(a, b netip.AddrPort) int { return a.Compare(b) })
				if prefix != scopePrefix || !slices.Equal(targets, list) {
					prefix = scopePrefix
					stopProxy()
					targets = list
					nextProxyOpen = time.Time{}
				}
				targetLease = roster.Expires
				nextTargets = roster.Expires
			}
		case reply := <-results:
			pending = false
			backendAvailable = reply.err == nil
			if !backendAvailable {
				state := "directory_unavailable"
				switch reply.err {
				case boxrelayclient.ErrLocalIdentity, boxrelayclient.ErrIdentityDir, boxrelayclient.ErrIdentityFile, boxrelayclient.ErrIdentityACL, boxrelayclient.ErrIdentityKey:
					state = reply.err.Error()
				}
				j.SetEngineState(local.Network, state, 0, 0)
			}
			nextRefresh = time.Now().Add(23*time.Second + time.Duration(key.Bytes()[0]%9)*time.Second)
			if reply.err == nil {
				if lookup != nil && reply.roster.Token != roster.Token {
					lookup()
					lookup = nil
				}
				roster = reply.roster
				if roster.ServerRelay {
					server.UpdateToken(roster.Token, roster.Expires)
					nextTargets = time.Time{}
				} else {
					revokeServer()
				}
				changed = true
				j.SetSession(local.Network, roster.Token, roster.Expires, local.Node)
			} else if errors.Is(reply.err, boxrelayclient.ErrDenied) {
				reset()
			} else {
				nextRefresh = time.Now().Add(8 * time.Second)
			}
		}
	}
}

func sameMembers(a, b []boxrelay.Member) bool {
	if len(a) != len(b) {
		return false
	}
	for i, m := range a {
		if m.ID != b[i].ID || m.IP != b[i].IP || !bytes.Equal(m.PublicKey, b[i].PublicKey) {
			return false
		}
	}
	return true
}
