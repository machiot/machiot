package users

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// RFC 6238 Appendix B, SHA-1 rows. The RFC prints 8 digits; a 6-digit code is
// the last 6 of them.
func TestTOTPCodeRFCVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1111111111:  "050471",
		1234567890:  "005924",
		2000000000:  "279037",
		20000000000: "353130",
	} {
		if got := totpCode(secret, unix/totpPeriod); got != want {
			t.Errorf("T=%d: got %s, want %s", unix, got, want)
		}
	}
}

func TestVerifyTOTP(t *testing.T) {
	secret := newTOTPSecret()
	now := time.Unix(1_700_000_015, 0)
	cur := now.Unix() / totpPeriod

	for _, tc := range []struct {
		name string
		step int64
		last int64
		ok   bool
	}{
		{"current step", cur, 0, true},
		{"previous step", cur - 1, 0, true},
		{"next step", cur + 1, 0, true},
		{"two steps old", cur - 2, 0, false},
		{"two steps ahead", cur + 2, 0, false},
		{"already used", cur, cur, false},
		{"older than last used", cur - 1, cur, false},
	} {
		step, ok := verifyTOTP(secret, totpCode(secret, tc.step), now, tc.last)
		if ok != tc.ok || (ok && step != tc.step) {
			t.Errorf("%s: step=%d ok=%v, want step=%d ok=%v", tc.name, step, ok, tc.step, tc.ok)
		}
	}
	for _, code := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := verifyTOTP(secret, code, now, 0); ok {
			t.Errorf("code %q accepted", code)
		}
	}
	if _, ok := verifyTOTP(newTOTPSecret(), totpCode(secret, cur), now, 0); ok {
		t.Error("code from another secret accepted (1 in 10^6 chance of a false failure)")
	}
}

func TestOTPAuthURL(t *testing.T) {
	secret := newTOTPSecret()
	if len(secret) != 20 {
		t.Fatalf("secret is %d bytes, want 20", len(secret))
	}
	u, err := url.Parse(otpauthURL("ada@example.com", secret))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "otpauth" || u.Host != "totp" || !strings.HasSuffix(u.Path, "machiot:ada@example.com") {
		t.Errorf("url %s", u)
	}
	if q.Get("secret") != totpB32.EncodeToString(secret) || q.Get("issuer") != "machiot" || q.Get("digits") != "6" || q.Get("period") != "30" {
		t.Errorf("query %v", q)
	}
	if strings.Contains(q.Get("secret"), "=") {
		t.Error("secret is padded")
	}
}
