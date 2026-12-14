package pmcloud

import (
	"context"
	"errors"
	"io"
	"os"

	"pinming-projects/internal/cloudio"
)

// Use one bounded multipart buffer and an already-open handle. The existing
// multipart verifier hashes the same bytes sent to COS before finalization.
func PutMirrorParts(ctx context.Context, f *os.File, size int64, sha string, p UploadPlan) error {
	if size < 0 || p.PartSize < 1 || p.PartSize > 64<<20 {
		return errors.New("无效的项目云端分片大小")
	}
	buf := make([]byte, min(size, p.PartSize))
	return putScanParts(ctx, p, size, sha, func(off int64, n int) ([]byte, error) {
		dst := buf[:n]
		for pos := 0; pos < n; {
			count := min(256<<10, n-pos)
			if err := cloudio.Wait(ctx, count); err != nil {
				return nil, err
			}
			read, err := f.ReadAt(dst[pos:pos+count], off+int64(pos))
			if err != nil {
				return nil, err
			}
			if read != count {
				return nil, io.ErrUnexpectedEOF
			}
			pos += read
		}
		return dst, nil
	})
}
