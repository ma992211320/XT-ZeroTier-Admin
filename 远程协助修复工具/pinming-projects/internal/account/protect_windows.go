//go:build windows

package account

import (
	"encoding/base64"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func protect(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	inBytes := []byte(plain)
	in := windows.DataBlob{Size: uint32(len(inBytes)), Data: &inBytes[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	cp := make([]byte, out.Size)
	copy(cp, unsafe.Slice(out.Data, out.Size))
	return "dpapi:" + base64.StdEncoding.EncodeToString(cp), nil
}

func unprotect(stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if strings.HasPrefix(stored, "plain:") {
		return strings.TrimPrefix(stored, "plain:"), nil
	}
	raw := stored
	if strings.HasPrefix(stored, "dpapi:") {
		raw = strings.TrimPrefix(stored, "dpapi:")
	}
	bin, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", err
	}
	if len(bin) == 0 {
		return "", nil
	}
	in := windows.DataBlob{Size: uint32(len(bin)), Data: &bin[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}
