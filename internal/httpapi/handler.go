package httpapi

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"runtime/debug"
)

// HandlerFunc — HTTP-обработчик, возвращающий ошибку вместо самостоятельной
// записи ошибочного ответа. Возврат nil означает, что ответ уже сформирован
// обработчиком (например, через WriteJSON, WriteText или WriteNoContent).
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// ServeHTTP адаптирует HandlerFunc к интерфейсу http.Handler с маппингом
// ошибок и восстановлением после паник по умолчанию.
func (h HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	Adapter(h).ServeHTTP(w, r)
}

// Option настраивает Adapter и middleware восстановления после паник.
type Option func(*config)

// config хранит настройки журналирования и пользовательских мапперов ошибок.
type config struct {
	logger  *log.Logger
	mappers []ErrorMapper
}

// WithLogger задаёт журнал для внутренних ошибок (5xx) и неожиданных паник.
// При nil или отсутствии опции используется log.Default().
func WithLogger(l *log.Logger) Option {
	return func(c *config) {
		if l != nil {
			c.logger = l
		}
	}
}

// WithErrorMapper добавляет пользовательский маппер прикладных ошибок.
// Мапперы вызываются в порядке регистрации до стандартного маппинга *Error,
// StatusError и *http.MaxBytesError.
func WithErrorMapper(m ErrorMapper) Option {
	return func(c *config) {
		if m != nil {
			c.mappers = append(c.mappers, m)
		}
	}
}

// Adapter преобразует HandlerFunc в http.Handler: перехватывает паники,
// преобразует возвращённую ошибку в text/plain ответ и журналирует внутренние
// сбои. Если обработчик уже начал записывать ответ, заголовки и тело ошибки
// повторно не записываются.
func Adapter(h HandlerFunc, opts ...Option) http.Handler {
	cfg := newConfig(opts...)
	return recoverMiddleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			writeHandlerError(w, r, err, cfg)
		}
	}))
}

// newConfig собирает настройки по умолчанию и применяет переданные опции.
func newConfig(opts ...Option) *config {
	cfg := &config{logger: log.Default()}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

// writeHandlerError журналирует ошибки 5xx и записывает ошибочный ответ,
// если заголовки ещё не отправлены клиенту.
func writeHandlerError(w http.ResponseWriter, r *http.Request, err error, cfg *config) {
	status, _ := mapError(err, cfg.mappers)
	if status >= http.StatusInternalServerError {
		cfg.logger.Printf("%s %s: %v", requestMethod(r), requestPath(r), err)
	}
	WriteError(w, err, cfg.mappers...)
}

// recoverRequest перехватывает панику обработчика, журналирует неожиданные
// сбои со стеком вызовов и отправляет безопасный ошибочный ответ, если ответ
// ещё не начат. Специальная паника http.ErrAbortHandler пробрасывается дальше.
func recoverRequest(w http.ResponseWriter, r *http.Request, cfg *config) {
	x := recover()
	if x == nil {
		return
	}
	if x == http.ErrAbortHandler {
		panic(x)
	}
	err, ok := x.(error)
	if !ok {
		err = fmt.Errorf("%v", x)
	}
	status, _ := mapError(err, cfg.mappers)
	if status >= http.StatusInternalServerError {
		cfg.logger.Printf("%s %s: panic: %v\n%s", requestMethod(r), requestPath(r), x, debug.Stack())
	}
	WriteError(w, err, cfg.mappers...)
}

// responseWriter отслеживает момент отправки заголовков и код статуса, чтобы
// слой обработки ошибок не пытался записать заголовки повторно.
type responseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	bytes       int64
}

// newResponseWriter создаёт отслеживающую обёртку над ResponseWriter.
func newResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{ResponseWriter: w}
}

// WriteHeader отправляет статус клиенту и помечает ответ как начатый.
// Повторные вызовы игнорируются.
func (rw *responseWriter) WriteHeader(code int) {
	if rw.wroteHeader {
		return
	}
	rw.wroteHeader = true
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

// Write при необходимости неявно отправляет статус 200 OK и записывает данные.
func (rw *responseWriter) Write(b []byte) (int, error) {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	n, err := rw.ResponseWriter.Write(b)
	rw.bytes += int64(n)
	return n, err
}

// ReadFrom копирует поток в ответ, сохраняя оптимизацию io.ReaderFrom
// нижележащего ResponseWriter (используется, например, http.FileServer).
func (rw *responseWriter) ReadFrom(r io.Reader) (int64, error) {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	if rf, ok := rw.ResponseWriter.(io.ReaderFrom); ok {
		n, err := rf.ReadFrom(r)
		rw.bytes += n
		return n, err
	}
	n, err := io.Copy(rw.ResponseWriter, r)
	rw.bytes += n
	return n, err
}

// Flush отправляет заголовки и буферизованные данные, если нижележащий
// ResponseWriter поддерживает потоковую отправку.
func (rw *responseWriter) Flush() {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(rw.ResponseWriter).Flush()
}

// Unwrap возвращает исходный ResponseWriter для http.ResponseController.
func (rw *responseWriter) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

// wroteHeader сообщает, была ли уже отправлена строка статуса через нашу
// отслеживающую обёртку.
func wroteHeader(w http.ResponseWriter) bool {
	rw, ok := w.(*responseWriter)
	return ok && rw.wroteHeader
}

// unwrapWriter разворачивает цепочку обёрток с методом Unwrap до исходного
// ResponseWriter, чтобы http.MaxBytesReader мог сообщить серверу net/http о
// необходимости закрыть соединение при превышении лимита.
func unwrapWriter(w http.ResponseWriter) http.ResponseWriter {
	for {
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return w
		}
		w = u.Unwrap()
	}
}

// requestMethod безопасно возвращает метод запроса для журнала.
func requestMethod(r *http.Request) string {
	if r == nil {
		return ""
	}
	return r.Method
}

// requestPath безопасно возвращает путь запроса для журнала.
func requestPath(r *http.Request) string {
	if r == nil || r.URL == nil {
		return ""
	}
	return r.URL.Path
}
