package store

import (
	"os"
	"strings"
	"time"
)

const activityStamp = "2006年1月2日15点04分"

var activityBOM = []byte{0xEF, 0xBB, 0xBF}

// ActivityCat 操作记录里的分类栏；项目根散文件写「项目根」。
func ActivityCat(category string) string {
	if strings.TrimSpace(category) == "" {
		return "项目根"
	}
	return category
}

// FormatActivity 拼一行给人看的操作说明。
func FormatActivity(category, filename, who, action string) string {
	if who == "" {
		who = "未知"
	}
	return ActivityCat(category) + "-" + filename + "-在" + time.Now().Format(activityStamp) + "被" + who + action
}

func (s *Store) activityPath(sh *Share, p *Project) string {
	return s.projectAbs(sh, p, ActivityLogName)
}

func (s *Store) initActivityLogLocked(sh *Share, p *Project) {
	path := s.activityPath(sh, p)
	if fileExists(path) {
		return
	}
	body := append(append([]byte{}, activityBOM...), []byte(p.Name+"\n")...)
	_ = os.WriteFile(path, body, 0o644)
}

// AppendProjectActivity 往项目根操作记录.txt 追加一行。失败不影响业务。
func (s *Store) AppendProjectActivity(projectID, line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	s.mu.RLock()
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		s.mu.RUnlock()
		return
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	if err != nil || sh.IsScan() {
		s.mu.RUnlock()
		return
	}
	path := s.activityPath(sh, p)
	name := p.Name
	s.mu.RUnlock()

	s.activityMu.Lock()
	defer s.activityMu.Unlock()
	if !fileExists(path) {
		body := append(append([]byte{}, activityBOM...), []byte(name+"\n")...)
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line + "\n")
	_ = f.Close()
}
