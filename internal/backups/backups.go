package backups

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"registry3/internal/auth"
	"registry3/internal/config"
	"registry3/internal/core"
)

var backupLock sync.Mutex

// backupDir returns BACKUP_DIR or "backups" when unset.
func backupDir() string { return config.Env("BACKUP_DIR", "backups") }

// MakeBackup creates a custom-format pg_dump snapshot in backupDir under a
// non-blocking process-wide lock. It writes to a .tmp file with a 4-minute
// timeout (excluding sessions and previews data), atomically renames it to
// SIM-<timestamp>-<random>.dump, and records an audit_log entry for actor/ip.
// It panics with 400 when another backup is running or pg_dump fails, and via
// core.Check on filesystem or database errors. Returns the created file name.
func MakeBackup(actor, ip string) string {
	if !backupLock.TryLock() {
		core.Fail("Уже создаётся копия. Повторите позже")
	}
	defer backupLock.Unlock()
	dir := backupDir()
	core.Check(os.MkdirAll(dir, 0700))
	name := "SIM-" + time.Now().Format("20060102-150405") + "-" + rand.Text()[:6] + ".dump"
	path := filepath.Join(dir, name)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, config.Env("PG_DUMP", "pg_dump"), "-w", "-Fc", "--exclude-table-data=public.sessions", "--exclude-table-data=public.previews", "-f", path+".tmp")
	cmd.Stderr = os.Stderr
	if e := cmd.Run(); e != nil {
		log.Print(e)
		core.Fail("Копия не создана. Проверьте pg_dump, доступ к БД и каталогу.")
	}
	core.Check(os.Rename(path+".tmp", path))
	_, e := core.DB.Exec("INSERT INTO audit_log(actor,ip,action,detail) VALUES($1,$2,'Резервная копия',$3)", actor, ip, name)
	core.Check(e)
	return name
}

// Schedule runs maintenance every minute until ctx is cancelled: it deletes
// expired sessions and previews older than 30 minutes, and starts MakeBackup
// once per day at BACKUP_TIME (default "02:00"). Panics in a tick are logged
// and recovered so the scheduler keeps running.
func Schedule(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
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
				_, e := core.DB.Exec("DELETE FROM sessions WHERE NOT (" + auth.Live + "); DELETE FROM previews WHERE created<now()-interval '30 min'")
				core.Check(e)
				if t.Format("15:04") == config.Env("BACKUP_TIME", "02:00") && last != t.Format("20060102") {
					last = t.Format("20060102")
					MakeBackup("schedule", "local")
				}
			}()
		}
	}
}

// System handles global-only (backup right) routes: POST backup creates an
// immediate backup and returns its file name; GET system reports the
// PostgreSQL version, database size, existing .dump files, schedule time,
// request/error counters, uptime, and open pool connections.
func System(q *core.Req, route string) {
	q.Global("backup")
	if route == "POST backup" {
		q.Send(core.M{"name": MakeBackup(q.Login, q.IP)})
		return
	}
	var version string
	var size int64
	core.Check(core.DB.QueryRow("SELECT current_setting('server_version'),pg_database_size(current_database())").Scan(&version, &size))
	items := []core.M{}
	entries, e := os.ReadDir(backupDir())
	if e != nil && !os.IsNotExist(e) {
		core.Check(e)
	}
	for _, v := range entries {
		if !v.IsDir() && strings.HasSuffix(v.Name(), ".dump") {
			i, e := v.Info()
			core.Check(e)
			items = append(items, core.M{"name": v.Name(), "bytes": i.Size(), "date": i.ModTime()})
		}
	}
	q.Send(core.M{"version": version, "size": size, "copies": items, "time": config.Env("BACKUP_TIME", "02:00"), "requests": core.Calls.Load(), "errors": core.Failures.Load(), "uptime": fmt.Sprint(time.Since(core.Opened).Round(time.Second)), "pool": core.DB.Stats().OpenConnections})
}
