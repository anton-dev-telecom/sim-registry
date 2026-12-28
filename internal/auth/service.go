package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// errLoginRejected — внутренняя сигнальная ошибка отката транзакции входа при
// изменении учётной записи или повторном использовании TOTP-кода. После отката
// транзакции Login записывает «Вход отклонён» в аудит вне транзакции и возвращает 401.
var errLoginRejected = errors.New("auth: login rejected")

// Service реализует доменные операции аутентификации, управления паролем/2FA,
// сеансами и администрирования учётных записей и ролей.
// Методы Service не зависят от HTTP: принимают контекст, акторa и типизированные
// входные структуры, возвращают типизированные результаты и ошибки
// (core.Problem либо нормализованные через core.ToProblem ошибки БД).
type Service struct {
	DB *sql.DB
}

// db возвращает пул БД сервиса или общий core.DB, если поле DB не задано.
func (s Service) db() *sql.DB {
	if s.DB != nil {
		return s.DB
	}
	return core.DB
}

// LoginInput — параметры входа: логин, пароль, одноразовый TOTP-код и IP клиента.
type LoginInput struct {
	Login    string
	Password string
	Code     string
	IP       string
}

// LoginResult — результат входа: при Challenge == true требуется ввод TOTP-кода,
// иначе Token содержит сырой токен нового сеанса для установки cookie sim_session.
type LoginResult struct {
	Challenge bool
	Token     string
}

// PasswordInput — параметры смены пароля текущего пользователя.
type PasswordInput struct {
	Current  string
	Password string
	Code     string
}

// OTPInput — параметры включения (Secret + Code) или отключения (только Code)
// двухфакторной аутентификации текущего пользователя.
type OTPInput struct {
	Code     string
	Secret   string
	Password string
}

// RoleInput — параметры создания (Existing == false) или изменения роли.
type RoleInput struct {
	Name     string
	Rights   []string
	Existing bool
}

// UserInput — параметры создания (Existing == false) или изменения учётной записи.
type UserInput struct {
	Login     string
	Password  string
	Role      string
	Dept      string
	Enabled   bool
	Directory bool
	Reset     bool
	Existing  bool
}

// AdminUser — учётная запись сотрудника в административном обзоре.
type AdminUser struct {
	Login     string `json:"login"`
	Role      string `json:"role"`
	Dept      string `json:"dept"`
	Enabled   bool   `json:"enabled"`
	Directory bool   `json:"directory"`
	OTP       bool   `json:"otp"`
}

// AdminRole — роль и её права в административном обзоре.
type AdminRole struct {
	Name   string   `json:"name"`
	Rights []string `json:"rights"`
}

// AdminSession — активный сеанс в административном обзоре.
type AdminSession struct {
	ID      string    `json:"id"`
	Login   string    `json:"login"`
	IP      string    `json:"ip"`
	Created time.Time `json:"created"`
	Seen    time.Time `json:"seen"`
	Self    bool      `json:"self"`
}

// AdminOverview — пользователи, роли, активные сеансы и признак настроенного LDAPS.
type AdminOverview struct {
	Users    []AdminUser    `json:"users"`
	Roles    []AdminRole    `json:"roles"`
	Sessions []AdminSession `json:"sessions"`
	LDAP     bool           `json:"ldap"`
}

// Can сообщает, обладает ли актор указанным правом s или шаблоном "*".
func Can(actor core.Actor, s string) bool {
	for _, v := range actor.Rights {
		if v == "*" || v == s {
			return true
		}
	}
	return false
}

// RequireGlobal возвращает ошибку 403 «Нет доступа к этой операции», если актор
// ограничен подразделением (Dept != "") или не обладает правом s.
func RequireGlobal(actor core.Actor, s string) error {
	if actor.Dept != "" || !Can(actor, s) {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	return nil
}

// normalizeLogin обрезает пробелы по краям логина, приводит его к нижнему
// регистру и проверяет, что результат непустой и не длиннее 120 байт.
// Код и сообщение ошибки при ok == false определяет вызывающий метод:
// Login возвращает 400 «Проверьте длину данных», SaveUser — 403
// «Нет доступа к этой операции», CreateInitialAdmin — 400 «Проверьте логин».
func normalizeLogin(raw string) (string, bool) {
	login := strings.ToLower(strings.TrimSpace(raw))
	return login, login != "" && len(login) <= 120
}

// Login выполняет вход пользователя:
//   - нормализует логин и проверяет его непустое значение и длины полей (400);
//   - применяет throttle по IP+логину и ограничение параллельных хеширований (429);
//   - проверяет локальный пароль или LDAPS-bind и наличие включённой записи;
//   - при необходимости второго фактора возвращает LoginResult{Challenge: true};
//   - в транзакции блокирует строку staff, защищается от повтора TOTP (last_otp),
//     обновляет legacy bcrypt-хеш до Argon2id, создаёт сеанс и пишет аудит «Вход».
//
// При неверных данных, гонке изменения записи или повторе TOTP транзакция
// откатывается, событие «Вход отклонён» записывается в аудит вне транзакции,
// а вызывающему возвращается ошибка 401 «Проверьте логин, пароль и одноразовый код».
// Счётчик неудачных попыток сбрасывается только после успешной фиксации сеанса.
func (s Service) Login(ctx context.Context, in LoginInput) (LoginResult, error) {
	login, ok := normalizeLogin(in.Login)
	if !ok || len(in.Password) > 512 {
		return LoginResult{}, core.Problem{Code: 400, Msg: "Проверьте длину данных"}
	}
	actor := core.Actor{Login: login, IP: in.IP}
	key := in.IP + "|" + login
	if err := throttle(key, false); err != nil {
		return LoginResult{}, err
	}
	select {
	case hashSlots <- struct{}{}:
		defer func() { <-hashSlots }()
	default:
		return LoginResult{}, core.Problem{Code: 429, Msg: "Сервис входа занят. Повторите позже."}
	}
	var hash, otp string
	var directory bool
	err := s.db().QueryRowContext(ctx, "SELECT pass,otp,directory FROM staff WHERE login=$1 AND enabled", login).Scan(&hash, &otp, &directory)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return LoginResult{}, core.ToProblem(err)
	}
	valid := false
	if directory {
		valid = directoryBind(login, in.Password)
	} else {
		valid = verify(in.Password, hash)
	}
	if !valid || err != nil {
		return LoginResult{}, rejectLogin(ctx, s.db(), actor)
	}
	if otp != "" && in.Code == "" {
		return LoginResult{Challenge: true}, nil
	}
	token := rand.Text()
	err = core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		var lockLogin string
		if e := tx.QueryRowContext(ctx, "SELECT login FROM staff WHERE login=$1 AND enabled AND pass=$2 AND otp=$3 AND directory=$4 FOR UPDATE", login, hash, otp, directory).Scan(&lockLogin); e != nil {
			return errLoginRejected
		}
		if otp != "" {
			step := otpStep(otp, in.Code)
			r, e := tx.ExecContext(ctx, "UPDATE staff SET last_otp=$1 WHERE login=$2 AND last_otp<$1", step, login)
			if e != nil {
				return e
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return errLoginRejected
			}
		}
		if strings.HasPrefix(hash, "$2") {
			if _, e := tx.ExecContext(ctx, "UPDATE staff SET pass=$1 WHERE login=$2", password(in.Password, rand.Text()), login); e != nil {
				return e
			}
		}
		if _, e := tx.ExecContext(ctx, "INSERT INTO sessions(token,login,ip) VALUES($1,$2,$3)", HashToken(token), login, in.IP); e != nil {
			return e
		}
		return tx.Audit(ctx, "Вход", "")
	})
	if errors.Is(err, errLoginRejected) {
		return LoginResult{}, rejectLogin(ctx, s.db(), actor)
	}
	if err != nil {
		return LoginResult{}, err
	}
	if err := throttle(key, true); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: token}, nil
}

// rejectLogin фиксирует в аудите отклонённую попытку входа и возвращает 401.
// Если запись в аудит завершилась ошибкой БД, возвращается нормализованная
// через core.ToProblem ошибка БД.
func rejectLogin(ctx context.Context, db *sql.DB, actor core.Actor) error {
	if err := core.WriteAudit(ctx, db, actor, "Вход отклонён", ""); err != nil {
		return core.ToProblem(err)
	}
	return core.Problem{Code: 401, Msg: "Проверьте логин, пароль и одноразовый код"}
}

// Logout удаляет сеанс по SHA-256 хешу токена token и записывает событие
// «Выход» в аудит в одной транзакции core.InTx.
func (s Service) Logout(ctx context.Context, actor core.Actor, token string) error {
	return core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token=$1", token); err != nil {
			return err
		}
		return tx.Audit(ctx, "Выход", "")
	})
}

// ChangePassword меняет локальный пароль текущего пользователя после проверки
// throttle, текущего пароля и TOTP-кода (при включённой 2FA). Для доменных
// учётных записей (пустой хеш) и при совпадении нового пароля с текущим возвращает 400.
// В транзакции обновляет хеш с проверкой конкурентных изменений, отзывает все
// прочие сеансы (кроме token) и записывает аудит «Смена пароля».
func (s Service) ChangePassword(ctx context.Context, actor core.Actor, token string, in PasswordInput) error {
	if err := throttle("pass:"+actor.Login, false); err != nil {
		return err
	}
	var hash, otp string
	if err := s.db().QueryRowContext(ctx, "SELECT pass,otp FROM staff WHERE login=$1", actor.Login).Scan(&hash, &otp); err != nil {
		return core.ToProblem(err)
	}
	if hash == "" {
		return core.Problem{Code: 400, Msg: "Доменный пароль меняется в каталоге организации"}
	}
	if !verify(in.Current, hash) {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	if otp != "" && otpStep(otp, in.Code) < 0 {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	if in.Current == in.Password {
		return core.Problem{Code: 400, Msg: "Выберите другой пароль"}
	}
	updated, err := newPass(in.Password)
	if err != nil {
		return err
	}
	return core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		r, err := tx.ExecContext(ctx, "UPDATE staff SET pass=$1 WHERE login=$2 AND pass=$3 AND otp=$4", updated, actor.Login, hash, otp)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE login=$1 AND token<>$2", actor.Login, token); err != nil {
			return err
		}
		return tx.Audit(ctx, "Смена пароля", "")
	})
}

// UpdateOTP включает или отключает TOTP для текущего пользователя после проверки
// throttle, пароля (или LDAPS-bind) и кода приложения. При включённой 2FA верный
// код отключает её; при выключенной — проверяет секрет и код и сохраняет секрет.
// В транзакции выполняет оптимистичное обновление staff, отзывает прочие сеансы
// (кроме token) и записывает аудит «Настройка 2FA».
func (s Service) UpdateOTP(ctx context.Context, actor core.Actor, token string, in OTPInput) error {
	if err := throttle("otp:"+actor.Login, false); err != nil {
		return err
	}
	var hash, otp string
	var directory bool
	if err := s.db().QueryRowContext(ctx, "SELECT pass,otp,directory FROM staff WHERE login=$1", actor.Login).Scan(&hash, &otp, &directory); err != nil {
		return core.ToProblem(err)
	}
	if directory {
		if !directoryBind(actor.Login, in.Password) {
			return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
		}
	} else if !verify(in.Password, hash) {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	secret := in.Secret
	if otp != "" {
		if otpStep(otp, in.Code) < 0 {
			return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
		}
		secret = ""
	} else if otpStep(secret, in.Code) < 0 {
		return core.Problem{Code: 400, Msg: "Проверьте код приложения"}
	}
	return core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		r, err := tx.ExecContext(ctx, "UPDATE staff SET otp=$1,last_otp=-1 WHERE login=$2 AND otp=$3 AND pass=$4 AND enabled", secret, actor.Login, otp, hash)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return core.Problem{Code: 400, Msg: "Настройки изменились. Обновите страницу."}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE login=$1 AND token<>$2", actor.Login, token); err != nil {
			return err
		}
		return tx.Audit(ctx, "Настройка 2FA", fmt.Sprint(secret != ""))
	})
}

// AdminOverview возвращает списки пользователей, ролей и активных сеансов,
// а также признак настроенного LDAPS. Требует глобального права "users".
func (s Service) AdminOverview(ctx context.Context, actor core.Actor, token string) (AdminOverview, error) {
	if err := RequireGlobal(actor, "users"); err != nil {
		return AdminOverview{}, err
	}
	out := AdminOverview{
		Users:    []AdminUser{},
		Roles:    []AdminRole{},
		Sessions: []AdminSession{},
		LDAP:     strings.HasPrefix(os.Getenv("LDAP_URL"), "ldaps://"),
	}
	err := selectRows(ctx, s.db(), "SELECT login,role,dept,enabled,directory,otp<>'' AS otp FROM staff ORDER BY login", nil, func(rows *sql.Rows) error {
		var u AdminUser
		if err := rows.Scan(&u.Login, &u.Role, &u.Dept, &u.Enabled, &u.Directory, &u.OTP); err != nil {
			return err
		}
		out.Users = append(out.Users, u)
		return nil
	})
	if err != nil {
		return AdminOverview{}, core.ToProblem(err)
	}
	err = selectRows(ctx, s.db(), "SELECT name,rights FROM roles ORDER BY name", nil, func(rows *sql.Rows) error {
		var r AdminRole
		if err := rows.Scan(&r.Name, pq.Array(&r.Rights)); err != nil {
			return err
		}
		out.Roles = append(out.Roles, r)
		return nil
	})
	if err != nil {
		return AdminOverview{}, core.ToProblem(err)
	}
	err = selectRows(ctx, s.db(), "SELECT left(token,20) as id,login,ip,created,seen,token=$1 AS self FROM sessions WHERE "+Live+" ORDER BY seen DESC", []any{token}, func(rows *sql.Rows) error {
		var s AdminSession
		if err := rows.Scan(&s.ID, &s.Login, &s.IP, &s.Created, &s.Seen, &s.Self); err != nil {
			return err
		}
		out.Sessions = append(out.Sessions, s)
		return nil
	})
	if err != nil {
		return AdminOverview{}, core.ToProblem(err)
	}
	return out, nil
}

// SaveRole создаёт новую роль или обновляет права существующей (Existing == true).
// Запрещает изменение роли «Администратор» и собственной роли актора (403),
// проверяет допустимость прав (400). В транзакции сохраняет роль, отзывает сеансы
// всех сотрудников с этой ролью и записывает аудит «Права роли».
func (s Service) SaveRole(ctx context.Context, actor core.Actor, in RoleInput) error {
	if err := RequireGlobal(actor, "users"); err != nil {
		return err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || name == "Администратор" || name == actor.Role {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	for _, x := range in.Rights {
		if !strings.Contains(" create edit icc import export archive audit catalog backup ", " "+x+" ") || strings.Contains(x, " ") {
			return core.Problem{Code: 400, Msg: "Неизвестное право"}
		}
	}
	return core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		stmt := "INSERT INTO roles VALUES ($1,$2)"
		if in.Existing {
			stmt = "UPDATE roles SET rights=$2 WHERE name=$1"
		}
		result, err := tx.ExecContext(ctx, stmt, name, pq.Array(append([]string{}, in.Rights...)))
		if err != nil {
			return err
		}
		if count, _ := result.RowsAffected(); count != 1 {
			return core.Problem{Code: 400, Msg: "Роль уже недоступна"}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE login IN (SELECT login FROM staff WHERE role=$1)", name); err != nil {
			return err
		}
		return tx.Audit(ctx, "Права роли", name+" "+strings.Join(in.Rights, ", "))
	})
}

// SaveUser создаёт или изменяет учётную запись сотрудника. Требует глобального
// права "users", запрещает редактировать собственную учётную запись, проверяет
// настройку LDAPS и запрет подразделения для «Администратора». В транзакции
// сериализует изменения advisory-блокировкой, при необходимости хеширует новый
// пароль, сохраняет запись, отзывает её сеансы, проверяет наличие активного
// администратора и записывает аудит «Учётная запись».
func (s Service) SaveUser(ctx context.Context, actor core.Actor, in UserInput) error {
	if err := RequireGlobal(actor, "users"); err != nil {
		return err
	}
	login, ok := normalizeLogin(in.Login)
	if !ok || login == actor.Login {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	if in.Directory && !strings.HasPrefix(os.Getenv("LDAP_URL"), "ldaps://") {
		return core.Problem{Code: 400, Msg: "LDAPS не настроен"}
	}
	if in.Dept != "" && in.Role == "Администратор" {
		return core.Problem{Code: 400, Msg: "Администратору нужен доступ ко всем подразделениям"}
	}
	return core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(319127)"); err != nil {
			return err
		}
		var prev, pass string
		err := tx.QueryRowContext(ctx, "SELECT role||' / '||dept||' / '||enabled::text,pass FROM staff WHERE login=$1 FOR UPDATE", login).Scan(&prev, &pass)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && !in.Existing {
			return core.Problem{Code: 409, Msg: "Логин уже занят. Для изменения выберите учётную запись в списке."}
		}
		if errors.Is(err, sql.ErrNoRows) && in.Existing {
			return core.Problem{Code: 400, Msg: "Учётная запись уже недоступна"}
		}
		if in.Directory {
			pass = ""
		} else if in.Password != "" || pass == "" {
			hashed, err := newPass(in.Password)
			if err != nil {
				return err
			}
			pass = hashed
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO staff(login,pass,role,dept,enabled,directory) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(login) DO UPDATE SET pass=$2,role=$3,dept=$4,enabled=$5,directory=$6,otp=CASE WHEN $7 THEN '' ELSE staff.otp END", login, pass, in.Role, in.Dept, in.Enabled, in.Directory, in.Reset); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE login=$1", login); err != nil {
			return err
		}
		var active bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM staff WHERE enabled AND role='Администратор')").Scan(&active); err != nil {
			return err
		}
		if !active {
			return core.Problem{Code: 400, Msg: "Нужен активный администратор"}
		}
		detail := fmt.Sprintf("%s · %s → %s / %s / %t · LDAP %t · смена пароля %t · сброс 2FA %t", login, prev, in.Role, in.Dept, in.Enabled, in.Directory, in.Password != "", in.Reset)
		return tx.Audit(ctx, "Учётная запись", detail)
	})
}

// RevokeSession завершает активный сеанс по первым 20 символам хеша токена
// (sessionID) в транзакции с записью аудита «Завершение сеанса».
// Требует глобального права "users".
func (s Service) RevokeSession(ctx context.Context, actor core.Actor, sessionID string) error {
	if err := RequireGlobal(actor, "users"); err != nil {
		return err
	}
	return core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		var login string
		if err := tx.QueryRowContext(ctx, "DELETE FROM sessions WHERE left(token,20)=$1 RETURNING login", sessionID).Scan(&login); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return core.Problem{Code: 400, Msg: "Сеанс не найден"}
			}
			return core.ToProblem(err)
		}
		return tx.Audit(ctx, "Завершение сеанса", login)
	})
}

// selectRows выполняет запрос через q и вызывает scan для каждой строки результата,
// закрывая набор строк после обхода.
func selectRows(ctx context.Context, q core.Querier, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
