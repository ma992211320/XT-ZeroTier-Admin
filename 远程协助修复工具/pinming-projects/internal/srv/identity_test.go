package srv

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/proto"
)

const testInstallID = "aabbccdd11223344556677889900aabbccddeeff0011"

var (
	testKeyOnce sync.Once
	testPriv    *rsa.PrivateKey
	testPub     string
)

func testIdentityKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	testKeyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
		if err != nil {
			panic(err)
		}
		testPriv = k
		testPub = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	})
	return testPriv, testPub
}

func signTestIdentity(t *testing.T, tk proto.IdentityTicket) proto.IdentityTicket {
	t.Helper()
	priv, _ := testIdentityKey(t)
	id := license.Identity{InstallID: tk.InstallID, AccountID: tk.AccountID, Name: tk.Name,
		Exp: tk.Exp, ServerTime: tk.ServerTime}
	sum := sha256.Sum256([]byte(id.SignPayload()))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	tk.Signature = base64.StdEncoding.EncodeToString(sig)
	return tk
}

// identity 签一张给本测试储存端、24 小时有效的身份票。
func (h *harness) identity(accountID int, name string) proto.IdentityTicket {
	h.t.Helper()
	now := time.Now().Unix()
	return signTestIdentity(h.t, proto.IdentityTicket{
		InstallID: testInstallID, AccountID: accountID, Name: name, Exp: now + 86400, ServerTime: now,
	})
}

// login 让设备提交身份票，等同用户端登录本站后的效果。
func (h *harness) login(tok string, accountID int, name string) {
	h.t.Helper()
	code, resp := h.do(http.MethodPost, "/api/identity", tok, proto.IdentityReq{Ticket: h.identity(accountID, name)})
	if code != http.StatusOK || !resp.Success {
		h.t.Fatalf("identity: %d %s", code, resp.Message)
	}
}

func TestHelloCarriesInstallID(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	_, resp := h.do(http.MethodGet, "/api/hello", "", nil)
	var rep proto.DiscoverReply
	h.into(resp, &rep)
	if rep.InstallID != testInstallID {
		t.Fatalf("hello 应带安装 ID: %+v", rep)
	}
}

func TestIdentityTicketVerified(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("d1", nil)
	h.login(tok, 15, "王五")
	code, resp := h.do(http.MethodGet, "/api/me", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("me: %d %s", code, resp.Message)
	}
	var me proto.Me
	h.into(resp, &me)
	if me.AccountID != 15 || me.Name != "王五" || me.Role != proto.RoleMember {
		t.Fatalf("验过身份票后应是该账号: %+v", me)
	}

	code, _ = h.do(http.MethodDelete, "/api/identity", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("退出: %d", code)
	}
	_, resp = h.do(http.MethodGet, "/api/me", tok, nil)
	h.into(resp, &me)
	if me.AccountID != 0 || me.Role != proto.RoleUnverified {
		t.Fatalf("退出后应为未验证: %+v", me)
	}
}

func TestIdentityRejectsForgery(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("d1", nil)
	now := time.Now().Unix()

	forged := h.identity(15, "王五")
	forged.AccountID = 8
	expired := signTestIdentity(t, proto.IdentityTicket{
		InstallID: testInstallID, AccountID: 15, Name: "王五", Exp: now - 3*3600, ServerTime: now - 90000,
	})
	other := signTestIdentity(t, proto.IdentityTicket{
		InstallID: "ff" + testInstallID[2:], AccountID: 15, Name: "王五", Exp: now + 3600, ServerTime: now,
	})
	for name, tk := range map[string]proto.IdentityTicket{"改账号": forged, "过期": expired, "别的储存端": other} {
		code, resp := h.do(http.MethodPost, "/api/identity", tok, proto.IdentityReq{Ticket: tk})
		if code != http.StatusForbidden {
			t.Fatalf("%s 应拒绝: %d %s", name, code, resp.Message)
		}
	}
	d, _ := h.st.DeviceByID("d1")
	if d.VerifiedAccountID() != 0 {
		t.Fatalf("被拒的票不得写入账号: %+v", d)
	}
}

func TestSelfReportedAccountIgnored(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("d1", nil)
	code, _ := h.do(http.MethodPost, "/api/profile", tok, map[string]any{"name": "张三", "accountId": 8})
	if code != http.StatusOK {
		t.Fatalf("旧接口应兼容: %d", code)
	}
	d, _ := h.st.DeviceByID("d1")
	if d.VerifiedAccountID() != 0 || d.AccountID != 0 {
		t.Fatalf("自报账号编号不得采信: %+v", d)
	}
	code, resp := h.do(http.MethodGet, "/api/drive/list", tok, nil)
	if code != http.StatusForbidden || !strings.Contains(resp.Message, "登录") {
		t.Fatalf("自报账号不得打开网盘: %d %s", code, resp.Message)
	}
}
