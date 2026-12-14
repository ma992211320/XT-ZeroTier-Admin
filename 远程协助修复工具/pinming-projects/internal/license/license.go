// Package license 储存端本机许可：安装 ID、签名票验票与落盘。
// 不依赖 Windows API，可在任意平台测。
package license

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"pinming-projects/internal/store"
)

const (
	// TicketTTL 与网站签发一致。
	TicketTTL = 24 * time.Hour
	// TicketGrace 断网宽限。
	TicketGrace = 2 * time.Hour
	fileName    = "license.json"
	idFileName  = "install-id"
)

var (
	// ErrMissing 还没有许可文件。
	ErrMissing = errors.New("还没有储存端授权，请登录本站并激活")
	// ErrExpired 票已过期。
	ErrExpired = errors.New("储存端许可已过期，请联网后由服务自动对码，或到网站续费")
	// ErrInstall 安装 ID 对不上。
	ErrInstall = errors.New("许可不是这台安装的")
	// ErrSign 签名无效。
	ErrSign = errors.New("许可票签名无效")
)

// Ticket 网站签发的许可票。
type Ticket struct {
	InstallID  string `json:"install_id"`
	UserID     int    `json:"user_id"`
	Exp        int64  `json:"exp"`
	ServerTime int64  `json:"server_time"`
	DailyCode  string `json:"daily_code"`
	Signature  string `json:"signature"`
	PublicKey  string `json:"public_key"`
}

// File 落在 _系统 或 ProgramData 的许可。
type File struct {
	InstallID    string `json:"install_id"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ReceivedAt   int64  `json:"received_at"`
	Ticket       Ticket `json:"ticket"`
}

// View 给设置界面。
type View struct {
	OK          bool   `json:"ok"`
	DailyCode   string `json:"dailyCode"`
	ExpiresAt   string `json:"expiresAt"`
	Message     string `json:"message"`
	Purchased   bool   `json:"purchased"`
	Bound       bool   `json:"bound"`
	InstallID   string `json:"installId"`
	MachineHint string `json:"machineHint"`
}

// SignPayload 与网站 openssl_sign 的原文一致。
func (t Ticket) SignPayload() string {
	return t.InstallID + "|" + strconv.Itoa(t.UserID) + "|" +
		strconv.FormatInt(t.Exp, 10) + "|" + strconv.FormatInt(t.ServerTime, 10) + "|" + t.DailyCode
}

// Verify 验签、安装 ID、过期（含宽限）。receivedAt 为收票时的本机 unix，用于拒绝过度回拨时钟。
func (t Ticket) Verify(installID string, now time.Time, receivedAt int64) error {
	if strings.TrimSpace(t.InstallID) == "" || t.InstallID != installID {
		return ErrInstall
	}
	if err := verifyRSA(t.PublicKey, t.SignPayload(), t.Signature); err != nil {
		return err
	}
	unix := now.Unix()
	if receivedAt > 0 && unix+300 < receivedAt {
		return ErrExpired
	}
	if unix > t.Exp+int64(TicketGrace/time.Second) {
		return ErrExpired
	}
	return nil
}

func verifyRSA(pubPEM, payload, sigB64 string) error {
	block, _ := pem.Decode([]byte(pubPEM))
	if block == nil {
		return ErrSign
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return ErrSign
	}
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return ErrSign
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return ErrSign
	}
	sum := sha256.Sum256([]byte(payload))
	if err := rsa.VerifyPKCS1v15(rsaPub, crypto.SHA256, sum[:], sig); err != nil {
		return ErrSign
	}
	return nil
}

// EnsureInstallID 读或生成安装 ID。先扫所有落盘位置，避免 _系统 与 ProgramData 各写一串。
func EnsureInstallID(projectRoot string) (string, error) {
	dirs := stateDirs(projectRoot)
	id := ""
	for _, dir := range dirs {
		b, err := os.ReadFile(filepath.Join(dir, idFileName))
		if err != nil {
			continue
		}
		got := strings.TrimSpace(string(b))
		if licenseIDOK(got) {
			id = got
			break
		}
	}
	if id == "" {
		var err error
		id, err = newInstallID()
		if err != nil {
			return "", err
		}
	}
	var last error
	n := 0
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			last = err
			continue
		}
		p := filepath.Join(dir, idFileName)
		if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) == id {
			n++
			continue
		}
		if err := os.WriteFile(p, []byte(id+"\n"), 0o600); err != nil {
			last = err
			continue
		}
		n++
	}
	if n == 0 {
		if last != nil {
			return "", last
		}
		return "", fmt.Errorf("写不了安装 ID")
	}
	return id, nil
}

func newInstallID() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func licenseIDOK(id string) bool {
	if len(id) < 32 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Load 读许可。多处都有文件时取收票时间最新的一份，避免加固后只写出 ProgramData。
func Load(projectRoot string) (*File, error) {
	var best *File
	for _, dir := range stateDirs(projectRoot) {
		b, err := os.ReadFile(filepath.Join(dir, fileName))
		if err != nil {
			continue
		}
		var f File
		if json.Unmarshal(b, &f) != nil || f.Ticket.InstallID == "" {
			continue
		}
		if best == nil || f.ReceivedAt > best.ReceivedAt || (f.ReceivedAt == best.ReceivedAt && f.Ticket.Exp > best.Ticket.Exp) {
			cp := f
			best = &cp
		}
	}
	if best == nil {
		return nil, ErrMissing
	}
	return best, nil
}

// loadFor 和 Load 一样取最新的一份，但有和本机安装 ID 对得上的就只在这些里取：
// 配置丢失期间 ProgramData 可能被写进一张别的 ID 的票，不能让它顶掉项目库里那张正确的。
func loadFor(projectRoot, id string) (*File, error) {
	var best *File
	for _, dir := range stateDirs(projectRoot) {
		b, err := os.ReadFile(filepath.Join(dir, fileName))
		if err != nil {
			continue
		}
		var f File
		if json.Unmarshal(b, &f) != nil || f.Ticket.InstallID != id {
			continue
		}
		if best == nil || f.ReceivedAt > best.ReceivedAt || (f.ReceivedAt == best.ReceivedAt && f.Ticket.Exp > best.Ticket.Exp) {
			cp := f
			best = &cp
		}
	}
	if best != nil {
		return best, nil
	}
	return Load(projectRoot)
}

// Save 写入项目库 _系统，并尽量同步一份到 ProgramData。
func Save(projectRoot string, f *File) error {
	if f == nil {
		return ErrMissing
	}
	if f.ReceivedAt == 0 {
		f.ReceivedAt = time.Now().Unix()
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	var last error
	n := 0
	for _, dir := range stateDirs(projectRoot) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			last = err
			continue
		}
		p := filepath.Join(dir, fileName)
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			last = err
			continue
		}
		if err := os.Rename(tmp, p); err != nil {
			last = err
			continue
		}
		n++
	}
	if n == 0 {
		if last != nil {
			return last
		}
		return fmt.Errorf("写不了许可文件")
	}
	return nil
}

// Check 验当前许可是否仍可运行。
func Check(projectRoot string, now time.Time) (*File, error) {
	id, err := EnsureInstallID(projectRoot)
	if err != nil {
		return nil, err
	}
	f, err := loadFor(projectRoot, id)
	if err != nil {
		return nil, err
	}
	if err := f.Ticket.Verify(id, now, f.ReceivedAt); err != nil {
		return f, err
	}
	return f, nil
}

// ApplyTicket 把网站票写入本机。
func ApplyTicket(projectRoot string, refresh string, t Ticket) error {
	id, err := EnsureInstallID(projectRoot)
	if err != nil {
		return err
	}
	if err := t.Verify(id, time.Now(), time.Now().Unix()); err != nil {
		return err
	}
	f := &File{InstallID: id, RefreshToken: strings.TrimSpace(refresh), ReceivedAt: time.Now().Unix(), Ticket: t}
	if old, err := Load(projectRoot); err == nil && old != nil && f.RefreshToken == "" {
		f.RefreshToken = old.RefreshToken
	}
	return Save(projectRoot, f)
}

// StatusView 本机许可给界面看。
func StatusView(projectRoot string) View {
	id, _ := EnsureInstallID(projectRoot)
	f, err := Check(projectRoot, time.Now())
	v := View{InstallID: id}
	if err == nil && f != nil {
		v.OK = true
		v.Bound = true
		v.Purchased = true
		v.DailyCode = f.Ticket.DailyCode
		v.ExpiresAt = time.Unix(f.Ticket.Exp, 0).Local().Format("2006-01-02 15:04")
		v.Message = "已激活，自动对码 " + f.Ticket.DailyCode
		return v
	}
	if errors.Is(err, ErrExpired) {
		v.Bound = true
		v.Message = err.Error()
		if f != nil {
			v.DailyCode = f.Ticket.DailyCode
		}
		return v
	}
	if err != nil {
		v.Message = err.Error()
	}
	return v
}

func stateDirs(projectRoot string) []string {
	var out []string
	if projectRoot != "" {
		out = append(out, filepath.Join(projectRoot, store.SysDir))
	}
	out = append(out, fallbackDir())
	return out
}

func fallbackDir() string {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		if runtime.GOOS == "windows" {
			dir = `C:\ProgramData`
		} else {
			dir = filepath.Join(os.TempDir(), "pinming-projects")
		}
	}
	return filepath.Join(dir, "PinmingProjects")
}
