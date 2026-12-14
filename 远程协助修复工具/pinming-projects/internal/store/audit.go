package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 审计日志：按月一个文件，一行一条 JSON。工程资料迟早要对账，
// 上线第一天就得有，且必须是追加写、不可回改。

// AuditEntry 一条审计记录。
type AuditEntry struct {
	Time   string `json:"time"`
	Device string `json:"device"` // 设备 ID
	Who    string `json:"who"`    // 人名或机器名
	IP     string `json:"ip"`
	Action string `json:"action"` // upload/download/delete/restore/create/...
	Target string `json:"target"` // 共享/项目/分类/文件
	Bytes  int64  `json:"bytes,omitempty"`
	Result string `json:"result"` // ok / 失败原因
}

// 审计文件相对服务进程的可读状态。写入失败不能再一律报「本月没有记录」。
const (
	AuditStateOK      = "ok"
	AuditStateEmpty   = "empty"
	AuditStateMissing = "missing"
	AuditStateDenied  = "denied"
)

var (
	auditMu sync.Mutex
	// RepairAuditDir 写失败时尝试修审计目录 ACL。由服务注入，测试可替换。
	// 本包不依赖 Windows API。
	RepairAuditDir func(dir string) error
)

// Audit 追加一条审计记录。写失败只影响审计本身，不阻断业务。
func (s *Store) Audit(e AuditEntry) {
	if e.Time == "" {
		e.Time = now()
	}
	if e.Result == "" {
		e.Result = "ok"
	}
	b, err := json.Marshal(e)
	if err != nil {
		s.setLastAuditError("审计序列化失败: " + err.Error())
		log.Printf("审计序列化失败: %v", err)
		return
	}
	auditMu.Lock()
	defer auditMu.Unlock()
	dir := s.SysPath(AuditDir)
	path := filepath.Join(dir, "audit-"+time.Now().Format("2006-01")+".log")
	if err := s.appendAuditLocked(dir, path, b); err != nil {
		if RepairAuditDir != nil {
			if rerr := RepairAuditDir(dir); rerr != nil {
				log.Printf("审计修权限失败 %s: %v", dir, rerr)
			} else if err2 := s.appendAuditLocked(dir, path, b); err2 == nil {
				s.setLastAuditError("")
				return
			} else {
				err = err2
			}
		}
		s.setLastAuditError(path + ": " + err.Error())
		log.Printf("审计写入失败 %s: %v", path, err)
		return
	}
	s.setLastAuditError("")
}

func (s *Store) appendAuditLocked(dir, path string, b []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("建目录失败: %w", err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("打开失败: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("写入失败: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("落盘失败: %w", err)
	}
	return nil
}

// ProbeAudit 检查审计目录能否追加打开。失败记下 LastAuditError。
func (s *Store) ProbeAudit() error {
	dir := s.SysPath(AuditDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		if RepairAuditDir != nil {
			_ = RepairAuditDir(dir)
			err = os.MkdirAll(dir, 0o755)
		}
		if err != nil {
			s.setLastAuditError(dir + ": " + err.Error())
			return err
		}
	}
	path := filepath.Join(dir, "audit-"+time.Now().Format("2006-01")+".log")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		if RepairAuditDir != nil {
			_ = RepairAuditDir(dir)
			f, err = os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		}
		if err != nil {
			s.setLastAuditError(path + ": " + err.Error())
			return err
		}
	}
	_ = f.Close()
	s.setLastAuditError("")
	return nil
}

// LastAuditError 最近一次审计写入或探活失败的说明。成功后为空。
func (s *Store) LastAuditError() string {
	s.auditErrMu.Lock()
	defer s.auditErrMu.Unlock()
	return s.lastAuditErr
}

func (s *Store) setLastAuditError(msg string) {
	s.auditErrMu.Lock()
	s.lastAuditErr = msg
	s.auditErrMu.Unlock()
}

// AuditFileState 看指定月份审计文件能不能读。month 空则当月。
func (s *Store) AuditFileState(month string) string {
	month, err := normalizeAuditMonth(month)
	if err != nil {
		return AuditStateMissing
	}
	path := s.SysPath(AuditDir, "audit-"+month+".log")
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return AuditStateMissing
		}
		if isAuditDenied(err) {
			return AuditStateDenied
		}
		return AuditStateDenied
	}
	if fi.IsDir() {
		return AuditStateDenied
	}
	if fi.Size() == 0 {
		return AuditStateEmpty
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return AuditStateMissing
		}
		return AuditStateDenied
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return AuditStateEmpty
	}
	return AuditStateOK
}

func isAuditDenied(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	var pe *os.PathError
	if errors.As(err, &pe) && pe != nil && errors.Is(pe.Err, os.ErrPermission) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "access is denied") ||
		strings.Contains(err.Error(), "拒绝访问") ||
		strings.Contains(s, "permission denied")
}

// NormalizeAuditMonth 把月份规范成 YYYY-MM。空则当月。
func NormalizeAuditMonth(month string) (string, error) {
	return normalizeAuditMonth(month)
}

// normalizeAuditMonth 把月份规范成 YYYY-MM。空则当月。
func normalizeAuditMonth(month string) (string, error) {
	if month == "" {
		month = time.Now().Format("2006-01")
	}
	if _, err := SanitizeName(month); err != nil {
		return "", err
	}
	if len(month) != 7 || month[4] != '-' {
		return "", fmt.Errorf("月份格式应为 YYYY-MM")
	}
	for i := 0; i < 7; i++ {
		if i == 4 {
			continue
		}
		if month[i] < '0' || month[i] > '9' {
			return "", fmt.Errorf("月份格式应为 YYYY-MM")
		}
	}
	return month, nil
}

// ReadAudit 读最近 limit 条审计记录（按时间倒序）。
// month 形如 "2026-08"，空则读当月。
func (s *Store) ReadAudit(month string, limit int) []AuditEntry {
	month, err := normalizeAuditMonth(month)
	if err != nil {
		return nil
	}
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	f, err := os.Open(s.SysPath(AuditDir, "audit-"+month+".log"))
	if err != nil {
		return nil
	}
	defer f.Close()

	// 条目不大，整月读进来再取尾部，比反向扫描简单可靠
	var all []AuditEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var e AuditEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			all = append(all, e)
		}
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	// 倒序：最近的在最前
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all
}

// AuditMonths 列出有日志的月份，最近在前。
func (s *Store) AuditMonths() []string {
	entries, err := os.ReadDir(s.SysPath(AuditDir))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if filepath.Ext(n) != ".log" || len(n) != len("audit-2006-01.log") {
			continue
		}
		out = append(out, n[len("audit-"):len("audit-")+7])
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

// ReadAuditFile 读指定月份的原始审计文件（UTF-8 文本）。
// month 空则当月。返回规范化后的月份，便于界面命名导出文件。
func (s *Store) ReadAuditFile(month string) (string, []byte, error) {
	month, err := normalizeAuditMonth(month)
	if err != nil {
		return "", nil, err
	}
	path := s.SysPath(AuditDir, "audit-"+month+".log")
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil, fmt.Errorf("该月还没有审计文件")
		}
		return "", nil, err
	}
	return month, b, nil
}

// CountAuditLines 统计指定月份审计文件的非空行数。文件不存在则 0。
func (s *Store) CountAuditLines(month string) int {
	_, raw, err := s.ReadAuditFile(month)
	if err != nil {
		return 0
	}
	n := 0
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) > 0 {
			n++
		}
	}
	return n
}
