package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
)

// The same loopback WebDAV mount stays in place when the storage route changes.
type scanPlaceCloud interface {
	scanCloudRoute() bool
	placeDirectGranted() bool
	accountOK() bool
	scanCloudShares(context.Context) ([]proto.Share, error)
	scanCloudList(context.Context, string, string, string) ([]proto.ScanEntry, error)
	openScanCloud(context.Context, string, string) (*http.Response, error)
}

type routedPlaceAPI struct {
	placeAPI
	cloud scanPlaceCloud
}

func (a *App) placeDirectGranted() bool {
	return a.tabManager == nil || a.isTabAccountProven()
}

func (b routedPlaceAPI) cloudOnly() bool {
	return !b.cloud.placeDirectGranted() || b.cloud.scanCloudRoute()
}

// Check before WebDAV may use any cached permissions on a new request.
func (b routedPlaceAPI) AllowPlaceMethod(method string) bool {
	if !b.cloud.accountOK() || (!b.cloud.placeDirectGranted() && !b.cloud.scanCloudRoute()) {
		return false
	}
	if !b.cloudOnly() {
		return true
	}
	switch method {
	case http.MethodHead, http.MethodGet, http.MethodOptions, "PROPFIND":
		return true
	default:
		return false
	}
}

func (a *App) placeBackend() routedPlaceAPI {
	return routedPlaceAPI{placeAPI: placeAPI{c: a.cli}, cloud: a}
}

// Prefer the same route as the open storage tab. An unavailable direct probe may
// race with the UI's next health update. Leave time for the authenticated cloud call.
func placeListing[T any](ctx context.Context, cloudMode bool, direct, cloud func(context.Context) ([]T, error)) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, placeListTimeout)
	defer cancel()
	if cloudMode {
		return cloud(ctx)
	}
	probe, done := context.WithTimeout(ctx, 4*time.Second)
	rows, err := direct(probe)
	timedOut := errors.Is(probe.Err(), context.DeadlineExceeded)
	done()
	if err == nil || ctx.Err() != nil || (!timedOut && !pmclient.IsUnreachable(err)) {
		return rows, err
	}
	return cloud(ctx)
}

func (b routedPlaceAPI) Shares(ctx context.Context) ([]proto.Share, error) {
	if !b.AllowPlaceMethod("PROPFIND") {
		return nil, os.ErrPermission
	}
	return placeListing(ctx, b.cloudOnly(), b.placeAPI.Shares, func(ctx context.Context) ([]proto.Share, error) {
		shares, err := b.cloud.scanCloudShares(ctx)
		if err != nil {
			return nil, err
		}
		readable := make([]proto.Share, 0, len(shares))
		for _, share := range shares {
			if share.Kind == "scan" && share.CanDownload {
				// The Windows view of a cloud snapshot is read only.
				share.CanUpload, share.CanDelete, share.CanCreateProject = false, false, false
				readable = append(readable, share)
			}
		}
		return readable, nil
	})
}

func (b routedPlaceAPI) ScanList(ctx context.Context, share, rel string) ([]proto.ScanEntry, error) {
	return placeListing(ctx, b.cloudOnly(), func(ctx context.Context) ([]proto.ScanEntry, error) {
		return b.placeAPI.ScanList(ctx, share, rel)
	}, func(ctx context.Context) ([]proto.ScanEntry, error) {
		return b.cloud.scanCloudList(ctx, share, rel, "")
	})
}

func (b routedPlaceAPI) OpenDownload(ctx context.Context, fileID string) (io.ReadCloser, int64, error) {
	return b.OpenDownloadAt(ctx, fileID, 0)
}

func (b routedPlaceAPI) OpenDownloadAt(ctx context.Context, fileID string, offset int64) (io.ReadCloser, int64, error) {
	// A file handle obtained from the cloud stays on that immutable revision,
	// including seeks made by Explorer after LAN or ZeroTier has recovered.
	if !isScanCloudID(fileID) {
		if !b.cloud.placeDirectGranted() {
			return nil, 0, errors.New("当前储存端身份尚未确认")
		}
		return b.placeAPI.OpenDownloadAt(ctx, fileID, offset)
	}
	if offset < 0 {
		return nil, 0, errors.New("下载偏移无效")
	}
	byteRange := ""
	if offset > 0 {
		byteRange = fmt.Sprintf("bytes=%d-", offset)
	}
	resp, err := b.cloud.openScanCloud(ctx, fileID, byteRange)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode == http.StatusOK && offset == 0 {
		return resp.Body, resp.ContentLength, nil
	}
	if resp.StatusCode == http.StatusPartialContent {
		if size, ok := placeRangeLength(resp.Header.Get("Content-Range"), offset); ok && (resp.ContentLength < 0 || size == resp.ContentLength) {
			return resp.Body, size, nil
		}
	}
	resp.Body.Close()
	return nil, 0, fmt.Errorf("云端下载区间无效（HTTP %d）", resp.StatusCode)
}

func placeRangeLength(header string, offset int64) (int64, bool) {
	v, ok := strings.CutPrefix(header, "bytes ")
	if !ok {
		return 0, false
	}
	bounds, total, ok := strings.Cut(v, "/")
	start, end, split := strings.Cut(bounds, "-")
	if !ok || !split {
		return 0, false
	}
	first, e1 := strconv.ParseInt(start, 10, 64)
	last, e2 := strconv.ParseInt(end, 10, 64)
	length, e3 := strconv.ParseInt(total, 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || first != offset || first < 0 || length <= first || last != length-1 {
		return 0, false
	}
	return length - first, true
}

func (b routedPlaceAPI) CloudListingActive() bool { return b.cloudOnly() }

func (b routedPlaceAPI) CloudFileID(id string) bool { return isScanCloudID(id) }

func (b routedPlaceAPI) OpenCloudRange(ctx context.Context, id, byteRange string) (*http.Response, error) {
	return b.cloud.openScanCloud(ctx, id, byteRange)
}
