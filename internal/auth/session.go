package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"github.com/lib/pq"

	"registry3/internal/config"
	"registry3/internal/core"
)

const (
	// CookieName — имя HttpOnly cookie с сырым токеном сеанса.
	CookieName = "sim3"

	// Live — SQL-условие активности сеанса: последняя активность не старше
	// 30 минут и время создания не старше 12 часов.
	Live = "seen>now()-interval '30 min' AND created>now()-interval '12 hours'"

	// sessionQuery продлевает активный сеанс и выбирает данные включённого
	// сотрудника вместе с правами его роли.
	sessionQuery = "WITH s AS (UPDATE sessions SET seen=now() WHERE token=$1 AND " + Live + " RETURNING login) " +
		"SELECT u.login,u.role,u.dept,r.rights,u.otp<>'' FROM s JOIN staff u USING(login) JOIN roles r ON r.name=u.role WHERE u.enabled"
)

// rowScanner сканирует одну строку результата SQL-запроса; реализуется *sql.Row.
type rowScanner interface {
	Scan(dest ...any) error
}

// queryRowFunc выполняет SQL-запрос, возвращающий одну строку; сигнатура
// совместима с (*sql.DB).QueryRowContext и позволяет использовать заглушки в тестах.
type queryRowFunc func(ctx context.Context, query string, args ...any) rowScanner

// HashToken возвращает lowercase hex-encoded SHA-256 хеш сырого токена сеанса.
// В базе данных хранится только этот хеш, а не сам токен из cookie.
func HashToken(raw string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
}

// TokenFromRequest извлекает значение cookie sim3 из запроса и возвращает его
// SHA-256 хеш (HashToken). Если запрос равен nil или cookie sim3 отсутствует,
// возвращает пустую строку.
func TokenFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return HashToken(c.Value)
}

// LoadActor загружает актора по SHA-256 хешу токена сеанса: обновляет
// sessions.seen для активного сеанса (условие Live), проверяет, что учётная
// запись сотрудника включена, и заполняет Login, Role, Dept, Rights и OTP,
// а также Min из PASS_MIN (по умолчанию 12). Поле IP не заполняется — его
// задаёт HTTP-слой из адреса клиента.
//
// При пустом токене или отсутствии/истечении сеанса возвращает
// core.Problem{Code: 401, Msg: "Сеанс завершён"}. Остальные ошибки БД
// нормализуются через core.ToProblem без раскрытия внутренних деталей.
func LoadActor(ctx context.Context, token string) (core.Actor, error) {
	return loadActor(ctx, querySessionRow, token)
}

// querySessionRow выполняет запрос через core.DB, адаптируя *sql.Row к rowScanner.
func querySessionRow(ctx context.Context, query string, args ...any) rowScanner {
	return core.DB.QueryRowContext(ctx, query, args...)
}

// LoadActorFromRequest загружает актора по cookie sim3 из HTTP-запроса r.
// Если r равен nil или cookie отсутствует, возвращает ошибку 401 «Сеанс завершён».
func LoadActorFromRequest(r *http.Request) (core.Actor, error) {
	if r == nil {
		return core.Actor{}, sessionEnded()
	}
	return LoadActor(r.Context(), TokenFromRequest(r))
}

// Auth загружает актора из cookie sim3 запроса q.R в q.Actor, сохраняя прежний
// q.IP. При отсутствии или истечении сеанса паникует с core.Problem{Code: 401,
// Msg: "Сеанс завершён"}; ошибки БД нормализуются через core.ToProblem.
//
// Deprecated: серверная middleware загружает актора через LoadActor и передаёт
// его обработчикам в контексте запроса. Функция оставлена для обратной совместимости.
func Auth(q *core.Req) {
	actor, err := LoadActorFromRequest(q.R)
	core.Check(err)
	actor.IP = q.IP
	q.Actor = actor
}

// loadActor выполняет запрос сеанса через queryRow и преобразует результат в core.Actor.
func loadActor(ctx context.Context, queryRow queryRowFunc, token string) (core.Actor, error) {
	if token == "" {
		return core.Actor{}, sessionEnded()
	}
	actor := core.Actor{Min: config.Num("PASS_MIN", 12)}
	err := queryRow(ctx, sessionQuery, token).Scan(&actor.Login, &actor.Role, &actor.Dept, pq.Array(&actor.Rights), &actor.OTP)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return core.Actor{}, sessionEnded()
		}
		return core.Actor{}, core.ToProblem(err)
	}
	return actor, nil
}

// sessionEnded возвращает ошибку 401 для отсутствующего или истёкшего сеанса
// с прежним текстом сообщения для клиента.
func sessionEnded() core.Problem {
	return core.Problem{Code: http.StatusUnauthorized, Msg: "Сеанс завершён"}
}
