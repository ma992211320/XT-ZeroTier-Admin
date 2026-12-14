package pmcloud

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"strconv"
	"strings"
)

// MirrorPage describes one ascending range of immutable file IDs. The first page fixes UpperID.
type MirrorPage struct {
	Files   []MirrorFile
	NextID  int64
	UpperID int64
	HasMore bool
}

// Pointer fields distinguish a valid empty directory or zero-byte file from missing protocol data.
type mirrorRecord struct {
	FileID   int64   `json:"file_id"`
	Category *string `json:"category"`
	RelDir   *string `json:"rel_dir"`
	Name     string  `json:"name"`
	Size     *int64  `json:"size"`
	SHA256   string  `json:"sha256"`
}

func mirrorPartValid(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

func (r mirrorRecord) file() (MirrorFile, error) {
	raw, err := hex.DecodeString(r.SHA256)
	if r.FileID <= 0 || (r.Category == nil || *r.Category != "" && !mirrorPartValid(*r.Category)) || !mirrorPartValid(r.Name) || r.RelDir == nil || r.Size == nil || *r.Size < 0 || err != nil || len(raw) != sha256.Size {
		return MirrorFile{}, fmt.Errorf("网站返回的项目镜像文件记录不完整")
	}
	if *r.RelDir != "" {
		for _, seg := range strings.Split(*r.RelDir, "/") {
			if !mirrorPartValid(seg) {
				return MirrorFile{}, fmt.Errorf("网站返回的项目镜像目录无效")
			}
		}
	}
	return MirrorFile{FileID: r.FileID, Category: *r.Category, RelDir: *r.RelDir, Name: r.Name, Size: *r.Size, SHA256: r.SHA256}, nil
}

const mirrorLimit = 500

func (s *Storage) MirrorListPage(ctx context.Context, projectID string, afterID, upperID int64) (MirrorPage, error) {
	var msg struct {
		RootFiles bool           `json:"project_root_files"`
		Protocol  int            `json:"protocol"`
		ProjectID string         `json:"project_id"`
		AfterID   *int64         `json:"after_id"`
		UpperID   *int64         `json:"upper_id"`
		NextID    *int64         `json:"next_id"`
		HasMore   *bool          `json:"has_more"`
		Files     []mirrorRecord `json:"files"`
	}
	if projectID == "" || afterID < 0 || upperID < afterID || (afterID == 0) != (upperID == 0) {
		return MirrorPage{}, fmt.Errorf("项目镜像清单游标无效")
	}
	err := s.Call(ctx, "/api/desktop/software/pmcloud/mirror/page", s.with(map[string]any{
		"project_root_files": true, "project_id": projectID, "after_id": afterID, "upper_id": upperID,
	}), &msg)
	if err != nil {
		return MirrorPage{}, err
	}
	if !msg.RootFiles || msg.Protocol != 1 || msg.ProjectID != projectID || msg.AfterID == nil || *msg.AfterID != afterID || msg.UpperID == nil || *msg.UpperID < afterID || upperID > 0 && *msg.UpperID != upperID || msg.NextID == nil || msg.HasMore == nil || msg.Files == nil || len(msg.Files) > mirrorLimit {
		return MirrorPage{}, fmt.Errorf("网站返回的项目镜像分页信息无效")
	}
	last := afterID
	files := make([]MirrorFile, len(msg.Files))
	for i, r := range msg.Files {
		f, err := r.file()
		if err != nil {
			return MirrorPage{}, err
		}
		if f.FileID <= last || f.FileID > *msg.UpperID {
			return MirrorPage{}, fmt.Errorf("项目镜像编号超出分页范围")
		}
		files[i] = f
		last = f.FileID
	}
	if *msg.NextID != last || !*msg.HasMore && last != *msg.UpperID || *msg.HasMore && (len(msg.Files) != mirrorLimit || last >= *msg.UpperID) {
		return MirrorPage{}, fmt.Errorf("项目镜像分页未完整返回")
	}
	return MirrorPage{files, last, *msg.UpperID, *msg.HasMore}, nil
}

func (s *Storage) MirrorHead(ctx context.Context, projectID string) (string, error) {
	var msg struct {
		RootFiles bool   `json:"project_root_files"`
		ProjectID string `json:"project_id"`
		Protocol  int    `json:"protocol"`
		Head      string `json:"head"`
	}
	err := s.Call(ctx, "/api/desktop/software/pmcloud/mirror/head", s.with(map[string]any{"project_root_files": true, "project_id": projectID}), &msg)
	if err != nil {
		return "", err
	}
	h, err := hex.DecodeString(msg.Head)
	if !msg.RootFiles || msg.Protocol != 1 || msg.ProjectID != projectID || err != nil || len(h) != 32 {
		return "", fmt.Errorf("网站返回的项目镜像摘要无效")
	}
	return msg.Head, nil
}

func (s *Storage) MirrorDropPage(ctx context.Context, projectID string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	if projectID == "" || len(ids) > mirrorLimit {
		return fmt.Errorf("项目镜像清理批次无效")
	}
	for _, id := range ids {
		if id <= 0 {
			return fmt.Errorf("项目镜像文件 ID 无效")
		}
	}
	var msg struct {
		RootFiles bool   `json:"project_root_files"`
		Protocol  int    `json:"protocol"`
		ProjectID string `json:"project_id"`
		Accepted  *int   `json:"accepted"`
	}
	err := s.Call(ctx, "/api/desktop/software/pmcloud/mirror/drop-page", s.with(map[string]any{"project_root_files": true, "project_id": projectID, "file_ids": ids}), &msg)
	if err != nil {
		return err
	}
	if !msg.RootFiles || msg.Protocol != 1 || msg.ProjectID != projectID || msg.Accepted == nil || *msg.Accepted != len(ids) {
		return fmt.Errorf("网站未确认本批项目镜像清理")
	}
	return nil
}

func MirrorManifestDigest(projectID string) hash.Hash {
	h := sha256.New()
	io.WriteString(h, "pm-mirror-v1\n"+projectID+"\n")
	return h
}

func AppendMirrorID(h hash.Hash, id int64) {
	var buf [21]byte
	digits := strconv.AppendInt(buf[:0], id, 10)
	h.Write(append(digits, '\n'))
}

func (s *Storage) MirrorMove(ctx context.Context, projectID string, old MirrorFile, dst Target) (MirrorFile, error) {
	var msg struct {
		RootFiles bool         `json:"project_root_files"`
		Protocol  int          `json:"protocol"`
		ProjectID string       `json:"project_id"`
		SourceID  int64        `json:"source_id"`
		File      mirrorRecord `json:"file"`
	}
	if projectID == "" || dst.ProjectID != projectID || dst.ShareID == "" || old.FileID <= 0 {
		return MirrorFile{}, fmt.Errorf("项目镜像移动范围无效")
	}
	err := s.Call(ctx, "/api/desktop/software/pmcloud/mirror/move", s.with(map[string]any{
		"project_root_files": true, "project_id": projectID, "share_id": dst.ShareID, "source": old, "category": dst.Category, "rel_dir": dst.RelDir, "name": dst.Name,
	}), &msg)
	if err != nil {
		return MirrorFile{}, err
	}
	f, err := msg.File.file()
	if err != nil {
		return MirrorFile{}, err
	}
	if !msg.RootFiles || msg.Protocol != 1 || msg.ProjectID != projectID || msg.SourceID != old.FileID || f.FileID <= old.FileID ||
		f.Category != dst.Category || f.RelDir != dst.RelDir || f.Name != dst.Name || f.Size != old.Size || f.SHA256 != old.SHA256 {
		return MirrorFile{}, fmt.Errorf("网站未确认镜像移动结果")
	}
	return f, nil
}
