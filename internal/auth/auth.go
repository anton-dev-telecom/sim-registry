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

	"github.com/anton-dev-telecom/sim-registry/internal/config"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// password derives an Argon2id hash of s with the given salt, formatted as
// "a2$<salt>$<base64>".
func password(s, salt string) string {
	return "a2$" + salt + "$" + base64.RawStdEncoding.EncodeToString(argon2.IDKey([]byte(s), []byte(salt), 3, 64*1024, 2, 32))
}

// newPass проверяет политику пароля (не короче PASS_MIN рун, по умолчанию 12,
// и не длиннее 256 байт), возвращая core.Problem{Code: 400} при нарушении, и
// создаёт новый хеш Argon2id с индивидуальной солью.
func newPass(s string) (string, error) {
	minLen := config.Num("PASS_MIN", 12)
	if len([]rune(s)) < minLen || len(s) > 256 {
		return "", core.Problem{Code: 400, Msg: fmt.Sprintf("Пароль от %d символов до 256 байт", minLen)}
	}
	return password(s, rand.Text()), nil
}

// Bootstrap создаёт начальную учётную запись «admin» с ролью «Администратор»,
// если таблица staff пуста. Требует INIT_PASSWORD (паникует через core.Fail при
// пустом значении), пишет напоминание удалить его из настроек и ничего не делает,
// когда сотрудники уже есть. Используется только командой CLI init и не
// вызывается при старте сервера.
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
	hash, e := newPass(p)
	core.Check(e)
	_, e = core.DB.Exec("INSERT INTO staff(login,pass,role) VALUES('admin',$1,'Администратор')", hash)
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

// throttle записывает неудачную попытку для ключа k или сбрасывает счётчик при
// ok == true. Неудачные попытки истекают через 10 минут; при превышении
// LOGIN_LIMIT (по умолчанию 8) возвращает core.Problem{Code: 429} без изменения
// счётчика. Безопасна для параллельного вызова.
func throttle(k string, ok bool) error {
	limiter.Lock()
	defer limiter.Unlock()
	if ok {
		delete(attempts, k)
		return nil
	}
	now := time.Now()
	for s, a := range attempts {
		if now.After(a.until) {
			delete(attempts, s)
		}
	}
	a := attempts[k]
	if a.n >= config.Num("LOGIN_LIMIT", 8) {
		return core.Problem{Code: 429, Msg: "Слишком много попыток. Повторите через 10 минут."}
	}
	if a.n == 0 {
		a.until = now.Add(10 * time.Minute)
	}
	a.n++
	attempts[k] = a
	return nil
}
