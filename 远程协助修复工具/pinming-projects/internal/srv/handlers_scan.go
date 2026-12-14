package srv

import (
	"compress/gzip"
	"io"
	"log"
	"net/http"
	"strings"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func wantsScan(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get(proto.FeatureHeader)), proto.FeatureScan)
}

func requireScanShare(s *Server, d *store.Device, shareID string, needUpload bool) (*store.Share, error) {
	sh, err := s.st.ShareByID(shareID)
	if err != nil {
		return nil, err
	}
	if !sh.IsScan() {
		return nil, store.ErrNotScan
	}
	if needUpload {
		if !canWrite(d, sh.ID) {
			return nil, store.ErrDenied
		}
	} else if !canRead(d, sh.ID) && !canWrite(d, sh.ID) {
		return nil, store.ErrDenied
	}
	return sh, nil
}

func (s *Server) handleScanList(w http.ResponseWriter, r *http.Request, d *store.Device) {
	q := r.URL.Query()
	sh, err := requireScanShare(s, d, q.Get("shareId"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	var ents []store.ScanEntry
	metadata := q.Get("metadata") == "1"
	switch {
	case metadata && strings.TrimSpace(q.Get("q")) == "" && q.Get("order") != "name":
		ents, err = s.st.ListScanMetadata(r.Context(), sh.ID, q.Get("path"))
	case metadata:
		ents, err = s.st.SearchScanMetadata(r.Context(), sh.ID, q.Get("path"), q.Get("q"))
	default:
		ents, err = s.st.SearchScan(sh.ID, q.Get("path"), q.Get("q"))
	}
	if err != nil {
		failErr(w, err)
		return
	}
	out := scanEntriesResponse(ents)
	if metadata {
		writeScanList(w, r, len(out), out)
		return
	}
	ok(w, out)
}

func (s *Server) handleScanSyncList(w http.ResponseWriter, r *http.Request, d *store.Device) {
	q := r.URL.Query()
	sh, err := requireScanShare(s, d, q.Get("shareId"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	if !canRead(d, sh.ID) {
		fail(w, http.StatusForbidden, "没有该共享的下载权限")
		return
	}
	ents, binding, err := s.st.ListScanSyncMetadata(r.Context(), sh.ID, q.Get("path"))
	if err != nil {
		failErr(w, err)
		return
	}
	out := scanEntriesResponse(ents)
	writeScanList(w, r, len(out), proto.ScanSyncListing{Binding: binding, Entries: out})
}

func scanEntriesResponse(ents []store.ScanEntry) []proto.ScanEntry {
	out := make([]proto.ScanEntry, 0, len(ents))
	for _, e := range ents {
		out = append(out, proto.ScanEntry{
			ID: e.ID, Name: e.Name, IsDir: e.IsDir, Size: e.Size, ModTime: e.ModTime, RelPath: e.RelPath,
			FileCount: e.FileCount,
		})
	}
	return out
}

func writeScanList(w http.ResponseWriter, r *http.Request, entryCount int, body any) {
	w.Header().Add("Vary", "Accept-Encoding")
	// The Go HTTP client advertises gzip and decompresses the response automatically.
	if entryCount >= 64 && r.Header.Get("Accept-Encoding") == "gzip" {
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		defer z.Close()
		w = scanResponseWriter{ResponseWriter: w, body: z}
	}
	ok(w, body)
}

type scanResponseWriter struct {
	http.ResponseWriter
	body io.Writer
}

func (w scanResponseWriter) Write(p []byte) (int, error) { return w.body.Write(p) }

func (s *Server) handleScanCount(w http.ResponseWriter, r *http.Request, d *store.Device) {
	q := r.URL.Query()
	sh, err := requireScanShare(s, d, q.Get("shareId"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	count, err := s.st.CountScanFolder(r.Context(), sh.ID, q.Get("path"))
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, struct {
		FileCount int `json:"fileCount"`
	}{FileCount: count})
}

func (s *Server) handleScanMkdir(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.ScanMkdirReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	sh, err := requireScanShare(s, d, req.ShareID, true)
	if err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.MkdirScan(sh.ID, req.Path, req.Name); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "scan-mkdir", Target: sh.Name + "/" + joinScanAudit(req.Path, req.Name)})
	ok(w, nil)
}

func (s *Server) handleScanRename(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.ScanRenameReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	sh, err := requireScanShare(s, d, req.ShareID, true)
	if err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.RenameScan(sh.ID, req.Path, req.OldName, req.NewName); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "scan-rename", Target: sh.Name + "/" + joinScanAudit(req.Path, req.OldName+"→"+req.NewName)})
	ok(w, nil)
}

func (s *Server) handleScanDelete(w http.ResponseWriter, r *http.Request, d *store.Device) {
	id := r.URL.Query().Get("f")
	ref, err := s.st.ResolveFile(id)
	if err != nil {
		failErr(w, err)
		return
	}
	if !ref.IsScan() {
		failErr(w, store.ErrNotScan)
		return
	}
	if !canDelete(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的删除权限")
		return
	}
	if err := s.st.RemoveScan(id); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "scan-delete", Target: refTarget(ref)})
	ok(w, nil)
}

func (s *Server) handleScanZip(w http.ResponseWriter, r *http.Request, d *store.Device) {
	q, err := requestValues(r)
	if err != nil {
		fail(w, http.StatusBadRequest, "打包参数无效")
		return
	}
	sh, err := requireScanShare(s, d, q.Get("shareId"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	if !canRead(d, sh.ID) {
		fail(w, http.StatusForbidden, "没有该共享的下载权限")
		return
	}
	rel := q.Get("path")
	name := sh.Name
	if rel != "" {
		parts := strings.Split(strings.Trim(rel, "/"), "/")
		name = parts[len(parts)-1]
	}
	var items []zipItem
	err = s.st.WalkScanScope(sh.ID, rel, q["f"], func(zipRel, full string, size int64) error {
		items = append(items, zipItem{Rel: zipRel, Full: full, Size: size})
		return nil
	})
	if err != nil {
		failErr(w, err)
		return
	}
	total, err := writeStoredZip(w, name+".zip", items)
	if err != nil {
		log.Println("扫描打包中断:", err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "scan-zip", Target: sh.Name + "/" + rel, Bytes: total})
}

func joinScanAudit(dir, name string) string {
	dir = strings.Trim(strings.ReplaceAll(dir, "\\", "/"), "/")
	if dir == "" {
		return name
	}
	return dir + "/" + name
}
