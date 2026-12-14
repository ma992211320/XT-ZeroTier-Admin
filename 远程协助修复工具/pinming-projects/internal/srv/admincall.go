package srv

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"

	"pinming-projects/internal/proto"
)

// AdminCall 以储存端管理员身份在进程内调一个接口。网站下发的共享、项目指令走这里，
// 校验和副作用跟在储存端界面上点一样。out 为 nil 时不解析返回数据。
func (s *Server) AdminCall(method, path string, body, out any) error {
	s.adminMuxOnce.Do(func() { s.adminMux = s.mux() })
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("Content-Type", "application/json")
	s.mu.RLock()
	tok := s.adminToken
	s.mu.RUnlock()
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	s.adminMux.ServeHTTP(rec, req)

	var resp struct {
		Success bool            `json:"success"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		return fmt.Errorf("储存端返回 HTTP %d", rec.Code)
	}
	if !resp.Success {
		if resp.Message == "" {
			resp.Message = fmt.Sprintf("储存端返回 HTTP %d", rec.Code)
		}
		return fmt.Errorf("%s", resp.Message)
	}
	if out != nil && len(resp.Data) > 0 {
		return json.Unmarshal(resp.Data, out)
	}
	return nil
}

// AdminProjects 全部项目（管理员视角，带任务进度），报给网站显示。
func (s *Server) AdminProjects() []proto.Project {
	out := []proto.Project{}
	for _, sh := range s.st.ListShares() {
		for _, p := range s.st.ListProjects(sh.ID) {
			out = append(out, s.toProtoProject(p, adminDevice))
		}
	}
	return out
}
