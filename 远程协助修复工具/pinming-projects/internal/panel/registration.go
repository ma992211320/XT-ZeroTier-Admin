package panel

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

var registrationTokenPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var registrationCodePattern = regexp.MustCompile(`^[0-9]{6}$`)

// RegistrationEmailCodeResult contains no OTP; the code is sent only by email.
type RegistrationEmailCodeResult struct {
	VerificationToken string `json:"verification_token"`
	RetryAfter        int    `json:"retry_after"`
	Message           string `json:"message"`
	Error             string `json:"error,omitempty"`
}

func validateRegistrationProof(code, token string) error {
	if !registrationTokenPattern.MatchString(token) {
		return fmt.Errorf("请先为当前邮箱获取验证码")
	}
	if !registrationCodePattern.MatchString(code) {
		return fmt.Errorf("请输入 6 位邮箱验证码")
	}
	return nil
}

// RegistrationEmailCode preserves the server cooldown even when delivery is rejected.
// The verification token stays in the dialog's memory; it is not an account session.
func (c *Client) RegistrationEmailCode(email, token string) RegistrationEmailCodeResult {
	if token != "" && !registrationTokenPattern.MatchString(token) {
		return RegistrationEmailCodeResult{Error: "验证会话已失效，请重新获取验证码"}
	}
	raw, err := c.do(http.MethodPost, "/api/desktop/register-code", "", map[string]string{
		"email": strings.TrimSpace(email), "verification_token": token,
	})
	if err != nil {
		result := RegistrationEmailCodeResult{Error: err.Error()}
		if ae, ok := err.(*APIError); ok {
			if retry, ok := ae.Data["retry_after"].(float64); ok && retry > 0 && retry <= 3600 {
				result.RetryAfter = int(retry)
			}
		}
		return result
	}
	var result RegistrationEmailCodeResult
	if err := decodeData(raw, &result); err != nil || !registrationTokenPattern.MatchString(result.VerificationToken) {
		return RegistrationEmailCodeResult{Error: "验证码服务返回异常，请稍后重试"}
	}
	if result.RetryAfter <= 0 || result.RetryAfter > 3600 {
		result.RetryAfter = 60
	}
	return result
}
