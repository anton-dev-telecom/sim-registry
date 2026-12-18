package server

import (
	"io/fs"
	"net/http"

	"registry3/internal/auth"
	"registry3/internal/backups"
	"registry3/internal/cards"
	"registry3/internal/core"
	"registry3/internal/imports"
)

// apiRoute описывает маршрут /api/: HTTP-метод, путь, legacy-обработчик домена
// и признак обязательной аутентификации сеанса.
type apiRoute struct {
	method  string
	path    string
	handler func(*core.Req)
	auth    bool
}

// apiRoutes возвращает полную таблицу маршрутов /api/. Только POST /api/login
// не требует сеанса; остальные маршруты оборачиваются в middleware requireAuth.
func apiRoutes() []apiRoute {
	return []apiRoute{
		{method: http.MethodPost, path: "/api/login", handler: auth.Login, auth: false},
		{method: http.MethodGet, path: "/api/me", handler: func(q *core.Req) { q.Send(q.Actor) }, auth: true},
		{method: http.MethodPost, path: "/api/logout", handler: auth.Logout, auth: true},
		{method: http.MethodPost, path: "/api/password", handler: auth.ChangePassword, auth: true},
		{method: http.MethodPost, path: "/api/otp", handler: auth.OTP, auth: true},
		{method: http.MethodGet, path: "/api/values", handler: cards.Values, auth: true},
		{method: http.MethodGet, path: "/api/summary", handler: cards.Summary, auth: true},
		{method: http.MethodPost, path: "/api/query", handler: func(q *core.Req) { cards.List(q, false) }, auth: true},
		{method: http.MethodPost, path: "/api/export", handler: func(q *core.Req) { cards.List(q, true) }, auth: true},
		{method: http.MethodPost, path: "/api/cards", handler: cards.Save, auth: true},
		{method: http.MethodPut, path: "/api/cards", handler: cards.Save, auth: true},
		{method: http.MethodPost, path: "/api/bulk", handler: cards.Bulk, auth: true},
		{method: http.MethodGet, path: "/api/history", handler: cards.History, auth: true},
		{method: http.MethodGet, path: "/api/catalog", handler: cards.Catalog, auth: true},
		{method: http.MethodPost, path: "/api/catalog", handler: cards.Catalog, auth: true},
		{method: http.MethodDelete, path: "/api/catalog", handler: cards.Catalog, auth: true},
		{method: http.MethodPost, path: "/api/preview", handler: imports.Preview, auth: true},
		{method: http.MethodPost, path: "/api/apply", handler: imports.Apply, auth: true},
		{method: http.MethodGet, path: "/api/report", handler: imports.Report, auth: true},
		{method: http.MethodPost, path: "/api/undo", handler: imports.Undo, auth: true},
		{method: http.MethodGet, path: "/api/batches", handler: imports.Batches, auth: true},
		{method: http.MethodGet, path: "/api/audit", handler: cards.AuditList, auth: true},
		{method: http.MethodGet, path: "/api/admin", handler: func(q *core.Req) { auth.Admin(q, "GET admin") }, auth: true},
		{method: http.MethodPut, path: "/api/users", handler: func(q *core.Req) { auth.Admin(q, "PUT users") }, auth: true},
		{method: http.MethodPut, path: "/api/roles", handler: func(q *core.Req) { auth.Admin(q, "PUT roles") }, auth: true},
		{method: http.MethodDelete, path: "/api/sessions", handler: func(q *core.Req) { auth.Admin(q, "DELETE sessions") }, auth: true},
		{method: http.MethodGet, path: "/api/system", handler: func(q *core.Req) { backups.System(q, "GET system") }, auth: true},
		{method: http.MethodPost, path: "/api/backup", handler: func(q *core.Req) { backups.System(q, "POST backup") }, auth: true},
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
		h := adaptLegacy(route.handler)
		if route.auth {
			h = requireAuth(auth.LoadActor)(h)
		}
		mux.Handle(route.method+" "+route.path, apiMiddleware(h))
	}
	registerStatic(mux, assets)
	return mux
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
