package remoteassist

import (
	"crypto/rand"
	"errors"
	"math/big"
	"regexp"
)

// TaskPassword is the elevated task that sets the service's permanent
// password; RustDesk only accepts --password from an elevated process.
const TaskPassword = "remote-password"

const passwordFile = ".connect-password"

// Letters and digits that cannot be misread when read out over the phone.
const passwordChars = "23456789abcdefghjkmnpqrstuvwxyz"

var passwordRe = regexp.MustCompile(`^[0-9A-Za-z]{6,32}$`)

// NewPassword makes the unattended-access password shown in the assist window.
func NewPassword() string {
	b := make([]byte, 8)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(passwordChars))))
		if err != nil {
			panic(err)
		}
		b[i] = passwordChars[n.Int64()]
	}
	return string(b)
}

// CheckPassword keeps passwords to letters and digits, so they never act as
// command switches or need quoting.
func CheckPassword(p string) error {
	if !passwordRe.MatchString(p) {
		return errors.New("密码为 6 至 32 位字母或数字")
	}
	return nil
}
