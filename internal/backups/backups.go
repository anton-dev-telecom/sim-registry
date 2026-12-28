package backups

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/config"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/version"
)

var backupLock sync.Mutex

// BackupResult — результат создания резервной копии: имя созданного .dump-файла.
type BackupResult struct {
	Name string
}

// Copy — описание существующего .dump-файла резервной копии в BACKUP_DIR.
type Copy struct {
	Name  string
	Bytes int64
	Date  time.Time
}

// SystemStatus — доменный результат GET /api/system: версия приложения, версия
// PostgreSQL, размер БД, список копий, время планировщика, счётчики, аптайм и
// открытые соединения.
type SystemStatus struct {
	AppVersion string
	Version    string
	Size       int64
	Copies     []Copy
	Time       string
	Requests   int64
	Errors     int64
	Uptime     string
	Pool       int
}

// Service реализует доменные операции резервного копирования и системного
// статуса. Методы не зависят от HTTP: принимают контекст и актора, возвращают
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

// backupDir returns BACKUP_DIR or "backups" when unset.
func backupDir() string { return config.Env("BACKUP_DIR", "backups") }

// RequireAdmin возвращает ошибку 403 «Нет доступа к этой операции»,
// если актор ограничен подразделением (Dept != "") или не обладает глобальным
// правом "*" (не является администратором).
func RequireAdmin(actor core.Actor) error {
	return auth.RequireGlobal(actor, "*")
}

// CreateBackup создаёт резервную копию через CreateBackupWithDB и core.DB.
func CreateBackup(ctx context.Context, actor, ip string) (string, error) {
	return CreateBackupWithDB(ctx, core.DB, actor, ip)
}

// CreateBackupWithDB создаёт резервную копию pg_dump в формате custom в backupDir под
// неблокирующей процессной блокировкой. Пишет во временный .tmp-файл с
// таймаутом 4 минуты (исключая данные sessions и previews), атомарно
// переименовывает его в SIM-<timestamp>-<random>.dump и записывает событие в
// audit_log через db от имени actor/ip.
//
// Возвращает имя файла либо ошибку: 400 «Уже создаётся копия. Повторите позже»
// при занятой блокировке, 400 с сообщением о pg_dump при сбое команды и
// нормализованную через core.ToProblem ошибку ФС/БД (500 без деталей) в
// остальных случаях. Используется HTTP-путём (Service.Backup, imports.Apply),
// планировщиком Schedule и CLI через паникующую обёртку MakeBackup.
func CreateBackupWithDB(ctx context.Context, db *sql.DB, actor, ip string) (string, error) {
	if !backupLock.TryLock() {
		return "", core.Problem{Code: 400, Msg: "Уже создаётся копия. Повторите позже"}
	}
	defer backupLock.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	dir := backupDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", core.ToProblem(err)
	}
	name := "SIM-" + time.Now().Format("20060102-150405") + "-" + rand.Text()[:6] + ".dump"
	path := filepath.Join(dir, name)
	cmdCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, config.Env("PG_DUMP", "pg_dump"), "-w", "-Fc", "--exclude-table-data=public.sessions", "--exclude-table-data=public.previews", "-f", path+".tmp")
	cmd.Stderr = os.Stderr
	if e := cmd.Run(); e != nil {
		log.Print(e)
		return "", core.Problem{Code: 400, Msg: "Копия не создана. Проверьте pg_dump, доступ к БД и каталогу.", Err: e}
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return "", core.ToProblem(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO audit_log(actor,ip,action,detail) VALUES($1,$2,'Резервная копия',$3)", actor, ip, name); err != nil {
		return "", core.ToProblem(err)
	}
	return name, nil
}

// MakeBackup создаёт резервную копию через CreateBackup и возвращает имя
// файла. Это совместимая паникующая обёртка только для CLI; HTTP-путь и
// планировщик вызывают CreateBackup/Service.Backup и обрабатывают ошибку явно.
// При ошибке паникует значением error (core.Problem для блокировки и сбоя
// pg_dump, нормализованная ошибка для ФС/БД).
func MakeBackup(actor, ip string) string {
	name, err := CreateBackup(context.Background(), actor, ip)
	if err != nil {
		panic(err)
	}
	return name
}

// Backup создаёт немедленную резервную копию от имени actor и возвращает её
// имя. Требует права администратора (RequireAdmin, 403 без обращения к БД)
// и возвращает ошибки через error без записи HTTP-ответа.
func (svc Service) Backup(ctx context.Context, actor core.Actor) (BackupResult, error) {
	if err := RequireAdmin(actor); err != nil {
		return BackupResult{}, err
	}
	name, err := CreateBackupWithDB(ctx, svc.db(), actor.Login, actor.IP)
	if err != nil {
		return BackupResult{}, err
	}
	return BackupResult{Name: name}, nil
}

// System возвращает системный статус: версию приложения, версию PostgreSQL,
// размер БД, список .dump-файлов в BACKUP_DIR (пустой список — не-nil срез),
// время BACKUP_TIME (по умолчанию "02:00"), счётчики запросов/ошибок, аптайм
// с округлением до секунд и число открытых соединений пула. Требует права
// администратора (RequireAdmin, 403 без обращения к БД); ошибки БД и файловой
// системы нормализуются через core.ToProblem без раскрытия деталей.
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
	copies := []Copy{}
	entries, err := os.ReadDir(backupDir())
	if err != nil && !os.IsNotExist(err) {
		return SystemStatus{}, core.ToProblem(err)
	}
	for _, v := range entries {
		if v.IsDir() || !strings.HasSuffix(v.Name(), ".dump") {
			continue
		}
		info, err := v.Info()
		if err != nil {
			return SystemStatus{}, core.ToProblem(err)
		}
		copies = append(copies, Copy{Name: v.Name(), Bytes: info.Size(), Date: info.ModTime()})
	}
	status.AppVersion = version.Version
	status.Copies = copies
	status.Time = config.Env("BACKUP_TIME", "02:00")
	status.Requests = core.Calls.Load()
	status.Errors = core.Failures.Load()
	status.Uptime = fmt.Sprint(time.Since(core.Opened).Round(time.Second))
	status.Pool = svc.db().Stats().OpenConnections
	return status, nil
}

// scheduleInterval задаёт период обслуживания, а scheduleTickTimeout ограничивает
// один тик вместе с возможным pg_dump (у CreateBackup свой предел 4 минуты).
const (
	scheduleInterval    = time.Minute
	scheduleTickTimeout = 5 * time.Minute
	scheduleCleanupSQL  = "DELETE FROM sessions WHERE NOT (" + auth.Live + "); DELETE FROM previews WHERE created<now()-interval '30 min'"
)

// runScheduleTick выполняет один тик планировщика с дочерним контекстом и
// таймаутом: удаляет просроченные сеансы и предпросмотры, а в BACKUP_TIME
// (по умолчанию "02:00") один раз в сутки создаёт копию. Ошибки очистки и
// создания копии логируются, чтобы планировщик продолжил работу.
func runScheduleTick(ctx context.Context, now time.Time, last *string) {
	tickCtx, cancel := context.WithTimeout(ctx, scheduleTickTimeout)
	defer cancel()
	if _, err := core.DB.ExecContext(tickCtx, scheduleCleanupSQL); err != nil {
		log.Printf("scheduled cleanup failed: %v", err)
	}
	if now.Format("15:04") == config.Env("BACKUP_TIME", "02:00") && *last != now.Format("20060102") {
		*last = now.Format("20060102")
		if _, err := CreateBackup(tickCtx, "schedule", "local"); err != nil {
			log.Printf("scheduled backup failed: %v", err)
		}
	}
}

// Schedule runs maintenance every minute until ctx is cancelled: it deletes
// expired sessions and previews older than 30 minutes, and starts CreateBackup
// once per day at BACKUP_TIME (default "02:00"). Errors and panics in a tick are
// logged so the scheduler keeps running.
func Schedule(ctx context.Context) {
	ticker := time.NewTicker(scheduleInterval)
	defer ticker.Stop()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-ticker.C:
			func() {
				defer func() {
					if e := recover(); e != nil {
						log.Print(e)
					}
				}()
				runScheduleTick(ctx, t, &last)
			}()
		}
	}
}
