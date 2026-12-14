//go:build windows

package remoteassist

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"unsafe"
)

// RememberAuthenticatedPassword must only be called for a successful target
// authentication event, never for a connection attempt or server account login.
func RememberAuthenticatedPassword(dir string, scope CredentialScope, password string) error {
	plain, err := encodeCredential(scope, password)
	if err != nil {
		return err
	}
	defer clear(plain)
	in := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	var out windows.DataBlob
	if err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	key, err := scope.storageKey()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "credential-*.tmp")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	_, err = f.Write(unsafe.Slice(out.Data, out.Size))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	from, err := windows.UTF16PtrFromString(temp)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(filepath.Join(dir, key+".bin"))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
func RememberedPassword(dir string, scope CredentialScope) (string, error) {
	key, err := scope.storageKey()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(dir, key+".bin"))
	if err != nil {
		return "", err
	}
	if len(b) == 0 || len(b) > 16384 {
		return "", os.ErrInvalid
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	plain := unsafe.Slice(out.Data, out.Size)
	defer clear(plain)
	return decodeCredential(scope, plain)
}
func ForgetRememberedPassword(dir string, scope CredentialScope) error {
	key, err := scope.storageKey()
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(dir, key+".bin"))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
