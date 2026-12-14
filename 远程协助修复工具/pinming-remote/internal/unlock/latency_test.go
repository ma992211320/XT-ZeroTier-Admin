package unlock

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type latencyTransport func(*http.Request) (*http.Response, error)

func (f latencyTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type latencyBody struct {
	io.Reader
	wait time.Duration
}

func (b *latencyBody) Read(p []byte) (int, error) {
	time.Sleep(b.wait)
	b.wait = 0
	return b.Reader.Read(p)
}

func TestRunLatency(t *testing.T) {
	const delay = 20 * time.Millisecond
	for _, tc := range []struct {
		name, body, status string
		err                error
	}{
		{"supported", `{"code":0}`, Yes, nil},
		{"restricted", `{"code":-10403}`, No, nil},
		{"invalid response", `<html>error</html>`, Failed, nil},
		{"network failure", "", Failed, fmt.Errorf("connection failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &http.Client{Transport: latencyTransport(func(r *http.Request) (*http.Response, error) {
				time.Sleep(delay)
				if tc.err != nil {
					return nil, tc.err
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Request: r,
					Body: io.NopCloser(&latencyBody{Reader: strings.NewReader(tc.body), wait: delay})}, nil
			})}
			it := Run(context.Background(), c, []string{"哔哩哔哩大陆"})[0]
			minimum := delay.Milliseconds()
			if tc.err == nil {
				minimum *= 2 // 包括读取响应的时间。
			}
			if it.Status != tc.status || it.LatencyMS < minimum {
				t.Fatalf("result = %+v, want status %s and latency >= %d ms", it, tc.status, minimum)
			}
		})
	}
}

func TestRunLatencyIncludesAllRequests(t *testing.T) {
	const delay = 20 * time.Millisecond
	requests := 0
	c := &http.Client{Transport: latencyTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		time.Sleep(delay)
		body := `<body data-geo="TW">`
		switch r.URL.Path {
		case "/ajax/getdeviceid.php":
			body = `{"deviceid":"abc"}`
		case "/ajax/token.php":
			body = `{"animeSn":1}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Request: r,
			Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	it := Run(context.Background(), c, []string{"Bahamut Anime"})[0]
	if requests != 3 || it.Status != Yes || it.Region != "TW" || it.LatencyMS < (3*delay).Milliseconds() {
		t.Fatalf("requests = %d, result = %+v; want all three requests timed", requests, it)
	}
}

func TestRunUnknownHasNoLatency(t *testing.T) {
	it := Run(context.Background(), &http.Client{}, []string{"unknown"})[0]
	if it.Status != Failed || it.LatencyMS != -1 {
		t.Fatalf("unknown check = %+v, want failed and no latency", it)
	}
}
