package auth

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"registry3/internal/core"
)

// TestDigestAndPassword covers SHA-256 token hashing and Argon2id password
// verification, including wrong passwords and malformed hashes.
func TestDigestAndPassword(t *testing.T) {
	if got := digest("abc"); len(got) != 64 {
		t.Fatalf("digest length = %d", len(got))
	}
	hash := password("secret", "salt")
	if verify("secret", hash) != true {
		t.Fatal("valid password rejected")
	}
	if verify("wrong", hash) != false {
		t.Fatal("wrong password accepted")
	}
	if verify("secret", "broken") {
		t.Fatal("malformed hash accepted")
	}
}

// TestBcryptVerify checks verification of legacy bcrypt hashes.
func TestBcryptVerify(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if !verify("secret", string(hash)) {
		t.Fatal("bcrypt password rejected")
	}
	if verify("wrong", string(hash)) {
		t.Fatal("wrong bcrypt password accepted")
	}
}

// TestNewPass verifies password hashing and the 400 panic for short passwords.
func TestNewPass(t *testing.T) {
	t.Setenv("PASS_MIN", "4")
	hash := newPass("longenough")
	if !verify("longenough", hash) {
		t.Fatal("newPass hash does not verify")
	}
	defer func() {
		p, ok := recover().(core.Problem)
		if !ok || p.Code != 400 {
			t.Fatalf("short password panic = %#v", p)
		}
	}()
	newPass("abc")
}

// currentCode computes the TOTP code for secret at the current 30-second step.
func currentCode(secret string) string {
	k, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(time.Now().Unix()/30))
	h := hmac.New(sha1.New, k)
	h.Write(b)
	mac := h.Sum(nil)
	n := binary.BigEndian.Uint32(mac[mac[19]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}

// TestOTPStep checks acceptance of the current TOTP code and rejection of
// malformed codes and secrets.
func TestOTPStep(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	code := currentCode(secret)
	if step := otpStep(secret, code); step < 0 {
		t.Fatalf("valid code %q rejected", code)
	}
	for _, tc := range []struct{ secret, code string }{
		{secret, "123"},
		{secret, "abcdef"},
		{"bad", "123456"},
		{"", "123456"},
	} {
		if step := otpStep(tc.secret, tc.code); step != -1 {
			t.Errorf("otpStep(%q, %q)=%d, want -1", tc.secret, tc.code, step)
		}
	}
}

// TestThrottle checks LOGIN_LIMIT enforcement (429) and counter reset on success.
func TestThrottle(t *testing.T) {
	t.Setenv("LOGIN_LIMIT", "2")
	limiter.Lock()
	attempts = map[string]attempt{}
	limiter.Unlock()
	t.Cleanup(func() {
		limiter.Lock()
		attempts = map[string]attempt{}
		limiter.Unlock()
	})

	throttle("key", false)
	throttle("key", false)
	var p core.Problem
	func() {
		defer func() { p, _ = recover().(core.Problem) }()
		throttle("key", false)
	}()
	if p.Code != 429 {
		t.Fatalf("throttle panic = %#v, want 429", p)
	}
	throttle("key", true)
	throttle("key", false)
	throttle("key", false)
}

// TestDirectoryBindValidation checks rejection of non-LDAPS URLs, invalid
// login characters, and empty passwords.
func TestDirectoryBindValidation(t *testing.T) {
	t.Setenv("LDAP_URL", "ldap://example.test")
	if directoryBind("user", "pass") {
		t.Fatal("plain ldap URL accepted")
	}
	t.Setenv("LDAP_URL", "ldaps://example.test")
	if directoryBind("bad user", "pass") {
		t.Fatal("invalid login accepted")
	}
	if directoryBind("user", "") {
		t.Fatal("empty password accepted")
	}
}
