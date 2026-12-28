package server

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/config"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// registryHeaderValue — ожидаемое значение заголовка X-Registry для не-GET запросов.
const registryHeaderValue = "sim"

// clientIPKey — тип ключа контекста запроса для хранения определённого IP клиента.
type clientIPKey struct{}

// actorKey — тип ключа контекста запроса для хранения аутентифицированного актора.
type actorKey struct{}

// ActorLoader загружает актора по контексту запроса и SHA-256 хешу токена сеанса.
// Реализацией по умолчанию является auth.LoadActor; в тестах подменяется заглушкой.
type ActorLoader func(ctx context.Context, token string) (core.Actor, error)

// apiMiddleware собирает цепочку middleware для маршрутов /api/: подсчёт
// запросов и ошибок, восстановление после паник с маппингом core/pq, определение
// IP клиента, проверку X-Registry/Origin для не-GET запросов и ограничение тела.
func apiMiddleware(next http.Handler) http.Handler {
	return httpapi.Chain(next,
		countRequests,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
		withClientIP,
		requireRegistryHeader,
		httpapi.LimitBody(httpapi.DefaultMaxBodySize),
	)
}

// countRequests возвращает middleware, увеличивающее core.Calls на каждый
// запрос и core.Failures, если итоговый HTTP-статус ответа >= 400 (включая
// отказы middleware и паники, обработанные внутренним RecoverPanicsWith).
func countRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		core.Calls.Add(1)
		sw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if sw.status >= http.StatusBadRequest {
			core.Failures.Add(1)
		}
	})
}

// requireAuth возвращает middleware аутентификации для защищённых маршрутов /api/.
// Извлекает хеш токена из cookie sim_session, вызывает load и сохраняет полученного
// актора с IP клиента в контексте запроса (contextWithActor).
//
// При ошибке загрузки следующий обработчик не вызывается, а ошибка преобразуется
// через httpapi.Adapter с маппером core.MapError в прежний text/plain ответ
// (401 «Сеанс завершён» для отсутствующего/истёкшего сеанса, 500 для сбоев БД).
// Должно выполняться внутри apiMiddleware (после withClientIP и проверки X-Registry).
func requireAuth(load ActorLoader) httpapi.Middleware {
	return func(next http.Handler) http.Handler {
		return httpapi.Adapter(func(w http.ResponseWriter, r *http.Request) error {
			actor, err := load(r.Context(), sessionToken(r))
			if err != nil {
				return err
			}
			actor.IP = clientIP(r)
			next.ServeHTTP(w, r.WithContext(contextWithActor(r.Context(), actor)))
			return nil
		}, httpapi.WithErrorMapper(core.MapError))
	}
}

// contextWithActor сохраняет актора в контексте запроса и возвращает новый контекст.
func contextWithActor(ctx context.Context, actor core.Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// sessionToken извлекает значение cookie sim_session из запроса r и возвращает его
// SHA-256 хеш (auth.HashToken). Если запрос равен nil или cookie sim_session отсутствует,
// возвращает пустую строку.
func sessionToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	c, err := r.Cookie(auth.CookieName)
	if err != nil {
		return ""
	}
	return auth.HashToken(c.Value)
}

// actorFromContext извлекает актора, сохранённого middleware requireAuth, из
// контекста запроса. Второе возвращаемое значение равно false, если актор в
// контексте отсутствует (например, на публичных маршрутах или в тестах без requireAuth).
func actorFromContext(ctx context.Context) (core.Actor, bool) {
	actor, ok := ctx.Value(actorKey{}).(core.Actor)
	return actor, ok
}

// withClientIP возвращает middleware, которое определяет IP клиента через
// resolveClientIP и сохраняет его в контексте запроса.
func withClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), clientIPKey{}, resolveClientIP(r))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// clientIP возвращает IP клиента из контекста запроса. Если middleware
// withClientIP ещё не выполнялось, вычисляет IP напрямую из запроса.
func clientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(clientIPKey{}).(string); ok {
		return ip
	}
	return resolveClientIP(r)
}

// resolveClientIP извлекает хост из RemoteAddr. Если задан PUBLIC_URL и пир
// является loopback-адресом или TRUST_PROXY=1, корректный X-Real-IP заменяет
// адрес пира (сохраняет прежнюю логику определения IP).
func resolveClientIP(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if config.Env("PUBLIC_URL", "") != "" && (net.ParseIP(host).IsLoopback() || os.Getenv("TRUST_PROXY") == "1") {
		if v := net.ParseIP(r.Header.Get("X-Real-IP")); v != nil {
			return v.String()
		}
	}
	return host
}

// requireRegistryHeader возвращает middleware, которое для не-GET запросов
// требует заголовок X-Registry: sim и пустой Origin либо Origin, совпадающий с
// expectedOrigin. При несоответствии возвращает 403 с прежним текстом ошибки.
func requireRegistryHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			origin := r.Header.Get("Origin")
			if r.Header.Get("X-Registry") != registryHeaderValue || (origin != "" && origin != expectedOrigin(r)) {
				httpapi.WriteError(w, httpapi.NewError(http.StatusForbidden, "Нет доступа к этой операции"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// expectedOrigin возвращает ожидаемый источник запроса: PUBLIC_URL без
// завершающего ":80" либо "http://" + r.Host, если PUBLIC_URL не задан.
func expectedOrigin(r *http.Request) string {
	if u := config.Env("PUBLIC_URL", ""); u != "" {
		return strings.TrimSuffix(u, ":80")
	}
	return "http://" + r.Host
}

// statusRecorder отслеживает первый отправленный HTTP-статус ответа, не
// изменяя заголовки и тело ответа.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

// WriteHeader запоминает первый отправленный статус и передаёт его ниже;
// повторные вызовы игнорируются.
func (s *statusRecorder) WriteHeader(code int) {
	if s.wroteHeader {
		return
	}
	s.wroteHeader = true
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Write при первой записи тела фиксирует статус 200 OK и записывает данные.
func (s *statusRecorder) Write(b []byte) (int, error) {
	if !s.wroteHeader {
		s.WriteHeader(http.StatusOK)
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap возвращает нижележащий ResponseWriter для http.ResponseController.
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}
