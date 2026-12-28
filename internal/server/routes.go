package server

import (
	"io/fs"
	"net/http"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/backups"
	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
	"github.com/anton-dev-telecom/sim-registry/internal/imports"
)

// apiRoute описывает маршрут /api/: HTTP-метод, путь, обработчик handler
// (возвращающий ошибку) и признак auth — обязательной аутентификации сеанса
// через requireAuth.
type apiRoute struct {
	method  string
	path    string
	handler httpapi.HandlerFunc
	auth    bool
}

// apiRoutes возвращает полную таблицу маршрутов /api/ с реализациями сервисов
// по умолчанию (auth.Service, cards.Service, imports.Service и backups.Service),
// получающими core.DB как явную зависимость.
func apiRoutes() []apiRoute {
	return apiRoutesWithServices(
		auth.Service{DB: core.DB},
		cards.Service{DB: core.DB},
		imports.Service{DB: core.DB},
		backups.Service{DB: core.DB},
	)
}

// apiRoutesWithAuth возвращает полную таблицу маршрутов /api/ с сервисом svc для
// обработчиков auth (при nil используется auth.Service{}) и сервисами cards,
// imports и backups по умолчанию.
func apiRoutesWithAuth(svc AuthService) []apiRoute {
	return apiRoutesWithServices(svc, nil, nil, nil)
}

// apiRoutesWithServices возвращает полную таблицу маршрутов /api/ с сервисами
// authSvc, cardsSvc, importsSvc и backupsSvc для соответствующих обработчиков
// (при nil используются auth.Service{}, cards.Service{}, imports.Service{} и
// backups.Service{}). Все маршруты зарегистрированы напрямую; только
// POST /api/login и GET /api/setup не требуют сеанса. GET /api/setup в обычном
// режиме всегда возвращает {"required":false}; POST /api/setup здесь не
// регистрируется и получает 405 (см. SetupHandler для режима настройки).
func apiRoutesWithServices(authSvc AuthService, cardsSvc CardsService, importsSvc ImportsService, backupsSvc BackupsService) []apiRoute {
	authHandlers := NewAuthHandlers(authSvc)
	cardsHandlers := NewCardsHandlers(cardsSvc)
	importsHandlers := NewImportsHandlers(importsSvc)
	backupsHandlers := NewBackupsHandlers(backupsSvc)
	return []apiRoute{
		{method: http.MethodPost, path: "/api/login", handler: authHandlers.Login, auth: false},
		{method: http.MethodGet, path: "/api/setup", handler: normalSetupStatus, auth: false},
		{method: http.MethodGet, path: "/api/me", handler: authHandlers.Me, auth: true},
		{method: http.MethodPost, path: "/api/logout", handler: authHandlers.Logout, auth: true},
		{method: http.MethodPost, path: "/api/password", handler: authHandlers.ChangePassword, auth: true},
		{method: http.MethodPost, path: "/api/otp", handler: authHandlers.UpdateOTP, auth: true},
		{method: http.MethodGet, path: "/api/values", handler: cardsHandlers.Values, auth: true},
		{method: http.MethodGet, path: "/api/summary", handler: cardsHandlers.Summary, auth: true},
		{method: http.MethodPost, path: "/api/query", handler: cardsHandlers.Query, auth: true},
		{method: http.MethodPost, path: "/api/export", handler: cardsHandlers.Export, auth: true},
		{method: http.MethodPost, path: "/api/cards", handler: cardsHandlers.Save, auth: true},
		{method: http.MethodPut, path: "/api/cards", handler: cardsHandlers.Save, auth: true},
		{method: http.MethodPost, path: "/api/bulk", handler: cardsHandlers.Bulk, auth: true},
		{method: http.MethodGet, path: "/api/history", handler: cardsHandlers.History, auth: true},
		{method: http.MethodGet, path: "/api/catalog", handler: cardsHandlers.Catalog, auth: true},
		{method: http.MethodPost, path: "/api/catalog", handler: cardsHandlers.CatalogMutate, auth: true},
		{method: http.MethodDelete, path: "/api/catalog", handler: cardsHandlers.CatalogMutate, auth: true},
		{method: http.MethodPost, path: "/api/preview", handler: importsHandlers.Preview, auth: true},
		{method: http.MethodPost, path: "/api/apply", handler: importsHandlers.Apply, auth: true},
		{method: http.MethodGet, path: "/api/report", handler: importsHandlers.Report, auth: true},
		{method: http.MethodPost, path: "/api/undo", handler: importsHandlers.Undo, auth: true},
		{method: http.MethodGet, path: "/api/batches", handler: importsHandlers.Batches, auth: true},
		{method: http.MethodGet, path: "/api/audit", handler: cardsHandlers.Audit, auth: true},
		{method: http.MethodGet, path: "/api/admin", handler: authHandlers.Admin, auth: true},
		{method: http.MethodPut, path: "/api/users", handler: authHandlers.SaveUser, auth: true},
		{method: http.MethodPut, path: "/api/roles", handler: authHandlers.SaveRole, auth: true},
		{method: http.MethodDelete, path: "/api/sessions", handler: authHandlers.RevokeSession, auth: true},
		{method: http.MethodGet, path: "/api/system", handler: backupsHandlers.System, auth: true},
		{method: http.MethodPost, path: "/api/backup", handler: backupsHandlers.Backup, auth: true},
	}
}

// newMux собирает http.ServeMux с шаблонами "МЕТОД /путь" для /healthz,
// /metrics, /openapi.yaml, всех маршрутов /api/ и статических файлов ui/dist.
// Шаблоны регистрируются без завершающего слэша (кроме корня "GET /{$}"),
// поэтому ServeMux не перенаправляет неизвестные пути на поддеревья, сохраняет
// 404 для путей с завершающим слэшем и возвращает 405 при неверном методе.
func newMux(assets fs.FS, routes []apiRoute) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /metrics", metrics)
	mux.Handle("GET /openapi.yaml", openAPI(assets))
	for _, route := range routes {
		h := routeHandler(route)
		if route.auth {
			h = requireAuth(auth.LoadActor)(h)
		}
		mux.Handle(route.method+" "+route.path, apiMiddleware(h))
	}
	registerStatic(mux, assets)
	return mux
}

// routeHandler собирает http.Handler маршрута: обработчик оборачивается в
// httpapi.Adapter с маппером core.MapError. При отсутствии обработчика
// возвращается безопасная ошибка 500.
func routeHandler(route apiRoute) http.Handler {
	if route.handler == nil {
		return httpapi.Adapter(func(http.ResponseWriter, *http.Request) error {
			return core.Problem{Code: http.StatusInternalServerError, Msg: core.ErrMsgInternal}
		})
	}
	return httpapi.Adapter(route.handler, httpapi.WithErrorMapper(core.MapError))
}

// registerStatic регистрирует раздачу ui/dist через http.FileServer для корня
// "GET /{$}" и каждого найденного файла или каталога. Точные шаблоны без
// завершающего слэша не дают FileServer перенаправлять пути вида /app.js/ на
// /app.js, поэтому не-root пути с завершающим слэшем получают 404.
func registerStatic(mux *http.ServeMux, assets fs.FS) {
	root, err := fs.Sub(assets, "ui/dist")
	if err != nil {
		return
	}
	files := http.FileServer(http.FS(root))
	mux.Handle("GET /{$}", files)
	_ = fs.WalkDir(root, ".", func(p string, _ fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		mux.Handle("GET /"+p, files)
		return nil
	})
}
