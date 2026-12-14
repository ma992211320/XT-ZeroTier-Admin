package rprint

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// PrinterInfo 一台本机打印机。
type PrinterInfo struct {
	Paid    *PaidPrinter `json:"paid,omitempty"`
	Name    string       `json:"name"`
	Driver  string       `json:"driver"`
	Port    string       `json:"port"`
	Status  string       `json:"status"` // 中文状态：就绪、脱机、缺纸……
	Online  bool         `json:"online"`
	Jobs    int          `json:"jobs"`
	Default bool         `json:"default"`
}

// DriverPkg 驱动包位置。Inbox 表示系统自带（Windows 里本来就有），使用端按名字直接装。
type DriverPkg struct {
	Name  string
	Dir   string // 驱动包目录（DriverStore 里那一份）
	Inf   string // INF 文件名（相对 Dir）
	Inbox bool
	Env   string // 驱动架构：Windows x64 / Windows NT x86
}

// Spooler 本机后台打印。Windows 上是 winspool，测试里换成假的。
type Spooler interface {
	Printers() ([]PrinterInfo, error)
	// PrintRaw 把整份打印数据交给打印机，返回作业号。
	PrintRaw(printer, doc string, data io.Reader) (int, error)
	DriverPackage(driver string) (*DriverPkg, error)
	// CurrentDoc 本机打印机正在送出的作业名和提交人，取不到返回空串。
	CurrentDoc(printer string) (doc, user string)
}

// JobRecord 一条打印记录，两端都记，设置界面显示最近的。
type JobRecord struct {
	BillingID string `json:"billingId,omitempty"`
	Pages     int    `json:"pages,omitempty"`
	Amount    string `json:"amount,omitempty"`
	Time      string `json:"time"`
	Dir       string `json:"dir"` // in：别人打到本机；out：本机打到别人
	Printer   string `json:"printer"`
	Doc       string `json:"doc"`
	Peer      string `json:"peer"` // 对方电脑/地址
	Bytes     int64  `json:"bytes"`
	Wire      int64  `json:"wire"` // 压缩后实际传输的字节
	Millis    int64  `json:"ms"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
}

// JobLog 追加式打印记录，超过上限时只保留最近的。
type JobLog struct {
	mu   sync.Mutex
	path string
	max  int
}

// NewJobLog path 为空时不落盘。
func NewJobLog(path string) *JobLog { return &JobLog{path: path, max: 300} }

// JobLogPath 默认记录文件。
func JobLogPath() string { return filepath.Join(DataDir(), "jobs.log") }

// Add 记一条。
func (l *JobLog) Add(r JobRecord) {
	if l == nil || l.path == "" {
		return
	}
	if r.Time == "" {
		r.Time = time.Now().Format("2006-01-02 15:04:05")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	recs := readJobs(l.path)
	recs = append(recs, r)
	if len(recs) > l.max {
		recs = recs[len(recs)-l.max:]
	}
	_ = os.MkdirAll(filepath.Dir(l.path), 0o755)
	tmp := l.path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, x := range recs {
		_ = enc.Encode(x)
	}
	_ = w.Flush()
	_ = f.Close()
	_ = os.Rename(tmp, l.path)
}

// RecentJobs 最近 n 条，新的在前。
func RecentJobs(path string, n int) []JobRecord {
	recs := readJobs(path)
	out := make([]JobRecord, 0, n)
	for i := len(recs) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, recs[i])
	}
	return out
}

func readJobs(path string) []JobRecord {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []JobRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var r JobRecord
		if json.Unmarshal(sc.Bytes(), &r) == nil {
			out = append(out, r)
		}
	}
	return out
}
