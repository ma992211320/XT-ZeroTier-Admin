package license

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"
)

func signIdentity(t *testing.T, priv *rsa.PrivateKey, id Identity) Identity {
	t.Helper()
	sum := sha256.Sum256([]byte(id.SignPayload()))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	id.Signature = base64.StdEncoding.EncodeToString(sig)
	return id
}

func TestIdentityVerify(t *testing.T) {
	priv, pub := testKey(t)
	install := "aabbccdd11223344556677889900aabbccddeeff0011"
	now := time.Unix(1_700_000_000, 0)
	tk := signIdentity(t, priv, Identity{
		InstallID: install, AccountID: 15, Name: "王|五", Exp: now.Unix() + 3600, ServerTime: now.Unix(),
	})
	if err := tk.Verify(install, pub, now); err != nil {
		t.Fatalf("有效身份票应通过: %v", err)
	}
	if err := tk.Verify("ff"+install[2:], pub, now); err != ErrIdentityInstall {
		t.Fatalf("签给别的储存端应拒绝，得到 %v", err)
	}
	if err := tk.Verify(install, pub, now.Add(30*time.Hour)); err != ErrIdentityExpired {
		t.Fatalf("过期应拒绝，得到 %v", err)
	}
	forged := tk
	forged.AccountID = 8
	if err := forged.Verify(install, pub, now); err != ErrIdentity {
		t.Fatalf("改账号编号应验签失败，得到 %v", err)
	}
	renamed := tk
	renamed.Name = "张三"
	if err := renamed.Verify(install, pub, now); err != ErrIdentity {
		t.Fatalf("改姓名应验签失败，得到 %v", err)
	}
}

func TestLicenseTicketNotAcceptedAsIdentity(t *testing.T) {
	priv, pub := testKey(t)
	install := "aabbccdd11223344556677889900aabbccddeeff0011"
	now := time.Unix(1_700_000_000, 0)
	lic := signTicket(t, priv, pub, install, 15, now.Unix()+3600, now.Unix(), "")
	id := Identity{InstallID: install, AccountID: 15, Exp: lic.Exp, ServerTime: lic.ServerTime, Signature: lic.Signature}
	if err := id.Verify(install, pub, now); err != ErrIdentity {
		t.Fatalf("许可票签名不得当身份票用，得到 %v", err)
	}
}
