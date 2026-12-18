package main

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
)

type Actor struct {
	Login, Role, Dept, IP string
	Rights                []string
	OTP                   bool
	Min                   int
}

func (q *Req) can(s string) bool {
	for _, v := range q.Rights {
		if v == "*" || v == s {
			return true
		}
	}
	return false
}
func (q *Req) global(s string) { require(q.Dept == "" && q.can(s)) }
func digest(s string) string   { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func password(s, salt string) string {
	return "a2$" + salt + "$" + base64.RawStdEncoding.EncodeToString(argon2.IDKey([]byte(s), []byte(salt), 3, 64*1024, 2, 32))
}
func newPass(s string) string {
	if len([]rune(s)) < num("PASS_MIN", 12) || len(s) > 256 {
		fail(fmt.Sprintf("Пароль от %d символов до 256 байт", num("PASS_MIN", 12)))
	}
	return password(s, rand.Text())
}
func bootstrap() {
	var exists bool
	check(db.QueryRow("SELECT EXISTS(SELECT 1 FROM staff)").Scan(&exists))
	if exists {
		return
	}
	p := os.Getenv("INIT_PASSWORD")
	if p == "" {
		fail("Задайте INIT_PASSWORD для первого запуска")
	}
	_, e := db.Exec("INSERT INTO staff(login,pass,role) VALUES('admin',$1,'Администратор')", newPass(p))
	check(e)
	log.Print("Создан admin. Удалите INIT_PASSWORD из настроек.")
}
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
	if a.n >= num("LOGIN_LIMIT", 8) {
		panic(problem{429, "Слишком много попыток. Повторите через 10 минут."})
	}
	if a.n == 0 {
		a.until = now.Add(10 * time.Minute)
	}
	a.n++
	attempts[k] = a
}
func (q *Req) login() {
	var a struct{ Login, Password, Code string }
	q.body(&a)
	q.Login = strings.ToLower(strings.TrimSpace(a.Login))
	if len(q.Login) > 120 || len(a.Password) > 512 {
		fail("Проверьте длину данных")
	}
	k := q.IP + "|" + q.Login
	throttle(k, false)
	select {
	case hashSlots <- struct{}{}:
		defer func() { <-hashSlots }()
	default:
		panic(problem{429, "Сервис входа занят. Повторите позже."})
	}
	var hash, otp string
	var directory bool
	e := db.QueryRow("SELECT pass,otp,directory FROM staff WHERE login=$1 AND enabled", q.Login).Scan(&hash, &otp, &directory)
	if e != nil && e != sql.ErrNoRows {
		check(e)
	}
	valid := false
	if directory {
		valid = directoryBind(q.Login, a.Password)
	} else {
		valid = verify(a.Password, hash)
	}
	reject := func() {
		q.audit("Вход отклонён", "")
		panic(problem{401, "Проверьте логин, пароль и одноразовый код"})
	}
	if !valid || e != nil {
		reject()
	}
	if otp != "" && a.Code == "" {
		q.send(M{"challenge": true})
		return
	}
	q.begin()
	var lockLogin string
	e = q.tx.QueryRow("SELECT login FROM staff WHERE login=$1 AND enabled AND pass=$2 AND otp=$3 AND directory=$4 FOR UPDATE", q.Login, hash, otp, directory).Scan(&lockLogin)
	if e != nil {
		q.tx.Rollback()
		q.tx = nil
		reject()
	}
	if otp != "" {
		step := otpStep(otp, a.Code)
		r, e := q.tx.Exec("UPDATE staff SET last_otp=$1 WHERE login=$2 AND last_otp<$1", step, q.Login)
		check(e)
		if n, _ := r.RowsAffected(); n == 0 {
			q.tx.Rollback()
			q.tx = nil
			reject()
		}
	}
	if strings.HasPrefix(hash, "$2") {
		_, e = q.tx.Exec("UPDATE staff SET pass=$1 WHERE login=$2", password(a.Password, rand.Text()), q.Login)
		check(e)
	}
	token := rand.Text()
	_, e = q.tx.Exec("INSERT INTO sessions(token,login,ip) VALUES($1,$2,$3)", digest(token), q.Login, q.IP)
	check(e)
	q.audit("Вход", "")
	q.commit()
	throttle(k, true)
	http.SetCookie(q.w, &http.Cookie{Name: "sim3", Value: token, Path: "/", HttpOnly: true, Secure: q.r.TLS != nil || strings.HasPrefix(os.Getenv("PUBLIC_URL"), "https://"), SameSite: http.SameSiteStrictMode})
	q.send(M{"success": true})
}
func (q *Req) token() string {
	c, e := q.r.Cookie("sim3")
	if e != nil {
		return ""
	}
	return digest(c.Value)
}

const live = "seen>now()-interval '30 min' AND created>now()-interval '12 hours'"

func (q *Req) auth() {
	q.Min = num("PASS_MIN", 12)
	e := db.QueryRow("WITH s AS (UPDATE sessions SET seen=now() WHERE token=$1 AND "+live+" RETURNING login) SELECT u.login,u.role,u.dept,r.rights,u.otp<>'' FROM s JOIN staff u USING(login) JOIN roles r ON r.name=u.role WHERE u.enabled", q.token()).Scan(&q.Login, &q.Role, &q.Dept, pq.Array(&q.Rights), &q.OTP)
	if e == sql.ErrNoRows {
		panic(problem{401, "Сеанс завершён"})
	}
	check(e)
}
func (q *Req) logout() {
	_, e := db.Exec("DELETE FROM sessions WHERE token=$1", q.token())
	check(e)
	q.audit("Выход", "")
	http.SetCookie(q.w, &http.Cookie{Name: "sim3", MaxAge: -1, Path: "/", HttpOnly: true})
	q.send(M{})
}
func (q *Req) otp() {
	var a struct{ Code, Secret, Password string }
	q.body(&a)
	throttle("otp:"+q.Login, false)
	var hash, otp string
	var directory bool
	check(db.QueryRow("SELECT pass,otp,directory FROM staff WHERE login=$1", q.Login).Scan(&hash, &otp, &directory))
	if directory {
		require(directoryBind(q.Login, a.Password))
	} else {
		require(verify(a.Password, hash))
	}
	if otp != "" {
		require(otpStep(otp, a.Code) >= 0)
		a.Secret = ""
	} else if otpStep(a.Secret, a.Code) < 0 {
		fail("Проверьте код приложения")
	}
	q.begin()
	r, e := q.tx.Exec("UPDATE staff SET otp=$1,last_otp=-1 WHERE login=$2 AND otp=$3 AND pass=$4 AND enabled", a.Secret, q.Login, otp, hash)
	check(e)
	if n, _ := r.RowsAffected(); n != 1 {
		fail("Настройки изменились. Обновите страницу.")
	}
	_, e = q.tx.Exec("DELETE FROM sessions WHERE login=$1 AND token<>$2", q.Login, q.token())
	check(e)
	q.audit("Настройка 2FA", fmt.Sprint(a.Secret != ""))
	q.commit()
	q.send(M{})
}
func (q *Req) admin(route string) {
	q.global("users")
	if route == "GET admin" {
		q.send(M{"users": query("SELECT login,role,dept,enabled,directory,otp<>'' AS otp FROM staff ORDER BY login"), "roles": query("SELECT name,rights FROM roles ORDER BY name"), "sessions": query("SELECT left(token,20) as id,login,ip,created,seen,token=$1 AS self FROM sessions WHERE "+live+" ORDER BY seen DESC", q.token()), "ldap": strings.HasPrefix(os.Getenv("LDAP_URL"), "ldaps://")})
		return
	}
	var a struct {
		Name, Login, Password, Role, Dept, Id string
		Rights                                []string
		Enabled, Directory, Reset, Existing   bool
	}
	q.body(&a)
	q.begin()
	var e error
	switch route {
	case "PUT roles":
		a.Name = strings.TrimSpace(a.Name)
		require(a.Name != "" && a.Name != "Администратор" && a.Name != q.Role)
		for _, x := range a.Rights {
			if !strings.Contains(" create edit icc import export archive audit catalog backup ", " "+x+" ") || strings.Contains(x, " ") {
				fail("Неизвестное право")
			}
		}
		stmt := "INSERT INTO roles VALUES ($1,$2)"
		if a.Existing {
			stmt = "UPDATE roles SET rights=$2 WHERE name=$1"
		}
		result, err := q.tx.Exec(stmt, a.Name, pq.Array(append([]string{}, a.Rights...)))
		check(err)
		if count, _ := result.RowsAffected(); count != 1 {
			fail("Роль уже недоступна")
		}
		_, e = q.tx.Exec("DELETE FROM sessions WHERE login IN (SELECT login FROM staff WHERE role=$1)", a.Name)
		check(e)
		q.audit("Права роли", a.Name+" "+strings.Join(a.Rights, ", "))
	case "PUT users":
		n := strings.ToLower(strings.TrimSpace(a.Login))
		require(n != "" && len(n) <= 120 && n != q.Login)
		if a.Directory && !strings.HasPrefix(os.Getenv("LDAP_URL"), "ldaps://") {
			fail("LDAPS не настроен")
		}
		if a.Dept != "" && a.Role == "Администратор" {
			fail("Администратору нужен доступ ко всем подразделениям")
		}
		_, e = q.tx.Exec("SELECT pg_advisory_xact_lock(319127)")
		check(e)
		var prev, pass string
		e = q.tx.QueryRow("SELECT role||' / '||dept||' / '||enabled::text,pass FROM staff WHERE login=$1 FOR UPDATE", n).Scan(&prev, &pass)
		if e != nil && e != sql.ErrNoRows {
			check(e)
		}
		if e == nil && !a.Existing {
			panic(problem{409, "Логин уже занят. Для изменения выберите учётную запись в списке."})
		}
		if e == sql.ErrNoRows && a.Existing {
			fail("Учётная запись уже недоступна")
		}
		if a.Directory {
			pass = ""
		} else if a.Password != "" || pass == "" {
			pass = newPass(a.Password)
		}
		_, e = q.tx.Exec("INSERT INTO staff(login,pass,role,dept,enabled,directory) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(login) DO UPDATE SET pass=$2,role=$3,dept=$4,enabled=$5,directory=$6,otp=CASE WHEN $7 THEN '' ELSE staff.otp END", n, pass, a.Role, a.Dept, a.Enabled, a.Directory, a.Reset)
		check(e)
		_, e = q.tx.Exec("DELETE FROM sessions WHERE login=$1", n)
		check(e)
		var active bool
		check(q.tx.QueryRow("SELECT EXISTS(SELECT FROM staff WHERE enabled AND role='Администратор')").Scan(&active))
		if !active {
			fail("Нужен активный администратор")
		}
		q.audit("Учётная запись", fmt.Sprintf("%s · %s → %s / %s / %t · LDAP %t · смена пароля %t · сброс 2FA %t", n, prev, a.Role, a.Dept, a.Enabled, a.Directory, a.Password != "", a.Reset))
	case "DELETE sessions":
		var login string
		e = q.tx.QueryRow("DELETE FROM sessions WHERE left(token,20)=$1 RETURNING login", a.Id).Scan(&login)
		check(e)
		q.audit("Завершение сеанса", login)
	}
	q.commit()
	q.send(M{})
}

func (q *Req) changePassword() {
	var input struct{ Current, Password, Code string }
	q.body(&input)
	throttle("pass:"+q.Login, false)
	var hash, otp string
	check(db.QueryRow("SELECT pass,otp FROM staff WHERE login=$1", q.Login).Scan(&hash, &otp))
	if hash == "" {
		fail("Доменный пароль меняется в каталоге организации")
	}
	require(verify(input.Current, hash))
	if otp != "" {
		require(otpStep(otp, input.Code) >= 0)
	}
	if input.Current == input.Password {
		fail("Выберите другой пароль")
	}
	updated := newPass(input.Password)
	q.begin()
	r, e := q.tx.Exec("UPDATE staff SET pass=$1 WHERE login=$2 AND pass=$3 AND otp=$4", updated, q.Login, hash, otp)
	check(e)
	n, _ := r.RowsAffected()
	require(n == 1)
	_, e = q.tx.Exec("DELETE FROM sessions WHERE login=$1 AND token<>$2", q.Login, q.token())
	check(e)
	q.audit("Смена пароля", "")
	q.commit()
	q.send(M{})
}
