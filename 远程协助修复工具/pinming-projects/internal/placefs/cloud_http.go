// Cloud reads retain the immutable object revision across Explorer's successive
// HTTP Range requests. Directory and metadata operations use the WebDAV FS.
package placefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

type cloudReader interface {
	CloudListingActive() bool
	CloudFileID(string) bool
	OpenCloudRange(context.Context, string, string) (*http.Response, error)
}

type cloudLease struct {
	id, etag string
	size     int64
	mtime    time.Time
	until    time.Time
}

func (l cloudLease) matches(validator string) bool {
	if validator == l.etag && validator != "" {
		return true
	}
	t, err := http.ParseTime(validator)
	return err == nil && !l.mtime.IsZero() && l.mtime.Truncate(time.Second).Equal(t)
}

type cloudPlaceHandler struct {
	fs     *FS
	api    cloudReader
	next   http.Handler
	prefix string
	mu     sync.Mutex
	recent map[string]cloudLease
}

func (h *cloudPlaceHandler) lookup(key string) (cloudLease, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	l, ok := h.recent[key]
	if ok && !time.Now().Before(l.until) {
		delete(h.recent, key)
		ok = false
	}
	return l, ok
}

func (h *cloudPlaceHandler) remember(key string, lease cloudLease) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// One scoped mount only retains small descriptors, never file contents.
	if len(h.recent) >= 512 {
		var oldest string
		var earliest time.Time
		for k, v := range h.recent {
			if oldest == "" || v.until.Before(earliest) {
				earliest, oldest = v.until, k
			}
		}
		delete(h.recent, oldest)
	}
	lease.until = time.Now().Add(30 * time.Minute)
	h.recent[key] = lease
}

func (h *cloudPlaceHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.next.ServeHTTP(w, r)
		return
	}
	key := path.Clean("/" + strings.TrimPrefix(r.URL.Path, h.prefix))
	rng := r.Header.Get("Range")
	lease, found := h.lookup(key)
	validator := r.Header.Get("If-Range")
	continuation := rng != "" && found && (lease.matches(validator) || validator == "" && !strings.HasPrefix(rng, "bytes=0-"))
	if !continuation {
		if strings.HasPrefix(validator, "\"xt-scan-") && rng != "" {
			http.Error(w, "File version changed", http.StatusPreconditionFailed)
			return
		}
		if !h.api.CloudListingActive() {
			h.next.ServeHTTP(w, r)
			return
		}
		n, err := h.fs.resolve(r.Context(), key)
		if err != nil {
			cloudReadError(w, err)
			return
		}
		if n.kind != kindFile || !n.exists || !h.api.CloudFileID(n.file.ID) {
			h.next.ServeHTTP(w, r)
			return
		}
		if !n.share.CanDownload {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		idHash := sha256.Sum256([]byte(n.file.ID))
		lease = cloudLease{id: n.file.ID, size: n.file.Size, mtime: parseMod(n.file.ModTime), etag: "\"xt-scan-" + hex.EncodeToString(idHash[:]) + "\""}
	}
	if validator != "" && !lease.matches(validator) {
		rng = ""
	}
	head := r.Method == http.MethodHead
	if head && lease.size > 0 {
		rng = "bytes=0-0"
	}
	resp, err := h.api.OpenCloudRange(r.Context(), lease.id, rng)
	if err != nil {
		cloudReadError(w, err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(lease.size, 10))
			w.WriteHeader(resp.StatusCode)
			return
		}
		http.Error(w, "Cloud read failed", http.StatusBadGateway)
		return
	}
	if rng != "" {
		if resp.StatusCode != http.StatusPartialContent || !validCloudRange(rng, resp.Header.Get("Content-Range"), lease.size, resp.ContentLength) {
			http.Error(w, "Invalid cloud range", http.StatusBadGateway)
			return
		}
	} else if resp.StatusCode != http.StatusOK || resp.ContentLength >= 0 && resp.ContentLength != lease.size {
		http.Error(w, "Invalid cloud revision", http.StatusBadGateway)
		return
	}
	h.remember(key, lease)
	w.Header().Set("ETag", lease.etag)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", fileContentType(key))
	w.Header().Set("Cache-Control", "private, no-store")
	if !lease.mtime.IsZero() {
		w.Header().Set("Last-Modified", lease.mtime.UTC().Format(http.TimeFormat))
	}
	if head {
		w.Header().Set("Content-Length", strconv.FormatInt(lease.size, 10))
		w.WriteHeader(http.StatusOK)
		return
	}
	if v := resp.Header.Get("Content-Range"); v != "" {
		w.Header().Set("Content-Range", v)
	}
	if resp.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func cloudReadError(w http.ResponseWriter, err error) {
	code := http.StatusBadGateway
	if errors.Is(err, os.ErrPermission) {
		code = http.StatusForbidden
	}
	if errors.Is(err, os.ErrNotExist) {
		code = http.StatusNotFound
	}
	http.Error(w, http.StatusText(code), code)
}

func validCloudRange(request, reply string, size, n int64) bool {
	req, ok := strings.CutPrefix(request, "bytes=")
	if !ok || size <= 0 {
		return false
	}
	left, right, ok := strings.Cut(req, "-")
	if !ok {
		return false
	}
	var start int64
	end := size - 1
	if left == "" {
		suffix, err := strconv.ParseInt(right, 10, 64)
		if err != nil || suffix <= 0 {
			return false
		}
		if suffix < size {
			start = size - suffix
		}
	} else {
		var err error
		start, err = strconv.ParseInt(left, 10, 64)
		if err != nil || start < 0 || start >= size {
			return false
		}
		if right != "" {
			last, err := strconv.ParseInt(right, 10, 64)
			if err != nil || last < start {
				return false
			}
			if last < end {
				end = last
			}
		}
	}
	expect := "bytes " + strconv.FormatInt(start, 10) + "-" + strconv.FormatInt(end, 10) + "/" + strconv.FormatInt(size, 10)
	return reply == expect && (n < 0 || n == end-start+1)
}

// A cached direct directory contains different file handles from a cloud
// snapshot. Invalidate only the listings when the route changes; active reads
// and their immutable range leases keep running.
func (fs *FS) refreshPlaceRoute() uint64 {
	mode, ok := fs.Backend.(interface{ CloudListingActive() bool })
	if !ok {
		return 0
	}
	cloud := mode.CloudListingActive()
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if !fs.routeSeen || fs.cloudRoute != cloud {
		fs.routeSeen, fs.cloudRoute = true, cloud
		fs.routeGeneration++
		fs.shares = nil
		clear(fs.scans)
	}
	return fs.routeGeneration
}
