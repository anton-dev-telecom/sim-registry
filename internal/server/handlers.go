package server

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// healthz проверяет доступность PostgreSQL с таймаутом 2 секунды и возвращает
// "ok" (200) либо "Database unavailable" (503). Счётчики API-запросов не меняет.
func healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if core.DB.PingContext(ctx) != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	_, _ = fmt.Fprint(w, "ok")
}

// metrics отдаёт текстовые счётчики запросов, ошибок, занятых соединений пула и
// аптайма при корректном Bearer-токене METRICS_TOKEN. При пустом токене или
// неверном заголовке Authorization возвращает 403.
func metrics(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("METRICS_TOKEN") == "" || r.Header.Get("Authorization") != "Bearer "+os.Getenv("METRICS_TOKEN") {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	_, _ = fmt.Fprintf(w, "sim_requests_total %d\nsim_errors_total %d\nsim_db_busy %d\nsim_uptime_seconds %.0f\n", core.Calls.Load(), core.Failures.Load(), core.DB.Stats().InUse, time.Since(core.Opened).Seconds())
}

// openAPI возвращает обработчик GET /openapi.yaml, отдающий docs/openapi.yaml
// из встроенных ресурсов с Content-Type application/yaml.
func openAPI(assets fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		b, _ := fs.ReadFile(assets, "docs/openapi.yaml")
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(b)
	})
}
