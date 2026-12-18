package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-ldap/ldap/v3"
	"github.com/lib/pq"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"

	"registry3/internal/config"
	"registry3/internal/core"
)

// digest returns the lowercase hex-encoded SHA-256 sum of s.
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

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

// Login handles POST /api/login. It enforces per-IP/login throttling and a
// global hash concurrency limit (429), verifies local or LDAP credentials and
// TOTP (returning {"challenge": true} when a second factor is required), then
// in a transaction locks the staff row, prevents TOTP replay via last_otp,
// upgrades legacy bcrypt hashes to Argon2id, creates a session, audits the
// login, and sets the HttpOnly SameSite=Strict sim3 cookie. Failed attempts
// are audited and panic with 401.
func Login(q *core.Req) {
	var a struct{ Login, Password, Code string }
	q.Body(&a)
	q.Login = strings.ToLower(strings.TrimSpace(a.Login))
	if len(q.Login) > 120 || len(a.Password) > 512 {
		core.Fail("Проверьте длину данных")
	}
	k := q.IP + "|" + q.Login
	throttle(k, false)
	select {
	case hashSlots <- struct{}{}:
		defer func() { <-hashSlots }()
	default:
		panic(core.Problem{Code: 429, Msg: "Сервис входа занят. Повторите позже."})
	}
	var hash, otp string
	var directory bool
	e := core.DB.QueryRow("SELECT pass,otp,directory FROM staff WHERE login=$1 AND enabled", q.Login).Scan(&hash, &otp, &directory)
	if e != nil && e != sql.ErrNoRows {
		core.Check(e)
	}
	valid := false
	if directory {
		valid = directoryBind(q.Login, a.Password)
	} else {
		valid = verify(a.Password, hash)
	}
	reject := func() {
		q.Audit("Вход отклонён", "")
		panic(core.Problem{Code: 401, Msg: "Проверьте логин, пароль и одноразовый код"})
	}
	if !valid || e != nil {
		reject()
	}
	if otp != "" && a.Code == "" {
		q.Send(core.M{"challenge": true})
		return
	}
	q.Begin()
	var lockLogin string
	e = q.Tx.QueryRow("SELECT login FROM staff WHERE login=$1 AND enabled AND pass=$2 AND otp=$3 AND directory=$4 FOR UPDATE", q.Login, hash, otp, directory).Scan(&lockLogin)
	if e != nil {
		q.Tx.Rollback()
		q.Tx = nil
		reject()
	}
	if otp != "" {
		step := otpStep(otp, a.Code)
		r, e := q.Tx.Exec("UPDATE staff SET last_otp=$1 WHERE login=$2 AND last_otp<$1", step, q.Login)
		core.Check(e)
		if n, _ := r.RowsAffected(); n == 0 {
			q.Tx.Rollback()
			q.Tx = nil
			reject()
		}
	}
	if strings.HasPrefix(hash, "$2") {
		_, e = q.Tx.Exec("UPDATE staff SET pass=$1 WHERE login=$2", password(a.Password, rand.Text()), q.Login)
		core.Check(e)
	}
	token := rand.Text()
	_, e = q.Tx.Exec("INSERT INTO sessions(token,login,ip) VALUES($1,$2,$3)", digest(token), q.Login, q.IP)
	core.Check(e)
	q.Audit("Вход", "")
	q.Commit()
	throttle(k, true)
	http.SetCookie(q.W, &http.Cookie{Name: "sim3", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	q.Send(core.M{"success": true})
}

const Live = "seen>now()-interval '30 min' AND created>now()-interval '12 hours'"

// Auth resolves the sim3 session cookie into q.Actor, updates sessions.seen
// for live sessions, and sets q.Min from PASS_MIN. Panics with 401
// ("Сеанс завершён") when the session is missing or expired.
func Auth(q *core.Req) {
	q.Min = config.Num("PASS_MIN", 12)
	e := core.DB.QueryRow("WITH s AS (UPDATE sessions SET seen=now() WHERE token=$1 AND "+Live+" RETURNING login) SELECT u.login,u.role,u.dept,r.rights,u.otp<>'' FROM s JOIN staff u USING(login) JOIN roles r ON r.name=u.role WHERE u.enabled", q.Token()).Scan(&q.Login, &q.Role, &q.Dept, pq.Array(&q.Rights), &q.OTP)
	if e == sql.ErrNoRows {
		panic(core.Problem{Code: 401, Msg: "Сеанс завершён"})
	}
	core.Check(e)
}

// Logout deletes the current session, writes an audit entry, expires the sim3
// cookie, and responds with an empty JSON object.
func Logout(q *core.Req) {
	_, e := core.DB.Exec("DELETE FROM sessions WHERE token=$1", q.Token())
	core.Check(e)
	q.Audit("Выход", "")
	http.SetCookie(q.W, &http.Cookie{Name: "sim3", MaxAge: -1, Path: "/", HttpOnly: true})
	q.Send(core.M{})
}

// OTP enables or disables TOTP for the current user after throttling and
// verifying the account password (or LDAP bind) and a valid TOTP code. Inside
// a transaction it performs an optimistic staff update, revokes all other
// sessions, and audits the change; concurrent modifications fail with 400.
func OTP(q *core.Req) {
	var a struct{ Code, Secret, Password string }
	q.Body(&a)
	throttle("otp:"+q.Login, false)
	var hash, otp string
	var directory bool
	core.Check(core.DB.QueryRow("SELECT pass,otp,directory FROM staff WHERE login=$1", q.Login).Scan(&hash, &otp, &directory))
	if directory {
		core.Require(directoryBind(q.Login, a.Password))
	} else {
		core.Require(verify(a.Password, hash))
	}
	if otp != "" {
		core.Require(otpStep(otp, a.Code) >= 0)
		a.Secret = ""
	} else if otpStep(a.Secret, a.Code) < 0 {
		core.Fail("Проверьте код приложения")
	}
	q.Begin()
	r, e := q.Tx.Exec("UPDATE staff SET otp=$1,last_otp=-1 WHERE login=$2 AND otp=$3 AND pass=$4 AND enabled", a.Secret, q.Login, otp, hash)
	core.Check(e)
	if n, _ := r.RowsAffected(); n != 1 {
		core.Fail("Настройки изменились. Обновите страницу.")
	}
	_, e = q.Tx.Exec("DELETE FROM sessions WHERE login=$1 AND token<>$2", q.Login, q.Token())
	core.Check(e)
	q.Audit("Настройка 2FA", fmt.Sprint(a.Secret != ""))
	q.Commit()
	q.Send(core.M{})
}

// Admin handles global-only (users right, no department scope) administration:
// GET admin returns users, roles, live sessions, and LDAP status; PUT roles,
// PUT users, and DELETE sessions apply role, account, or session mutations in
// a transaction with audit logging. Account edits serialize on an advisory
// lock, revoke active sessions, and refuse to remove the last enabled admin.
func Admin(q *core.Req, route string) {
	q.Global("users")
	if route == "GET admin" {
		q.Send(core.M{"users": core.Query("SELECT login,role,dept,enabled,directory,otp<>'' AS otp FROM staff ORDER BY login"), "roles": core.Query("SELECT name,rights FROM roles ORDER BY name"), "sessions": core.Query("SELECT left(token,20) as id,login,ip,created,seen,token=$1 AS self FROM sessions WHERE "+Live+" ORDER BY seen DESC", q.Token()), "ldap": strings.HasPrefix(os.Getenv("LDAP_URL"), "ldaps://")})
		return
	}
	var a struct {
		Name, Login, Password, Role, Dept, Id string
		Rights                                []string
		Enabled, Directory, Reset, Existing   bool
	}
	q.Body(&a)
	q.Begin()
	var e error
	switch route {
	case "PUT roles":
		a.Name = strings.TrimSpace(a.Name)
		core.Require(a.Name != "" && a.Name != "Администратор" && a.Name != q.Role)
		for _, x := range a.Rights {
			if !strings.Contains(" create edit icc import export archive audit catalog backup ", " "+x+" ") || strings.Contains(x, " ") {
				core.Fail("Неизвестное право")
			}
		}
		stmt := "INSERT INTO roles VALUES ($1,$2)"
		if a.Existing {
			stmt = "UPDATE roles SET rights=$2 WHERE name=$1"
		}
		result, err := q.Tx.Exec(stmt, a.Name, pq.Array(append([]string{}, a.Rights...)))
		core.Check(err)
		if count, _ := result.RowsAffected(); count != 1 {
			core.Fail("Роль уже недоступна")
		}
		_, e = q.Tx.Exec("DELETE FROM sessions WHERE login IN (SELECT login FROM staff WHERE role=$1)", a.Name)
		core.Check(e)
		q.Audit("Права роли", a.Name+" "+strings.Join(a.Rights, ", "))
	case "PUT users":
		n := strings.ToLower(strings.TrimSpace(a.Login))
		core.Require(n != "" && len(n) <= 120 && n != q.Login)
		if a.Directory && !strings.HasPrefix(os.Getenv("LDAP_URL"), "ldaps://") {
			core.Fail("LDAPS не настроен")
		}
		if a.Dept != "" && a.Role == "Администратор" {
			core.Fail("Администратору нужен доступ ко всем подразделениям")
		}
		_, e = q.Tx.Exec("SELECT pg_advisory_xact_lock(319127)")
		core.Check(e)
		var prev, pass string
		e = q.Tx.QueryRow("SELECT role||' / '||dept||' / '||enabled::text,pass FROM staff WHERE login=$1 FOR UPDATE", n).Scan(&prev, &pass)
		if e != nil && e != sql.ErrNoRows {
			core.Check(e)
		}
		if e == nil && !a.Existing {
			panic(core.Problem{Code: 409, Msg: "Логин уже занят. Для изменения выберите учётную запись в списке."})
		}
		if e == sql.ErrNoRows && a.Existing {
			core.Fail("Учётная запись уже недоступна")
		}
		if a.Directory {
			pass = ""
		} else if a.Password != "" || pass == "" {
			pass = newPass(a.Password)
		}
		_, e = q.Tx.Exec("INSERT INTO staff(login,pass,role,dept,enabled,directory) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(login) DO UPDATE SET pass=$2,role=$3,dept=$4,enabled=$5,directory=$6,otp=CASE WHEN $7 THEN '' ELSE staff.otp END", n, pass, a.Role, a.Dept, a.Enabled, a.Directory, a.Reset)
		core.Check(e)
		_, e = q.Tx.Exec("DELETE FROM sessions WHERE login=$1", n)
		core.Check(e)
		var active bool
		core.Check(q.Tx.QueryRow("SELECT EXISTS(SELECT FROM staff WHERE enabled AND role='Администратор')").Scan(&active))
		if !active {
			core.Fail("Нужен активный администратор")
		}
		q.Audit("Учётная запись", fmt.Sprintf("%s · %s → %s / %s / %t · LDAP %t · смена пароля %t · сброс 2FA %t", n, prev, a.Role, a.Dept, a.Enabled, a.Directory, a.Password != "", a.Reset))
	case "DELETE sessions":
		var login string
		e = q.Tx.QueryRow("DELETE FROM sessions WHERE left(token,20)=$1 RETURNING login", a.Id).Scan(&login)
		core.Check(e)
		q.Audit("Завершение сеанса", login)
	}
	q.Commit()
	q.Send(core.M{})
}

// ChangePassword changes the local password after throttling and verifying the
// current password and TOTP code. LDAP-managed accounts and unchanged
// passwords are rejected. In a transaction it updates the hash optimistically,
// revokes other sessions, and audits the change.
func ChangePassword(q *core.Req) {
	var input struct{ Current, Password, Code string }
	q.Body(&input)
	throttle("pass:"+q.Login, false)
	var hash, otp string
	core.Check(core.DB.QueryRow("SELECT pass,otp FROM staff WHERE login=$1", q.Login).Scan(&hash, &otp))
	if hash == "" {
		core.Fail("Доменный пароль меняется в каталоге организации")
	}
	core.Require(verify(input.Current, hash))
	if otp != "" {
		core.Require(otpStep(otp, input.Code) >= 0)
	}
	if input.Current == input.Password {
		core.Fail("Выберите другой пароль")
	}
	updated := newPass(input.Password)
	q.Begin()
	r, e := q.Tx.Exec("UPDATE staff SET pass=$1 WHERE login=$2 AND pass=$3 AND otp=$4", updated, q.Login, hash, otp)
	core.Check(e)
	n, _ := r.RowsAffected()
	core.Require(n == 1)
	_, e = q.Tx.Exec("DELETE FROM sessions WHERE login=$1 AND token<>$2", q.Login, q.Token())
	core.Check(e)
	q.Audit("Смена пароля", "")
	q.Commit()
	q.Send(core.M{})
}
