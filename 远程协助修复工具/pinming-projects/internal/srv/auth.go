package srv

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

// adminDevice 管理员令牌对应的虚拟设备。储存端界面用它调所有接口，
// 不必在设备表里放一条假记录。
var adminDevice = &store.Device{
	ID: "__admin__", Machine: "储存端本机", User: "管理员",
	Status: "approved", Admin: true, Perms: map[string]store.Perm{},
}

// bearer 取出 Authorization: Bearer <token>。
func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// auth 普通接口的鉴权：设备令牌或管理员令牌均可。
func (s *Server) auth(next func(http.ResponseWriter, *http.Request, *store.Device)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := bearer(r)
		if tok == "" {
			fail(w, http.StatusUnauthorized, "缺少令牌，请重新连接储存端")
			return
		}
		if s.isAdminToken(tok) {
			defer s.foreground(r)()
			next(w, r, adminDevice)
			return
		}
		d, err := s.st.AuthByToken(tok)
		if err != nil {
			// 待批准/已吊销/已冻结都用 403，客户端据消息文案提示用户
			fail(w, http.StatusForbidden, err.Error())
			return
		}
		defer s.foreground(r)()
		s.st.TouchDevice(d.ID, clientIP(r))
		if v := r.Header.Get(proto.ClientVersionHeader); v != "" && v != d.ClientVersion {
			s.st.NoteClientVersion(d.ID, v)
		}
		next(w, r, s.effectiveDevice(d))
	}
}

// admin 管理接口的鉴权：只认管理员令牌。
func (s *Server) admin(next func(http.ResponseWriter, *http.Request, *store.Device)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAdminToken(bearer(r)) {
			fail(w, http.StatusForbidden, "需要管理员权限")
			return
		}
		next(w, r, adminDevice)
	}
}

func (s *Server) isAdminToken(tok string) bool {
	s.mu.RLock()
	admin := s.adminToken
	s.mu.RUnlock()
	if admin == "" || tok == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(admin), []byte(tok)) == 1
}

// ---------------------------------------------------------------------------
// 权限判定
// ---------------------------------------------------------------------------

// canRead 设备对某共享是否可下载。
func canRead(d *store.Device, shareID string) bool { return d.Can(shareID).Download }

// canWrite 设备对某共享是否可上传（含建项目，还受共享 NoCreate 约束）。
func canWrite(d *store.Device, shareID string) bool { return d.Can(shareID).Upload }

// canDelete 设备对某共享是否可删文件或项目。
func canDelete(d *store.Device, shareID string) bool { return d.Can(shareID).Delete }

// canRenameProject 建该项目的人或该共享有删除权限的人可以改名。
func canRenameProject(d *store.Device, p *store.Project) bool {
	if d == nil || p == nil {
		return false
	}
	if canDelete(d, p.ShareID) {
		return true
	}
	if id := strings.TrimSpace(p.CreatedByID); id != "" {
		return id == d.ID
	}
	return p.CreatedBy != "" && p.CreatedBy == d.Label()
}

// requireProject 定位项目并校验权限，一步到位。
// needUpload 为真时要求上传权限，否则只要求下载权限。
func (s *Server) requireProject(d *store.Device, projectID string, needUpload bool) (*store.Project, *store.Share, error) {
	p, err := s.st.ProjectByID(projectID)
	if err != nil {
		return nil, nil, err
	}
	sh, err := s.st.ShareByID(p.ShareID)
	if err != nil {
		return nil, nil, err
	}
	if needUpload {
		if !canWrite(d, sh.ID) {
			return nil, nil, store.ErrDenied
		}
	} else if !canRead(d, sh.ID) && !canWrite(d, sh.ID) {
		return nil, nil, store.ErrDenied
	}
	return p, sh, nil
}

func (s *Server) foreground(r *http.Request) func() {
	if s.onTransfer != nil && (strings.HasPrefix(r.URL.Path, "/api/download") || strings.HasPrefix(r.URL.Path, "/api/upload/") || strings.HasSuffix(r.URL.Path, "/download") || strings.HasSuffix(r.URL.Path, "/zip")) {
		return s.onTransfer()
	}
	if s.onForeground != nil {
		switch strings.SplitN(strings.TrimPrefix(r.URL.Path, "/api/"), "/", 2)[0] {
		case "shares", "projects", "files", "search", "download", "upload", "versions", "scan", "drive":
			return s.onForeground()
		}
	}
	return func() {}
}
