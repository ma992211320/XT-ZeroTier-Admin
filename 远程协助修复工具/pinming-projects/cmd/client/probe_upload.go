package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"pinming-projects/internal/account"
	"pinming-projects/internal/panel"
)

const (
	connectionUploadQueueSize = 128
	connectionUploadBatchSize = 16
	// Leave room for the JSON envelope and commas within the website's 64 KiB cap.
	connectionUploadMaxRecord = 4*1024 - 3
	connectionUploadInterval  = time.Minute
)

type connectionUploadEntry struct {
	accountID int
	record    json.RawMessage
}

type connectionDiagnosticUploader struct {
	once  sync.Once
	queue chan connectionUploadEntry
	load  func() (*account.File, error)
	send  func(token string, records []json.RawMessage) error
	wait  func(time.Duration)
}

var connectionDiagnostics = connectionDiagnosticUploader{
	queue: make(chan connectionUploadEntry, connectionUploadQueueSize),
	load:  account.Load,
	send:  panel.New(panel.DefaultBase).ReportProjectConnectionDiagnostics,
	wait:  time.Sleep,
}

func queueConnectionDiagnostic(record json.RawMessage) {
	connectionDiagnostics.enqueue(record)
}

func (u *connectionDiagnosticUploader) enqueue(record json.RawMessage) {
	if len(record) == 0 || len(record) > connectionUploadMaxRecord {
		return
	}
	// Marshal copies and bounds the escaped bytes that will be sent on the wire.
	encoded, err := json.Marshal(record)
	if err != nil || len(encoded) > connectionUploadMaxRecord {
		return
	}
	session := u.session()
	if session == nil {
		return
	}
	entry := connectionUploadEntry{accountID: session.User.ID, record: encoded}
	select {
	case u.queue <- entry:
		u.once.Do(func() { go u.run() })
	default:
		// 短时离线时在内存保留待上传记录；队列满时该条仍可从本机日志查看。
	}
}

func (u *connectionDiagnosticUploader) session() *account.File {
	session, err := u.load()
	if err != nil || session == nil || session.User.ID <= 0 || session.Token == "" {
		return nil
	}
	return session
}

func (u *connectionDiagnosticUploader) run() {
	for first := range u.queue {
		u.wait(connectionUploadInterval)
		u.upload(u.takeBatch(first))
	}
}

func (u *connectionDiagnosticUploader) takeBatch(first connectionUploadEntry) []connectionUploadEntry {
	batch := make([]connectionUploadEntry, 1, connectionUploadBatchSize)
	batch[0] = first
	for len(batch) < connectionUploadBatchSize {
		select {
		case entry, ok := <-u.queue:
			if !ok {
				return batch
			}
			batch = append(batch, entry)
		default:
			return batch
		}
	}
	return batch
}

func (u *connectionDiagnosticUploader) upload(batch []connectionUploadEntry) {
	for _, delay := range [...]time.Duration{0, 5 * time.Second, 15 * time.Second, 30 * time.Second} {
		if delay > 0 {
			u.wait(delay)
		}
		session := u.session()
		if session == nil {
			return
		}
		records := make([]json.RawMessage, 0, len(batch))
		for _, entry := range batch {
			if entry.accountID == session.User.ID {
				records = append(records, entry.record)
			}
		}
		if len(records) == 0 || !retryConnectionUpload(u.send(session.Token, records)) {
			return
		}
	}
}

func retryConnectionUpload(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *panel.APIError
	if !errors.As(err, &apiErr) {
		return true
	}
	return apiErr.HTTP == http.StatusRequestTimeout || apiErr.HTTP == http.StatusTooManyRequests || apiErr.HTTP >= 500
}
