package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"pinming-projects/internal/account"
	"pinming-projects/internal/panel"
)

func TestConnectionUploadQueuesOnlyWithSession(t *testing.T) {
	u := connectionDiagnosticUploader{
		queue: make(chan connectionUploadEntry, connectionUploadQueueSize),
		load:  func() (*account.File, error) { return nil, nil },
	}
	u.enqueue(json.RawMessage(`{"ok":false}`))
	if len(u.queue) != 0 {
		t.Fatal("诊断不能以未登录状态入队")
	}
}

func TestConnectionUploadRetriesAuthenticatedBatch(t *testing.T) {
	var tries int
	var waits []time.Duration
	session := &account.File{User: panel.User{ID: 2}, Token: "first-token"}
	u := connectionDiagnosticUploader{
		load: func() (*account.File, error) { return session, nil },
		wait: func(d time.Duration) { waits = append(waits, d) },
		send: func(token string, records []json.RawMessage) error {
			tries++
			if len(records) != 2 || string(records[0]) != `{"ok":true}` || string(records[1]) != `{"ok":false}` {
				t.Fatalf("错误的诊断批次 %s", records)
			}
			if tries == 1 {
				if token != "first-token" {
					t.Fatal("首次发送未使用当前网站令牌")
				}
				session.Token = "new-token"
				return errors.New("temporary network outage")
			}
			if token != "new-token" {
				t.Fatal("重试没有重新读取网站令牌")
			}
			return nil
		},
	}
	u.upload([]connectionUploadEntry{
		{accountID: 1, record: json.RawMessage(`{"belongsToOtherUser":true}`)},
		{accountID: 2, record: json.RawMessage(`{"ok":true}`)},
		{accountID: 2, record: json.RawMessage(`{"ok":false}`)},
	})
	if tries != 2 || !slices.Equal(waits, []time.Duration{5 * time.Second}) {
		t.Fatalf("发送 %d 次，等待 %v", tries, waits)
	}
}

func TestConnectionUploadPermanentErrorDoesNotRetry(t *testing.T) {
	var tries int
	u := connectionDiagnosticUploader{
		load: func() (*account.File, error) { return &account.File{User: panel.User{ID: 2}, Token: "token"}, nil },
		wait: func(time.Duration) { t.Fatal("令牌无效时不应等待重试") },
		send: func(string, []json.RawMessage) error {
			tries++
			return &panel.APIError{Code: "TOKEN_INVALID", HTTP: http.StatusUnauthorized}
		},
	}
	u.upload([]connectionUploadEntry{{accountID: 2, record: json.RawMessage(`{"ok":true}`)}})
	if tries != 1 {
		t.Fatalf("发送次数 = %d", tries)
	}
}

func TestConnectionUploadBatchLimit(t *testing.T) {
	u := connectionDiagnosticUploader{queue: make(chan connectionUploadEntry, connectionUploadQueueSize)}
	entry := connectionUploadEntry{accountID: 2, record: json.RawMessage(`{"ok":true}`)}
	for range connectionUploadBatchSize {
		u.queue <- entry
	}
	if batch := u.takeBatch(entry); len(batch) != connectionUploadBatchSize || len(u.queue) != 1 {
		t.Fatalf("本批 %d 条，剩余 %d 条", len(batch), len(u.queue))
	}
}
