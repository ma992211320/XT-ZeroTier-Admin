package license

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// IdentityGrace 身份票过期后的宽限，与许可票一致。
const IdentityGrace = TicketGrace

var (
	// ErrIdentity 身份票无效。
	ErrIdentity = errors.New("本站账号身份票无效，请在用户端重新登录")
	// ErrIdentityExpired 身份票已过期。
	ErrIdentityExpired = errors.New("本站账号身份票已过期，请在用户端重新登录")
	// ErrIdentityInstall 身份票不是签给这台储存端的。
	ErrIdentityInstall = errors.New("身份票不是签给这台储存端的")
	// ErrNoLicenseKey 储存端还没有许可票，拿不到验签公钥。
	ErrNoLicenseKey = errors.New("储存端尚未激活，暂时无法核对本站账号")
)

// Identity 网站签发的「某账号在某台储存端上」的身份票。
type Identity struct {
	InstallID  string `json:"install_id"`
	AccountID  int    `json:"account_id"`
	Name       string `json:"name"`
	Exp        int64  `json:"exp"`
	ServerTime int64  `json:"server_time"`
	Signature  string `json:"signature"`
}

// SignPayload 与网站 StoragedLicense::identityPayload 一致。
func (t Identity) SignPayload() string {
	return "xt-identity|" + t.InstallID + "|" + strconv.Itoa(t.AccountID) + "|" +
		base64.StdEncoding.EncodeToString([]byte(t.Name)) + "|" +
		strconv.FormatInt(t.Exp, 10) + "|" + strconv.FormatInt(t.ServerTime, 10)
}

// Verify 验签、核对安装 ID 与有效期（含宽限）。
func (t Identity) Verify(installID, publicKey string, now time.Time) error {
	if t.AccountID <= 0 || strings.TrimSpace(t.Signature) == "" {
		return ErrIdentity
	}
	if strings.TrimSpace(t.InstallID) == "" || t.InstallID != installID {
		return ErrIdentityInstall
	}
	if err := verifyRSA(publicKey, t.SignPayload(), t.Signature); err != nil {
		return ErrIdentity
	}
	if now.Unix() > t.Exp+int64(IdentityGrace/time.Second) {
		return ErrIdentityExpired
	}
	return nil
}

// IdentityKey 本机安装 ID 与许可票里的网站公钥，供验身份票。
func IdentityKey(projectRoot string) (installID, publicKey string, err error) {
	f, err := Load(projectRoot)
	if err != nil || f == nil || strings.TrimSpace(f.Ticket.PublicKey) == "" {
		return "", "", ErrNoLicenseKey
	}
	id := strings.TrimSpace(f.InstallID)
	if id == "" {
		id = f.Ticket.InstallID
	}
	return id, f.Ticket.PublicKey, nil
}

// OwnerAccount 许可票里激活本机的账号编号。没有许可时为 0。
func OwnerAccount(projectRoot string) int {
	f, err := Load(projectRoot)
	if err != nil || f == nil {
		return 0
	}
	return f.Ticket.UserID
}
