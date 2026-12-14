package main

import (
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync/atomic"
	"time"
)

type websiteTransport struct {
	host     string
	primary  http.RoundTripper
	fallback http.RoundTripper
}

func newWebsiteTransport(fallback http.RoundTripper) http.RoundTripper {
	site, _ := url.Parse(apiBase)
	primary := http.DefaultTransport.(*http.Transport).Clone()
	primary.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	primary.TLSHandshakeTimeout = 5 * time.Second
	primary.ResponseHeaderTimeout = 10 * time.Second
	return websiteTransport{host: site.Hostname(), primary: primary, fallback: fallback}
}

func (transport websiteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Hostname() != transport.host ||
		(req.URL.Port() != "" && req.URL.Port() != "443") {
		return transport.primary.RoundTrip(req)
	}
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	first := req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	resp, err := transport.primary.RoundTrip(first)
	readOnly := req.Method == http.MethodGet || req.Method == http.MethodHead
	// A write is safe to retry only before the first transport obtained a connection.
	if err == nil || req.Context().Err() != nil || (!readOnly && connected.Load()) {
		return resp, err
	}
	retry := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return resp, err
		}
		retry.Body, err = req.GetBody()
		if err != nil {
			return nil, err
		}
	}
	return transport.fallback.RoundTrip(retry)
}
