package remoteassist

import (
	"encoding/base64"
	"testing"
)

func TestCredentialIsolation(t *testing.T) {
	scope := CredentialScope{7, base64.StdEncoding.EncodeToString(make([]byte, 32)), 1}
	plain, err := encodeCredential(scope, "example-secret")
	if err != nil {
		t.Fatal(err)
	}
	if value, err := decodeCredential(scope, plain); err != nil || value != "example-secret" {
		t.Fatal("roundtrip failed", err)
	}
	original, _ := scope.storageKey()
	other := make([]byte, 32)
	other[0] = 1
	for _, changed := range []CredentialScope{{8, scope.DeviceKey, 1}, {7, scope.DeviceKey, 2}, {7, base64.StdEncoding.EncodeToString(other), 1}} {
		key, err := changed.storageKey()
		if err != nil || key == original {
			t.Fatal("credential filename collision")
		}
		if _, err = decodeCredential(changed, plain); err == nil {
			t.Fatal("cross-scope credential accepted")
		}
	}
	if _, err := encodeCredential(CredentialScope{}, "example-secret"); err == nil {
		t.Fatal("invalid scope accepted")
	}
}
