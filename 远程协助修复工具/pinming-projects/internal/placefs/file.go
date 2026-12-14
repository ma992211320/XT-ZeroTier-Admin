package placefs

import (
	"context"
	"io"
	"mime"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/net/webdav"
)

type fileInfo struct {
	name    string
	size    int64
	mode    os.FileMode
	modTime time.Time
}

func (fi fileInfo) Name() string       { return fi.name }
func (fi fileInfo) Size() int64        { return fi.size }
func (fi fileInfo) Mode() os.FileMode  { return fi.mode }
func (fi fileInfo) ModTime() time.Time { return fi.modTime }
func (fi fileInfo) IsDir() bool        { return fi.mode.IsDir() }
func (fi fileInfo) Sys() any           { return nil }

// ContentType lets WebDAV answer metadata requests without reading remote files.
func (fi fileInfo) ContentType(context.Context) (string, error) {
	return fileContentType(fi.name), nil
}

func fileContentType(name string) string {
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	return "application/octet-stream"
}

type dirFile struct {
	info fileInfo
	load func() ([]os.FileInfo, error)
	kids []os.FileInfo
	off  int
}

func newDir(name string, load func() ([]os.FileInfo, error)) *dirFile {
	return &dirFile{
		info: fileInfo{name: path.Base(name), mode: os.ModeDir | 0755, modTime: time.Now()},
		load: load,
	}
}

func (d *dirFile) Close() error                   { return nil }
func (d *dirFile) Read([]byte) (int, error)       { return 0, os.ErrInvalid }
func (d *dirFile) Write([]byte) (int, error)      { return 0, os.ErrPermission }
func (d *dirFile) Seek(int64, int) (int64, error) { return 0, os.ErrInvalid }
func (d *dirFile) Stat() (os.FileInfo, error)     { return d.info, nil }

func (d *dirFile) Readdir(n int) ([]os.FileInfo, error) {
	if d.load != nil {
		kids, err := d.load()
		if err != nil {
			return nil, err
		}
		d.kids = kids
		d.load = nil
	}
	if d.off >= len(d.kids) {
		if n <= 0 {
			return nil, nil
		}
		return nil, io.EOF
	}
	if n <= 0 {
		out := d.kids[d.off:]
		d.off = len(d.kids)
		return out, nil
	}
	end := d.off + n
	if end > len(d.kids) {
		end = len(d.kids)
	}
	out := d.kids[d.off:end]
	d.off = end
	if d.off >= len(d.kids) {
		return out, io.EOF
	}
	return out, nil
}

// readFile 按需分段读：Seek 只改偏移，Read 才向储存端要 Range。
// 预览/双击大文件时不再先整份落到临时文件，避免资源管理器未响应。
type readFile struct {
	mu     sync.Mutex
	ctx    context.Context
	opener func(ctx context.Context, offset int64) (io.ReadCloser, int64, error)
	info   os.FileInfo
	size   int64
	off    int64
	rc     io.ReadCloser
	rcPos  int64
}

func (fs *FS) openRead(ctx context.Context, n node) (webdav.File, error) {
	id := n.file.ID
	return &readFile{
		ctx:  ctx,
		info: fileMeta(n.file, n.share.CanUpload),
		size: n.file.Size,
		opener: func(ctx context.Context, offset int64) (io.ReadCloser, int64, error) {
			return fs.Backend.OpenDownloadAt(ctx, id, offset)
		},
	}, nil
}

func (r *readFile) closeStream() {
	if r.rc != nil {
		_ = r.rc.Close()
		r.rc = nil
	}
}

func (r *readFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closeStream()
	return nil
}

func (r *readFile) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.off >= r.size {
		return 0, io.EOF
	}
	if r.rc == nil {
		rc, _, err := r.opener(r.ctx, r.off)
		if err != nil {
			return 0, err
		}
		r.rc = rc
		r.rcPos = r.off
	}
	n, err := r.rc.Read(p)
	r.off += int64(n)
	r.rcPos += int64(n)
	if err == io.EOF {
		r.closeStream()
		if r.off < r.size {
			return n, io.ErrUnexpectedEOF
		}
	}
	return n, err
}

func (r *readFile) Write([]byte) (int, error) { return 0, os.ErrPermission }

func (r *readFile) Seek(off int64, whence int) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	switch whence {
	case io.SeekStart:
		n = off
	case io.SeekCurrent:
		n = r.off + off
	case io.SeekEnd:
		n = r.size + off
	default:
		return 0, os.ErrInvalid
	}
	if n < 0 {
		return 0, os.ErrInvalid
	}
	if r.rc != nil && n != r.rcPos {
		r.closeStream()
	}
	r.off = n
	return n, nil
}

func (r *readFile) Stat() (os.FileInfo, error) { return r.info, nil }
func (r *readFile) Readdir(int) ([]os.FileInfo, error) {
	return nil, os.ErrInvalid
}

type writeFile struct {
	ctx  context.Context
	fs   *FS
	dest UploadDest
	name string
	dir  string
	f    *os.File
}

func (fs *FS) openWrite(ctx context.Context, n node) (webdav.File, error) {
	dir, err := os.MkdirTemp("", "xt-place-w-*")
	if err != nil {
		return nil, err
	}
	f, err := os.Create(filepath.Join(dir, n.name))
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	dest := UploadDest{ShareID: n.share.ID}
	if n.share.Kind == "scan" {
		dest.ScanPath = n.scanRel
	} else {
		dest.ProjectID = n.project.ID
		dest.Category = n.category
		dest.RelDir = n.relDir
	}
	return &writeFile{
		ctx:  ctx,
		fs:   fs,
		dest: dest,
		name: n.name,
		dir:  dir,
		f:    f,
	}, nil
}

func (w *writeFile) Close() error {
	path := w.f.Name()
	err := w.f.Close()
	if err != nil {
		os.RemoveAll(w.dir)
		return err
	}
	upErr := w.fs.Backend.UploadPath(w.ctx, path, w.dest)
	os.RemoveAll(w.dir)
	if upErr != nil {
		return upErr
	}
	if w.dest.ProjectID == "" {
		w.fs.invalidateScan(w.dest.ShareID, w.dest.ScanPath)
	} else {
		w.fs.invalidateFiles(w.dest.ProjectID, w.dest.Category)
	}
	return nil
}
func (w *writeFile) Read(p []byte) (int, error)  { return w.f.Read(p) }
func (w *writeFile) Write(p []byte) (int, error) { return w.f.Write(p) }
func (w *writeFile) Seek(off int64, whence int) (int64, error) {
	return w.f.Seek(off, whence)
}
func (w *writeFile) Stat() (os.FileInfo, error) {
	fi, err := w.f.Stat()
	if err != nil {
		return nil, err
	}
	return fileInfo{name: w.name, size: fi.Size(), mode: 0644, modTime: fi.ModTime()}, nil
}
func (w *writeFile) Readdir(int) ([]os.FileInfo, error) { return nil, os.ErrInvalid }

type discardFile struct {
	info fileInfo
}

func newDiscard(name string) *discardFile {
	return &discardFile{info: fileInfo{name: name, mode: 0644, modTime: time.Now()}}
}

func (d *discardFile) Close() error                       { return nil }
func (d *discardFile) Read([]byte) (int, error)           { return 0, io.EOF }
func (d *discardFile) Write(p []byte) (int, error)        { return len(p), nil }
func (d *discardFile) Seek(int64, int) (int64, error)     { return 0, nil }
func (d *discardFile) Stat() (os.FileInfo, error)         { return d.info, nil }
func (d *discardFile) Readdir(int) ([]os.FileInfo, error) { return nil, os.ErrInvalid }
