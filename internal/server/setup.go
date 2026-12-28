package server

import (
	"io/fs"
	"net/http"
	"sync/atomic"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// SetupHandler возвращает корневой HTTP-обработчик режима первичной настройки.
// Доступны только статика ui/dist (с теми же правилами, что в Handler),
// GET /api/setup и POST /api/setup. Оба маршрута /api/setup публичны, но
// обёрнуты в apiMiddleware; все остальные маршруты /api/, /metrics,
// /openapi.yaml и /healthz не регистрируются и возвращают 404 (либо 405 для
// известного пути /api/setup с другим методом).
// После успешного создания администратора вызывается необязательный onCreated
// (обычно переключающий корневой обработчик на Handler(assets)).
func SetupHandler(assets fs.FS, svc SetupService, onCreated ...func()) http.Handler {
	return httpapi.Chain(newSetupMux(assets, svc, onCreated...),
		httpapi.SecurityHeaders,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
	)
}

// NewSetupHandler — конструктор-эквивалент SetupHandler.
func NewSetupHandler(assets fs.FS, svc SetupService, onCreated ...func()) http.Handler {
	return SetupHandler(assets, svc, onCreated...)
}

// newSetupMux собирает http.ServeMux изолированного режима первичной настройки.
func newSetupMux(assets fs.FS, svc SetupService, onCreated ...func()) *http.ServeMux {
	mux := http.NewServeMux()
	handlers := NewSetupHandlers(svc, onCreated...)
	routes := []apiRoute{
		{method: http.MethodGet, path: "/api/setup", handler: handlers.Status},
		{method: http.MethodPost, path: "/api/setup", handler: handlers.Create},
	}
	for _, route := range routes {
		mux.Handle(route.method+" "+route.path, apiMiddleware(routeHandler(route)))
	}
	registerStatic(mux, assets)
	return mux
}

// handlerSlot хранит текущий http.Handler для атомарной замены без смены
// динамического типа значения при Store.
type handlerSlot struct {
	handler http.Handler
}

// SwitchingHandler — потокобезопасный переключатель корневого http.Handler.
// Запросы, начатые после Set, обслуживаются новым обработчиком; запросы,
// уже переданные прежнему обработчику, завершаются на нём. Нулевое значение
// готово к использованию и возвращает 503 до первого Set.
type SwitchingHandler struct {
	current atomic.Pointer[handlerSlot]
}

// NewSwitchingHandler создаёт переключатель с начальным обработчиком initial.
func NewSwitchingHandler(initial http.Handler) *SwitchingHandler {
	s := &SwitchingHandler{}
	s.Set(initial)
	return s
}

// Set атомарно устанавливает следующий корневой обработчик next.
func (s *SwitchingHandler) Set(next http.Handler) {
	s.current.Store(&handlerSlot{handler: next})
}

// ServeHTTP передаёт запрос обработчику, загруженному на момент начала запроса.
func (s *SwitchingHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	slot := s.current.Load()
	if slot == nil || slot.handler == nil {
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	slot.handler.ServeHTTP(w, r)
}
