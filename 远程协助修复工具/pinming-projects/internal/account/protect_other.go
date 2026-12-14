//go:build !windows

package account

import "strings"

func protect(plain string) (string, error) {
	return "plain:" + plain, nil
}

func unprotect(stored string) (string, error) {
	if strings.HasPrefix(stored, "plain:") {
		return strings.TrimPrefix(stored, "plain:"), nil
	}
	return stored, nil
}
