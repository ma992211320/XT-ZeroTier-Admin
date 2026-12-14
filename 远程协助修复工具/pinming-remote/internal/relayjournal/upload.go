package relayjournal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const eventsURL = "https://zero.kj1001.top/api/box/relay/events"

type httpFailure int

func (e httpFailure) Error() string { return fmt.Sprintf("中转事件接口返回 %d", int(e)) }

// Never follow a redirect with a machine credential, including same-origin
// paths outside this API. No endpoint or destination is supplied by a peer.
var reportClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func SendEvents(ctx context.Context, token string, events []Event) (time.Duration, error) {
	if token == "" || len(events) == 0 || len(events) > 16 {
		return 0, errors.New("无效中转事件批次")
	}
	data, err := json.Marshal(struct {
		Events []Event `json:"events"`
	}{events})
	if err != nil {
		return 0, err
	}
	if len(data) > 16<<10 {
		return 0, errors.New("中转事件批次过大")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, eventsURL, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := reportClient.Do(req)
	if err != nil {
		return 0, errors.New("中转事件接口暂不可达")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var wait time.Duration
		if resp.StatusCode == 429 || resp.StatusCode == 503 {
			if sec, e := strconv.Atoi(resp.Header.Get("Retry-After")); e == nil && sec >= 0 {
				if sec > 86400 {
					sec = 86400
				}
				wait = time.Duration(sec) * time.Second
			}
			if deadline, e := http.ParseTime(resp.Header.Get("Retry-After")); e == nil {
				wait = time.Until(deadline)
				if wait > 24*time.Hour {
					wait = 24 * time.Hour
				}
			}
		}
		return wait, httpFailure(resp.StatusCode)
	}
	var ack struct {
		OK   bool `json:"ok"`
		Data struct {
			Accepted   int `json:"accepted"`
			Duplicates int `json:"duplicates"`
			Expired    int `json:"expired"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2048)).Decode(&ack) != nil || !ack.OK || ack.Data.Accepted < 0 || ack.Data.Duplicates < 0 || ack.Data.Expired < 0 || ack.Data.Accepted > len(events) || ack.Data.Duplicates > len(events) || ack.Data.Expired > len(events) || ack.Data.Accepted+ack.Data.Duplicates+ack.Data.Expired != len(events) {
		return 0, errors.New("中转事件批次未得到完整确认")
	}
	return 0, nil
}
