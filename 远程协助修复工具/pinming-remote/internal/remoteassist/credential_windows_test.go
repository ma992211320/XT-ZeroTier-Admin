//go:build windows

package remoteassist

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsRememberedPassword(t *testing.T) {
	dir := t.TempDir()
	scope := CredentialScope{AccountID: 7, DeviceKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), AuthVersion: 1}
	password := "XT-test-secret-1"
	if err := RememberAuthenticatedPassword(dir, scope, password); err != nil {
		t.Fatal(err)
	}
	got, err := RememberedPassword(dir, scope)
	if err != nil || got != password {
		t.Fatalf("DPAPI roundtrip failed: %v", err)
	}
	key, _ := scope.storageKey()
	cipher, err := os.ReadFile(filepath.Join(dir, key+".bin"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(cipher, []byte(password)) {
		t.Fatal("plaintext password on disk")
	}
	for _, other := range []CredentialScope{{AccountID: 8, DeviceKey: scope.DeviceKey, AuthVersion: 1}, {AccountID: 7, DeviceKey: scope.DeviceKey, AuthVersion: 2}} {
		if _, err := RememberedPassword(dir, other); err == nil {
			t.Fatal("credential reused across account/version")
		}
	}
	if err := RememberAuthenticatedPassword(dir, scope, "XT-test-secret-2"); err != nil {
		t.Fatal(err)
	}
	if got, err := RememberedPassword(dir, scope); err != nil || got != "XT-test-secret-2" {
		t.Fatalf("replace failed: %v", err)
	}
	if err := ForgetRememberedPassword(dir, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := RememberedPassword(dir, scope); !os.IsNotExist(err) {
		t.Fatalf("forgotten credential still readable: %v", err)
	}
	if err := ForgetRememberedPassword(dir, scope); err != nil {
		t.Fatal(err)
	}
}
