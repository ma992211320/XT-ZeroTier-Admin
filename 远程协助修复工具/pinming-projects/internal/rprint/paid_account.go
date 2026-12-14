package rprint

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"pinming-projects/internal/panel"
)

// PaidPrinter 为公开的报价，不能携带账户令牌。
type PaidPrinter struct {
	Duplex    bool   `json:"duplex,omitempty"`
	ID        string `json:"id"`
	OwnerID   int    `json:"owner_id"`
	UnitPrice string `json:"unit_price"`
}

func samePaid(a, b *PaidPrinter) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

type PaidSession struct {
	Token string     `json:"token"`
	User  panel.User `json:"user"`
}

func LoadPaidSession() (*PaidSession, error) {
	b, err := os.ReadFile(filepath.Join(DataDir(), "paid-session.dat"))
	if err != nil {
		return nil, errors.New("请先在收费打印客户端登录账户")
	}
	b, err = unprotectPaid(b)
	if err != nil {
		return nil, errors.New("登录信息无法解密，请重新登录")
	}
	var s PaidSession
	if json.Unmarshal(b, &s) != nil || s.Token == "" {
		return nil, errors.New("请先登录账户")
	}
	return &s, nil
}
func SavePaidSession(s *PaidSession) error {
	if err := securePaidDir(); err != nil {
		return err
	}
	path := filepath.Join(DataDir(), "paid-session.dat")
	if s == nil {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	b, err = protectPaid(b)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(DataDir(), "session-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	cerr := f.Close()
	if err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func PaidInstallID() (string, error) {
	if err := securePaidDir(); err != nil {
		return "", err
	}
	path := filepath.Join(DataDir(), "install-id")
	b, err := os.ReadFile(path)
	if err == nil && validHex(string(b), 32) {
		return string(b), nil
	}
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	id := NewID() + NewID() + NewID()
	id = id[:32]
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		b, err = os.ReadFile(path)
		if err == nil && validHex(string(b), 32) {
			return string(b), nil
		}
		return "", errors.New("设备编号损坏")
	}
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(id)
	if err == nil {
		err = f.Sync()
	}
	cerr := f.Close()
	if err == nil {
		err = cerr
	}
	return id, err
}
