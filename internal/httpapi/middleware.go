package httpapi

import (
	"net/http"
)

const (
	// DefaultMaxBodySize — лимит размера тела запроса по умолчанию (20 МиБ),
	// совпадающий с ограничением, ранее заданным в internal/server.
	DefaultMaxBodySize = 20 << 20

	// ContentSecurityPolicy — политика безопасности содержимого, совместимая
	// с текущим UI и ранее использовавшаяся в internal/server.
	ContentSecurityPolicy = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
)

// Middleware — функция-обёртка над http.Handler для цепочек middleware.
type Middleware func(http.Handler) http.Handler

// Chain собирает обработчик с цепочкой middleware: первый элемент среза
// становится внешней обёрткой и выполняется первым.
func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		if mw[i] != nil {
			h = mw[i](h)
		}
	}
	return h
}

// SecurityHeaders возвращает middleware, устанавливающее заголовки безопасности
// (Cache-Control, X-Frame-Options, X-Content-Type-Options, Referrer-Policy и
// Content-Security-Policy) до передачи запроса следующему обработчику.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", ContentSecurityPolicy)
		next.ServeHTTP(w, r)
	})
}

// LimitBody возвращает middleware, ограничивающее размер тела запроса.
// Если известный Content-Length превышает maxBytes, запрос сразу отклоняется
// со статусом 413 без вызова следующего обработчика. Иначе тело оборачивается
// в http.MaxBytesReader, и чтение сверх лимита возвращает *http.MaxBytesError
// (преобразуется в 413 через DecodeJSON, Adapter или WriteError).
// При maxBytes <= 0 ограничение отключено.
func LimitBody(maxBytes int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if maxBytes > 0 {
				if r.ContentLength > maxBytes {
					WriteError(w, NewError(http.StatusRequestEntityTooLarge, ErrMsgBodyTooLarge))
					return
				}
				if r.Body != nil {
					orig := r.Body
					r.Body = http.MaxBytesReader(unwrapWriter(w), orig, maxBytes)
					defer func() { r.Body = orig }()
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RecoverPanics возвращает middleware, восстанавливающее работу после паник
// нижележащих обработчиков с маппингом ошибок и журналом по умолчанию.
func RecoverPanics(next http.Handler) http.Handler {
	return RecoverPanicsWith()(next)
}

// RecoverPanicsWith возвращает middleware, восстанавливающее работу после
// паник нижележащих обработчиков, с настройками opts (журнал и мапперы).
func RecoverPanicsWith(opts ...Option) Middleware {
	return recoverMiddleware(newConfig(opts...))
}

// recoverMiddleware создаёт middleware восстановления после паник на основе
// общей конфигурации cfg.
func recoverMiddleware(cfg *config) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rw := newResponseWriter(w)
			defer recoverRequest(rw, r, cfg)
			next.ServeHTTP(rw, r)
		})
	}
}
