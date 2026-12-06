package auth

import (
	"testing"
	"time"
)

func TestCaptchaChallengeVerifyAndSingleUse(t *testing.T) {
	mgr := NewCaptchaManagerWithSecret("test-secret-key-for-captcha")

	challenge, err := mgr.generateChallengeWithCode("AB34K")
	if err != nil {
		t.Fatalf("GenerateChallenge failed: %v", err)
	}
	if challenge.ChallengeToken == "" || challenge.ImageDataURL == "" {
		t.Fatal("expected non-empty challenge token and image")
	}

	// Correct case-insensitive answer should return a valid session token
	sessionToken, exp, err := mgr.VerifyAnswer(challenge.ChallengeToken, "ab34k")
	if err != nil {
		t.Fatalf("expected valid answer to succeed, got %v", err)
	}
	if sessionToken == "" || !exp.After(time.Now()) {
		t.Fatal("expected valid session token and future expiration")
	}
	if _, err := mgr.ValidateSessionToken(sessionToken); err != nil {
		t.Fatalf("ValidateSessionToken failed: %v", err)
	}

	// Replay of the same challenge must fail (single-use)
	if _, _, err := mgr.VerifyAnswer(challenge.ChallengeToken, "AB34K"); err == nil {
		t.Fatal("expected replayed challenge to be rejected")
	}

	// Wrong answer on a new challenge should fail and consume it
	c2, err := mgr.GenerateChallenge()
	if err != nil {
		t.Fatalf("GenerateChallenge failed: %v", err)
	}
	if _, _, err := mgr.VerifyAnswer(c2.ChallengeToken, "WRONG"); err == nil {
		t.Fatal("expected wrong answer to fail")
	}
	// Tampered token must fail
	if _, _, err := mgr.VerifyAnswer(c2.ChallengeToken+"x", "WRONG"); err == nil {
		t.Fatal("expected tampered token to fail")
	}
}

func TestCaptchaSessionValidation(t *testing.T) {
	mgr := NewCaptchaManagerWithSecret("test-secret-key-for-captcha")
	sid := "abcd"
	exp := time.Now().Add(time.Hour)
	payload := "verified." + sid + "." + formatInt64(exp.Unix())
	token := payload + "." + mgr.signString(payload)

	gotExp, err := mgr.ValidateSessionToken(token)
	if err != nil {
		t.Fatalf("expected valid session token, got %v", err)
	}
	if gotExp.Unix() != exp.Unix() {
		t.Fatalf("expected exp %d, got %d", exp.Unix(), gotExp.Unix())
	}

	if _, err := mgr.ValidateSessionToken(token + "tamper"); err == nil {
		t.Fatal("expected tampered session token to be rejected")
	}
}

func formatInt64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
