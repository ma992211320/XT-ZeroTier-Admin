package srv

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"pinming-projects/internal/store"
)

// CloudImport 一个从云端拉回来的离线上传，Path 是已下载并核对过 SHA-256 的本地临时文件。
type CloudImport struct {
	OpID       string
	ShareID    string
	ProjectID  string
	Category   string
	RelDir     string
	Name       string
	Size       int64
	SHA256     string
	Path       string
	By         string // 上传人
	DeviceID   string // 上传人那台用户端在本储存端的设备 ID
	UploadedAt string // 传到云端的时间（网站给的，如 2026-10-30 16:20:05）
	Online     bool   // 传的时候储存端在线（用户在云端页主动上传，计流量）
}

// cloudVia 操作记录里说明这个文件怎么来的：谁、几点传到云端、当时储存端在不在线。
func cloudVia(in CloudImport) string {
	when := strings.TrimSpace(in.UploadedAt)
	if len(when) >= 16 {
		when = when[5:16] // 月-日 时:分
	}
	how := "储存端离线时"
	if in.Online {
		how = "储存端在线时"
	}
	if when == "" {
		return how + "传到云端"
	}
	return when + " " + how + "传到云端"
}

// ErrCloudReject 再试也不会成功（项目没了、名字不合法、准入不过），调用方应向网站回执拒收。
type ErrCloudReject struct{ Reason string }

func (e *ErrCloudReject) Error() string { return e.Reason }

// ImportCloudFile 把离线上传落进项目，流程与用户端直传一致：名字检查 → 建会话 → 写块 →
// 合并 → 准入检查 → 落盘。同名一律另存为「名字 (2).ext」，不覆盖本地文件。
// 同一个 OpID 重试会接着上次的会话；落点已有同内容的文件时直接算成功。
func (s *Server) ImportCloudFile(in CloudImport) (finalName string, err error) {
	if v := s.ins.InspectName(in.Name); !v.OK {
		return "", &ErrCloudReject{Reason: v.Reason}
	}
	sessDev := "cloud-" + in.OpID
	id, chunks, received, skipped, err := s.st.InitUploadAtSum(sessDev, in.ShareID, in.ProjectID, in.Category, in.RelDir, in.Name, in.Size, in.SHA256)
	if err != nil {
		return "", classifyCloudErr(err)
	}
	if skipped {
		return in.Name, nil
	}
	f, err := os.Open(in.Path)
	if err != nil {
		return "", err
	}
	have := map[int]bool{}
	for _, i := range received {
		have[i] = true
	}
	for i := 0; i < chunks; i++ {
		if have[i] {
			continue
		}
		off := int64(i) * store.ChunkSize
		n := int64(store.ChunkSize)
		if off+n > in.Size {
			n = in.Size - off
		}
		if n < 0 {
			n = 0
		}
		if err := s.st.WriteChunk(id, i, io.NewSectionReader(f, off, n)); err != nil {
			f.Close()
			return "", err
		}
	}
	f.Close()

	assembled, ref, err := s.st.AssembleUpload(id)
	if err != nil {
		return "", classifyCloudErr(err)
	}
	who := cloudWho(in)
	verdict := s.ins.InspectFile(assembled, ref.Name)
	if !verdict.OK {
		_ = s.st.RejectUpload(id, verdict.Reason)
		s.st.Audit(store.AuditEntry{Device: in.DeviceID, Who: who.Label(), Action: "upload-blocked",
			Target: refTarget(ref), Result: cloudVia(in) + "，取回时被拦：" + verdict.Reason})
		return "", &ErrCloudReject{Reason: verdict.Reason}
	}
	name, _, err := s.st.CommitUpload(id, ref.Share.KeepVer, false)
	if err != nil {
		return "", classifyCloudErr(err)
	}
	via := cloudVia(in)
	result := via + "，储存端已取回"
	if name != in.Name {
		result += "（同名已另存为 " + name + "）"
	}
	s.st.Audit(store.AuditEntry{Device: in.DeviceID, Who: who.Label(), Action: "cloud-land",
		Target: refTarget(ref), Bytes: in.Size, Result: result})
	action := "经云端上传（" + via + "，储存端取回）"
	if name != in.Name {
		action = "经云端上传（" + via + "，储存端取回，同名已另存为 " + name + "）"
	}
	s.noteFileActivity(ref, who, name, action)
	return name, nil
}

func cloudWho(in CloudImport) *store.Device {
	by := strings.TrimSpace(in.By)
	if by == "" {
		by = "离线用户"
	}
	return &store.Device{ID: in.DeviceID, AccountName: by, Machine: "云端"}
}

// classifyCloudErr 只把确定无法补救的错误当拒收；磁盘满、读写失败这类下轮再试，云端文件留着。
func classifyCloudErr(err error) error {
	for _, e := range []error{store.ErrNotFound, store.ErrScanShare, store.ErrEmptyName, store.ErrNameTooLong, store.ErrBadName, store.ErrReservedName} {
		if errors.Is(err, e) {
			return &ErrCloudReject{Reason: err.Error()}
		}
	}
	msg := err.Error()
	for _, k := range []string{"没有「", "已有同名文件夹", "文件过大", "请覆盖原文件"} {
		if strings.Contains(msg, k) {
			return &ErrCloudReject{Reason: msg}
		}
	}
	var sp *store.SpaceError
	if errors.As(err, &sp) {
		return fmt.Errorf("储存端空间不足，等腾出空间后自动重试：%w", err)
	}
	return err
}
