package server

import (
	"net/http"

	"registry3/internal/core"
)

// adaptLegacy адаптирует существующий доменный обработчик func(*core.Req) к
// http.Handler: создаёт core.Req с ResponseWriter, запросом и актором из контекста
// запроса (с IP клиента из clientIP), вызывает fn и гарантированно откатывает
// незавершённую транзакцию q.Tx (в том числе при панике, которую затем перехватывает
// RecoverPanicsWith).
//
// Адаптер не выполняет аутентификацию: для защищённых маршрутов актора в контекст
// заранее сохраняет middleware requireAuth.
//
// Временный адаптер миграции: после перевода всех доменных маршрутов на новые
// обработчики больше не используется таблицей маршрутов и удаляется на шаге 10
// плана net-api-refactor.
func adaptLegacy(fn func(*core.Req)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, _ := actorFromContext(r.Context())
		actor.IP = clientIP(r)
		q := &core.Req{
			W:     w,
			R:     r,
			Actor: actor,
		}
		defer func() {
			if q.Tx != nil {
				_ = q.Tx.Rollback()
				q.Tx = nil
			}
		}()
		fn(q)
	})
}
