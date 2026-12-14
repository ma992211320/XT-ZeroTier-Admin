package license

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pinming-projects/internal/store"
)

func testKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pub := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	return k, pub
}

func signTicket(t *testing.T, priv *rsa.PrivateKey, pub, installID string, userID int, exp, srv int64, code string) Ticket {
	t.Helper()
	tk := Ticket{
		InstallID: installID, UserID: userID, Exp: exp, ServerTime: srv,
		DailyCode: code, PublicKey: pub,
	}
	sum := sha256.Sum256([]byte(tk.SignPayload()))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	tk.Signature = base64.StdEncoding.EncodeToString(sig)
	return tk
}

func TestTicketVerify(t *testing.T) {
	priv, pub := testKey(t)
	id := "aa" + "bb" + "ccdd11223344556677889900aabbccddeeff0011"
	now := time.Unix(1_700_000_000, 0)
	tk := signTicket(t, priv, pub, id, 7, now.Unix()+3600, now.Unix(), "7K3M-2Q9P")
	if err := tk.Verify(id, now, now.Unix()); err != nil {
		t.Fatalf("有效票应通过: %v", err)
	}
	if err := tk.Verify("ff"+id[2:], now, now.Unix()); err != ErrInstall {
		t.Fatalf("错安装 ID 应得 ErrInstall，得到 %v", err)
	}
	if err := tk.Verify(id, now.Add(30*time.Hour), now.Unix()); err != ErrExpired {
		t.Fatalf("过期应得 ErrExpired，得到 %v", err)
	}
	if err := tk.Verify(id, now.Add(-10*time.Minute), now.Unix()); err != ErrExpired {
		t.Fatalf("时钟回拨应得 ErrExpired，得到 %v", err)
	}
	bad := tk
	bad.Signature = base64.StdEncoding.EncodeToString([]byte("nope"))
	if err := bad.Verify(id, now, now.Unix()); err != ErrSign {
		t.Fatalf("坏签名应得 ErrSign，得到 %v", err)
	}
}

func TestSaveLoadCheck(t *testing.T) {
	priv, pub := testKey(t)
	root := t.TempDir()
	id, err := EnsureInstallID(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tk := signTicket(t, priv, pub, id, 1, now.Unix()+3600, now.Unix(), "ABCD-EF01")
	if err := ApplyTicket(root, "refresh-plain", tk); err != nil {
		t.Fatal(err)
	}
	f, err := Check(root, now)
	if err != nil || f.Ticket.DailyCode != "ABCD-EF01" || f.RefreshToken != "refresh-plain" {
		t.Fatalf("Check: %+v %v", f, err)
	}
	v := StatusView(root)
	if !v.OK || v.DailyCode != "ABCD-EF01" {
		t.Fatalf("StatusView: %+v", v)
	}
}

func TestEnsureInstallIDReuse(t *testing.T) {
	pd := t.TempDir()
	t.Setenv("ProgramData", pd)
	id1, err := EnsureInstallID("")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	id2, err := EnsureInstallID(root)
	if err != nil || id1 != id2 {
		t.Fatalf("应复用已有安装 ID: %s %s %v", id1, id2, err)
	}
}

func TestLoadPrefersNewest(t *testing.T) {
	pd := t.TempDir()
	t.Setenv("ProgramData", pd)
	root := t.TempDir()
	priv, pub := testKey(t)
	id, err := EnsureInstallID(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := signTicket(t, priv, pub, id, 1, now.Unix()+60, now.Unix(), "OLD1-0000")
	fresh := signTicket(t, priv, pub, id, 1, now.Unix()+3600, now.Unix(), "NEW2-0000")
	if err := Save(root, &File{InstallID: id, ReceivedAt: now.Unix() - 100, Ticket: old}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fallbackDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	newer := File{InstallID: id, ReceivedAt: now.Unix(), Ticket: fresh}
	b, err := json.Marshal(newer)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fallbackDir(), fileName), b, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(root)
	if err != nil || got.Ticket.DailyCode != "NEW2-0000" {
		t.Fatalf("应取较新的票: %+v %v", got, err)
	}
}

func TestCheckPrefersMatchingInstallID(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ProgramData", t.TempDir())
	id, err := EnsureInstallID(root)
	if err != nil {
		t.Fatal(err)
	}
	// ProgramData 里有一张更新、但属于别的安装 ID 的票（配置丢失期间生成的），项目库里是本机那张
	_ = os.WriteFile(filepath.Join(fallbackDir(), fileName), []byte(`{"install_id":"`+strings.Repeat("b", 64)+`","received_at":9999999999,"ticket":{"install_id":"`+strings.Repeat("b", 64)+`"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(root, store.SysDir, fileName), []byte(`{"install_id":"`+id+`","received_at":1,"ticket":{"install_id":"`+id+`"}}`), 0o600)
	f, err := loadFor(root, id)
	if err != nil || f.Ticket.InstallID != id {
		t.Fatalf("应取和本机 ID 对得上的那张：%+v %v", f, err)
	}
}
