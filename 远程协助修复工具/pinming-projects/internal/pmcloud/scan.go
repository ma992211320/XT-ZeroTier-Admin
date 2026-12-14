package pmcloud

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"pinming-projects/internal/cloudio"
	"strings"
	"time"
)

type ScanRetainState struct {
	Enabled bool              `json:"enabled"`
	Shares  []string          `json:"retain_shares"`
	Active  map[string]string `json:"active_snapshots"`
}

type ScanEntry struct {
	Path   string `json:"path"`
	Dir    bool   `json:"is_dir"`
	MTime  int64  `json:"mtime"`
	FileID int64  `json:"file_id,omitempty"`
}

func (s *Storage) ScanRetain(ctx context.Context, id string, on *bool) (ScanRetainState, error) {
	b := map[string]any{}
	if id != "" {
		b["share_id"] = id
	}
	if on != nil {
		b["on"] = *on
	}
	var r ScanRetainState
	err := s.Call(ctx, "/api/desktop/software/pmcloud/scan/retain", s.with(b), &r)
	return r, err
}

// ScanBegin opens a replacement snapshot for id. fileCount is the number of files the
// device is about to sync (0 when unknown); the site shows it as first-sync progress.
// previous is the snapshot of the interrupted round whose entries the site kept for
// ScanReuse, or "" when there is none.
func (s *Storage) ScanBegin(ctx context.Context, id, root string, fileCount int) (snapshot, previous string, err error) {
	var r struct {
		Snapshot string `json:"snapshot"`
		Previous string `json:"previous"`
	}
	err = s.Call(ctx, "/api/desktop/software/pmcloud/scan/begin", s.with(map[string]any{"share_id": id, "source_identity": root, "file_count": fileCount}), &r)
	if err == nil && r.Snapshot == "" {
		err = errors.New("网站没有返回扫描批次")
	}
	return r.Snapshot, r.Previous, err
}

// ScanReuseItem is one file offered to the site for reuse: path, size and modification
// time only. The file is not opened.
type ScanReuseItem struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
}

// ScanReuse asks the site which of these files the interrupted round (previous) already
// registered with the same size and modification time. It returns one file id per item;
// 0 means the file must go the usual way (read, hash, ScanInit). At most 500 items.
func (s *Storage) ScanReuse(ctx context.Context, id, snapshot, previous string, files []ScanReuseItem) ([]int64, error) {
	if len(files) == 0 || len(files) > 500 {
		return nil, errors.New("批量核对每批最多 500 个文件")
	}
	var r struct {
		FileIDs []int64 `json:"file_ids"`
	}
	err := s.Call(ctx, "/api/desktop/software/pmcloud/scan/reuse", s.with(map[string]any{"share_id": id, "snapshot": snapshot, "previous": previous, "entries": files}), &r)
	if err == nil && len(r.FileIDs) != len(files) {
		err = errors.New("网站返回的核对结果数量不对")
	}
	return r.FileIDs, err
}
func (s *Storage) ScanInit(ctx context.Context, id, snapshot, op, dir, name string, size int64, sha string) (UploadPlan, error) {
	var p UploadPlan
	err := s.Call(ctx, "/api/desktop/software/pmcloud/scan/init", s.with(map[string]any{"share_id": id, "snapshot": snapshot, "op_id": op, "rel_dir": dir, "name": name, "size": size, "sha256": sha}), &p)
	if err == nil && p.FileID < 1 {
		err = errors.New("网站没有返回有效的文件标识")
	}
	return p, err
}
func (s *Storage) ScanComplete(ctx context.Context, id, snapshot string, file int64) error {
	return s.Call(ctx, "/api/desktop/software/pmcloud/scan/complete", s.with(map[string]any{"share_id": id, "snapshot": snapshot, "file_id": file}), nil)
}
func (s *Storage) ScanEntries(ctx context.Context, id, snapshot string, entries []ScanEntry) error {
	return s.Call(ctx, "/api/desktop/software/pmcloud/scan/entries", s.with(map[string]any{"share_id": id, "snapshot": snapshot, "entries": entries}), nil)
}
func (s *Storage) ScanCommit(ctx context.Context, id, snapshot string, count int) error {
	var r struct {
		Published bool `json:"published"`
	}
	// Publishing a large manifest includes database validation and collection of
	// the previous revision. Use a separate deadline for this operation; keep
	// the transport, cookies, redirects and deadlines of unrelated calls intact.
	base := s.client()
	api := s.API
	api.HTTP = &http.Client{Transport: base.Transport, CheckRedirect: base.CheckRedirect, Jar: base.Jar, Timeout: 5 * time.Minute}
	err := api.Call(ctx, "/api/desktop/software/pmcloud/scan/commit", s.with(map[string]any{"share_id": id, "snapshot": snapshot, "entry_count": count}), &r)
	if err == nil && !r.Published {
		return errors.New("网站未确认发布")
	}
	return err
}

// PutScanParts hashes the exact bytes sent from the already-open source. A
// successful return allows the caller to finalize the multipart upload.
func PutScanParts(ctx context.Context, f *os.File, size int64, sha string, p UploadPlan) error {
	buf := make([]byte, min(size, p.PartSize))
	return putScanParts(ctx, p, size, sha, func(off int64, n int) ([]byte, error) {
		b := buf[:n]
		if _, err := io.ReadFull(cloudio.Reader(ctx, io.NewSectionReader(f, off, int64(len(b)))), b); err != nil {
			return nil, err
		}
		return b, nil
	})
}

// PutScanBuffer uploads data, already read and hashed by the caller, without
// touching the disk again. Small scan files go this way: one read per file.
func PutScanBuffer(ctx context.Context, data []byte, sha string, p UploadPlan) error {
	return putScanParts(ctx, p, int64(len(data)), sha, func(off int64, n int) ([]byte, error) {
		return data[off : off+int64(n) : off+int64(n)], nil
	})
}

// read returns the n bytes at off, or an error if the source can no longer supply them.
func putScanParts(ctx context.Context, p UploadPlan, size int64, sha string, read func(off int64, n int) ([]byte, error)) error {
	if p.PartSize < 1 || p.PartSize > 64<<20 || size < 0 || int64(p.PartCount) != max(int64(1), (size+p.PartSize-1)/p.PartSize) {
		return errors.New("网站返回的分片大小无效")
	}
	urls := make(map[int]string, len(p.Parts))
	for _, part := range p.Parts {
		if part.N < 1 || part.N > p.PartCount || part.URL == "" || urls[part.N] != "" {
			return errors.New("网站返回了无效的分片")
		}
		urls[part.N] = part.URL
	}
	h := sha256.New()
	for i := 1; i <= p.PartCount; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		off := int64(i-1) * p.PartSize
		n := min(p.PartSize, size-off)
		var b []byte
		if n > 0 {
			var err error
			if b, err = read(off, int(n)); err != nil {
				return err
			}
		}
		h.Write(b)
		if url, ok := urls[i]; ok {
			if err := putPart(ctx, url, b); err != nil {
				return err
			}
		}
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sha) {
		return errors.New("文件在上传期间被修改，请等待下一轮同步")
	}
	return nil
}
