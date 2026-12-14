package main

import (
	"context"
	"encoding/json"
	"time"

	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
)

type connectionDiagnostic struct {
	StartedAt     time.Time                        `json:"started_at"`
	ClientVersion string                           `json:"client_version"`
	Status        string                           `json:"status"`
	ElapsedMS     int64                            `json:"elapsed_ms"`
	Hello         []pmclient.ConnectionProbeReport `json:"hello"`
	Authorization authorizationDiagnostic          `json:"authorization"`
	Note          string                           `json:"note,omitempty"`
}

type authorizationDiagnostic struct {
	Source string                          `json:"source"`
	Status string                          `json:"status,omitempty"`
	Probe  *pmclient.ConnectionProbeReport `json:"probe,omitempty"`
}

func connectionStatusForLog(status string) string {
	switch status {
	case "ok", "offline", "error", "pending", "approved", "revoked", "suspended":
		return status
	default:
		return "unknown"
	}
}

func (a *App) probeStorage(d *connectionDiagnostic) (proto.DiscoverReply, error) {
	ctx, cancel := context.WithTimeout(a.workerContext(), stateProbeTimeout)
	defer cancel()
	ctx, probe := a.cli.TraceConnectionProbe(ctx)
	hello, err := a.cli.HelloCtx(ctx)
	d.Hello = append(d.Hello, probe.Report())
	return hello, err
}

func (d *connectionDiagnostic) finish(status string) {
	d.Status = connectionStatusForLog(status)
	d.ElapsedMS = time.Since(d.StartedAt).Milliseconds()
	data, err := json.Marshal(d)
	if err == nil {
		record := json.RawMessage(data)
		appendConnectionLog(record)
		queueConnectionDiagnostic(record)
	}
}
