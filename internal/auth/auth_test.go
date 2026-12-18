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
)

// TestPasswordAndVerify covers Argon2id password hashing and verification,
// including wrong passwords and malformed hashes.
func TestPasswordAndVerify(t *testing.T) {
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

// TestNewPass проверяет хеширование пароля и возврат 400 Problem для короткого
// пароля без паники.
func TestNewPass(t *testing.T) {
	t.Setenv("PASS_MIN", "4")
	hash, err := newPass("longenough")
	if err != nil {
		t.Fatalf("newPass(longenough) error = %v", err)
	}
	if !verify("longenough", hash) {
		t.Fatal("newPass hash does not verify")
	}
	if _, err := newPass("abc"); err == nil {
		t.Fatal("short password accepted")
	} else {
		assertProblem(t, err, 400, "Пароль от 4 символов до 256 байт")
	}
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

// TestThrottle проверяет ограничение LOGIN_LIMIT (429), возврат ошибки вместо
// паники и сброс счётчика после успешной попытки.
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

	if err := throttle("key", false); err != nil {
		t.Fatalf("first throttle error = %v", err)
	}
	if err := throttle("key", false); err != nil {
		t.Fatalf("second throttle error = %v", err)
	}
	assertProblem(t, throttle("key", false), 429, "Слишком много попыток. Повторите через 10 минут.")
	if err := throttle("key", true); err != nil {
		t.Fatalf("reset throttle error = %v", err)
	}
	if err := throttle("key", false); err != nil {
		t.Fatalf("throttle after reset error = %v", err)
	}
	if err := throttle("key", false); err != nil {
		t.Fatalf("second throttle after reset error = %v", err)
	}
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
