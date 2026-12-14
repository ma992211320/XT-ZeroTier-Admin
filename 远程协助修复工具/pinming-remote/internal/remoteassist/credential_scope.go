package remoteassist

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
)

type CredentialScope struct {
	AccountID   int64  `json:"accountId"`
	DeviceKey   string `json:"deviceKey"`
	AuthVersion uint64 `json:"authVersion"`
}

func (s CredentialScope) storageKey() (string, error) {
	key, err := base64.StdEncoding.DecodeString(s.DeviceKey)
	if err != nil || len(key) != 32 || s.AccountID <= 0 || s.AuthVersion == 0 {
		return "", errors.New("invalid credential scope")
	}
	digest := sha256.Sum256([]byte("XT-REMOTE-CREDENTIAL-V1\n" + strconv.FormatInt(s.AccountID, 10) + "\n" + s.DeviceKey + "\n" + strconv.FormatUint(s.AuthVersion, 10)))
	return hex.EncodeToString(digest[:]), nil
}

type savedCredential struct {
	Scope    CredentialScope `json:"scope"`
	Password string          `json:"password"`
}

func encodeCredential(scope CredentialScope, password string) ([]byte, error) {
	if _, err := scope.storageKey(); err != nil {
		return nil, err
	}
	if len(password) < 8 || len(password) > 128 {
		return nil, errors.New("invalid safety password length")
	}
	return json.Marshal(savedCredential{Scope: scope, Password: password})
}
func decodeCredential(scope CredentialScope, plain []byte) (string, error) {
	if _, err := scope.storageKey(); err != nil {
		return "", err
	}
	var saved savedCredential
	if len(plain) > 4096 || json.Unmarshal(plain, &saved) != nil || saved.Scope != scope || len(saved.Password) < 8 || len(saved.Password) > 128 {
		return "", errors.New("credential scope mismatch or invalid data")
	}
	return saved.Password, nil
}
