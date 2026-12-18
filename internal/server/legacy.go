package server

import (
	"net/http"

	"registry3/internal/auth"
	"registry3/internal/core"
)

// adaptLegacy адаптирует существующий доменный обработчик func(*core.Req) к
// http.Handler: создаёт core.Req с IP клиента из контекста запроса, при withAuth
// выполняет auth.Auth(q), вызывает fn и гарантированно откатывает незавершённую
// транзакцию q.Tx (в том числе при панике, которую затем перехватывает
// RecoverPanicsWith).
//
// Временный адаптер миграции: удаляется по мере перевода доменных пакетов на
// явные DTO и возврат ошибок (шаги 4–10 плана net-api-refactor).
func adaptLegacy(fn func(*core.Req), withAuth bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := &core.Req{
			W:     w,
			R:     r,
			Actor: core.Actor{IP: clientIP(r)},
		}
		defer func() {
			if q.Tx != nil {
				_ = q.Tx.Rollback()
				q.Tx = nil
			}
		}()
		if withAuth {
			auth.Auth(q)
		}
		fn(q)
	})
}
