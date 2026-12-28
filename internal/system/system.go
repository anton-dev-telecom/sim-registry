package system

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/version"
)

// SystemStatus — доменный результат GET /api/system: версия приложения, версия
// PostgreSQL, размер БД, счётчики запросов/ошибок, аптайм и открытые соединения.
type SystemStatus struct {
	AppVersion string
	Version    string
	Size       int64
	Requests   int64
	Errors     int64
	Uptime     string
	Pool       int
}

// Service реализует доменные операции системного статуса и фоновой очистки.
// Методы не зависят от HTTP: принимают контекст и актора, возвращают
// типизированный результат и ошибку core.Problem либо нормализованную ошибку.
type Service struct {
	DB *sql.DB
}

// db возвращает пул БД сервиса или общий core.DB, если поле DB не задано.
func (svc Service) db() *sql.DB {
	if svc.DB != nil {
		return svc.DB
	}
	return core.DB
}

// RequireAdmin возвращает ошибку 403 «Нет доступа к этой операции»,
// если актор ограничен подразделением (Dept != "") или не обладает глобальным
// правом "*" (не является администратором).
func RequireAdmin(actor core.Actor) error {
	return auth.RequireGlobal(actor, "*")
}

// System возвращает системный статус: версию приложения, версию PostgreSQL,
// размер БД, счётчики запросов/ошибок, аптайм с округлением до секунд и число
// открытых соединений пула. Требует права администратора (RequireAdmin, 403
// без обращения к БД); ошибки БД нормализуются через core.ToProblem без
// раскрытия деталей.
func (svc Service) System(ctx context.Context, actor core.Actor) (SystemStatus, error) {
	if err := RequireAdmin(actor); err != nil {
		return SystemStatus{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var status SystemStatus
	if err := svc.db().QueryRowContext(ctx, "SELECT current_setting('server_version'),pg_database_size(current_database())").Scan(&status.Version, &status.Size); err != nil {
		return SystemStatus{}, core.ToProblem(err)
	}
	status.AppVersion = version.Version
	status.Requests = core.Calls.Load()
	status.Errors = core.Failures.Load()
	status.Uptime = fmt.Sprint(time.Since(core.Opened).Round(time.Second))
	status.Pool = svc.db().Stats().OpenConnections
	return status, nil
}

// scheduleInterval задаёт период обслуживания, а scheduleTickTimeout ограничивает
// один тик очистки.
const (
	scheduleInterval    = time.Minute
	scheduleTickTimeout = 5 * time.Minute
	scheduleCleanupSQL  = "DELETE FROM sessions WHERE NOT (" + auth.Live + "); DELETE FROM previews WHERE created<now()-interval '30 min'"
)

// runScheduleTick выполняет один тик планировщика с дочерним контекстом и
// таймаутом: удаляет просроченные сеансы и предпросмотры старше 30 минут.
// Ошибки очистки логируются, чтобы планировщик продолжил работу.
func runScheduleTick(ctx context.Context) {
	tickCtx, cancel := context.WithTimeout(ctx, scheduleTickTimeout)
	defer cancel()
	if _, err := core.DB.ExecContext(tickCtx, scheduleCleanupSQL); err != nil {
		log.Printf("scheduled cleanup failed: %v", err)
	}
}

// Schedule runs maintenance every minute until ctx is cancelled: it deletes
// expired sessions and previews older than 30 minutes. Errors and panics in a
// tick are logged so the scheduler keeps running.
func Schedule(ctx context.Context) {
	ticker := time.NewTicker(scheduleInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			func() {
				defer func() {
					if e := recover(); e != nil {
						log.Print(e)
					}
				}()
				runScheduleTick(ctx)
			}()
		}
	}
}
