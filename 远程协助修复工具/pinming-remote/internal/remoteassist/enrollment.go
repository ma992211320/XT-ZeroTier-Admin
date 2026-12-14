package remoteassist

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// EnrollmentChallenge is returned by the XT account API. Message is validated
// locally before the engine is asked to sign; the account is server-authenticated.
type EnrollmentChallenge struct {
	AccountID int64  `json:"account_id"`
	DeviceID  string `json:"device_id"`
	Nonce     string `json:"nonce"`
	ExpiresAt int64  `json:"expires_at"`
	Message   string `json:"message"`
}

func (c EnrollmentChallenge) Validate(accountID int64, deviceID string, now time.Time) error {
	normalized, err := NormalizeID(deviceID)
	if err != nil || normalized != deviceID || accountID <= 0 || c.AccountID != accountID || c.DeviceID != deviceID {
		return errors.New("invalid enrollment identity")
	}
	if len(c.Nonce) != 64 || strings.IndexFunc(c.Nonce, func(r rune) bool { return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') }) >= 0 {
		return errors.New("invalid enrollment nonce")
	}
	seconds := now.Unix()
	if c.ExpiresAt <= seconds || c.ExpiresAt-seconds > 120 {
		return errors.New("expired enrollment challenge")
	}
	expected := "XT-REMOTE-ENROLL-V1\n" + strconv.FormatInt(accountID, 10) + "\n" + deviceID + "\n" + c.Nonce + "\n" + strconv.FormatInt(c.ExpiresAt, 10)
	if c.Message != expected {
		return fmt.Errorf("enrollment challenge does not match account and device")
	}
	return nil
}
