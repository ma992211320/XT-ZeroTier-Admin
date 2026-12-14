package remoteassist

import (
	"strings"
	"testing"
	"time"
)

func TestEnrollmentChallengeBinding(t *testing.T) {
	c := EnrollmentChallenge{AccountID: 7, DeviceID: "123456789", Nonce: strings.Repeat("a", 64), ExpiresAt: 1800000090}
	c.Message = "XT-REMOTE-ENROLL-V1\n7\n123456789\n" + c.Nonce + "\n1800000090"
	now := time.Unix(1800000000, 0)
	if err := c.Validate(7, "123456789", now); err != nil {
		t.Fatal(err)
	}
	if c.Validate(8, "123456789", now) == nil || c.Validate(7, "987654321", now) == nil {
		t.Fatal("identity mismatch accepted")
	}
	if c.Validate(7, "123456789", time.Unix(c.ExpiresAt, 0)) == nil {
		t.Fatal("expired request accepted")
	}
	c.Message += "\nextra"
	if c.Validate(7, "123456789", now) == nil {
		t.Fatal("additional signing content accepted")
	}
}
