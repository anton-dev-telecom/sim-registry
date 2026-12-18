package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-ldap/ldap/v3"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"

	"registry3/internal/config"
	"registry3/internal/core"
)

// password derives an Argon2id hash of s with the given salt, formatted as
// "a2$<salt>$<base64>".
func password(s, salt string) string {
	return "a2$" + salt + "$" + base64.RawStdEncoding.EncodeToString(argon2.IDKey([]byte(s), []byte(salt), 3, 64*1024, 2, 32))
}

// newPass validates password policy (at least PASS_MIN runes, default 12, and
// at most 256 bytes), panicking with a 400 Problem on violation, and returns
// a freshly salted Argon2id hash.
func newPass(s string) string {
	if len([]rune(s)) < config.Num("PASS_MIN", 12) || len(s) > 256 {
		core.Fail(fmt.Sprintf("Пароль от %d символов до 256 байт", config.Num("PASS_MIN", 12)))
	}
	return password(s, rand.Text())
}

// Bootstrap creates the initial "admin" account with role "Администратор" when
// the staff table is empty. It requires INIT_PASSWORD (panics with 400 if
// empty), logs a reminder to unset it, and does nothing when staff exist.
func Bootstrap() {
	var exists bool
	core.Check(core.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM staff)").Scan(&exists))
	if exists {
		return
	}
	p := os.Getenv("INIT_PASSWORD")
	if p == "" {
		core.Fail("Задайте INIT_PASSWORD для первого запуска")
	}
	_, e := core.DB.Exec("INSERT INTO staff(login,pass,role) VALUES('admin',$1,'Администратор')", newPass(p))
	core.Check(e)
	log.Print("Создан admin. Удалите INIT_PASSWORD из настроек.")
}

// verify checks pass against a stored hash in constant time. Legacy bcrypt
// ("$2...") and Argon2id ("a2$...") hashes are supported; malformed hashes
// return false.
func verify(pass, hash string) bool {
	if strings.HasPrefix(hash, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)) == nil
	}
	a := strings.Split(hash, "$")
	if len(a) != 3 {
		a = []string{"", "dummy", ""}
	}
	return subtle.ConstantTimeCompare([]byte(hash), []byte(password(pass, a[1]))) == 1
}

// otpStep validates a 6-digit TOTP code against a base32 secret (20-byte key)
// across the current and adjacent 30-second windows (±1 step) and returns the
// matching Unix time step, or -1 when the code or secret is invalid.
func otpStep(secret, code string) int64 {
	if len(code) != 6 {
		return -1
	}
	k, e := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if e != nil || len(k) != 20 {
		return -1
	}
	for _, d := range []int64{0, -1, 1} {
		t := time.Now().Unix()/30 + d
		b := make([]byte, 8)
		binary.BigEndian.PutUint64(b, uint64(t))
		h := hmac.New(sha1.New, k)
		h.Write(b)
		mac := h.Sum(nil)
		n := binary.BigEndian.Uint32(mac[mac[19]&15:]) & 0x7fffffff
		if hmac.Equal([]byte(fmt.Sprintf("%06d", n%1000000)), []byte(code)) {
			return t
		}
	}
	return -1
}

// directoryBind authenticates login n with password p against LDAP_URL over
// LDAPS using n+LDAP_SUFFIX. Plain ldap:// URLs, empty passwords, logins with
// characters outside [a-z0-9._-], and bind errors return false.
func directoryBind(n, p string) bool {
	u := os.Getenv("LDAP_URL")
	if !strings.HasPrefix(u, "ldaps://") || p == "" || !regexp.MustCompile("^[a-z0-9._-]+$").MatchString(n) {
		return false
	}
	c, e := ldap.DialURL(u)
	if e != nil {
		return false
	}
	defer func() { _ = c.Close() }()
	c.SetTimeout(8 * time.Second)
	return c.Bind(n+os.Getenv("LDAP_SUFFIX"), p) == nil
}

type attempt struct {
	until time.Time
	n     int
}

var attempts = map[string]attempt{}
var limiter sync.Mutex
var hashSlots = make(chan struct{}, 4)

// throttle records a failed attempt for key k or clears its counter when ok
// is true. Failed attempts expire after 10 minutes; exceeding LOGIN_LIMIT
// (default 8) panics with a 429 Problem. Safe for concurrent use.
func throttle(k string, ok bool) {
	limiter.Lock()
	defer limiter.Unlock()
	if ok {
		delete(attempts, k)
		return
	}
	now := time.Now()
	for s, a := range attempts {
		if now.After(a.until) {
			delete(attempts, s)
		}
	}
	a := attempts[k]
	if a.n >= config.Num("LOGIN_LIMIT", 8) {
		panic(core.Problem{Code: 429, Msg: "Слишком много попыток. Повторите через 10 минут."})
	}
	if a.n == 0 {
		a.until = now.Add(10 * time.Minute)
	}
	a.n++
	attempts[k] = a
}
