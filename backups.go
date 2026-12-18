package main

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
)

var backupLock sync.Mutex

func backupDir() string { return env("BACKUP_DIR", "backups") }
func makeBackup(actor, ip string) string {
	if !backupLock.TryLock() {
		fail("Уже создаётся копия. Повторите позже")
	}
	defer backupLock.Unlock()
	dir := backupDir()
	check(os.MkdirAll(dir, 0700))
	name := "SIM-" + time.Now().Format("20060102-150405") + "-" + rand.Text()[:6] + ".dump"
	path := filepath.Join(dir, name)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, env("PG_DUMP", "pg_dump"), "-w", "-Fc", "--exclude-table-data=public.sessions", "--exclude-table-data=public.previews", "-f", path+".tmp")
	cmd.Stderr = os.Stderr
	if e := cmd.Run(); e != nil {
		log.Print(e)
		fail("Копия не создана. Проверьте pg_dump, доступ к БД и каталогу.")
	}
	check(os.Rename(path+".tmp", path))
	_, e := db.Exec("INSERT INTO audit_log(actor,ip,action,detail) VALUES($1,$2,'Резервная копия',$3)", actor, ip, name)
	check(e)
	return name
}
func schedule(ctx context.Context) {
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
				_, e := db.Exec("DELETE FROM sessions WHERE NOT (" + live + "); DELETE FROM previews WHERE created<now()-interval '30 min'")
				check(e)
				if t.Format("15:04") == env("BACKUP_TIME", "02:00") && last != t.Format("20060102") {
					last = t.Format("20060102")
					makeBackup("schedule", "local")
				}
			}()
		}
	}
}
func (q *Req) system(route string) {
	q.global("backup")
	if route == "POST backup" {
		q.send(M{"name": makeBackup(q.Login, q.IP)})
		return
	}
	var version string
	var size int64
	check(db.QueryRow("SELECT current_setting('server_version'),pg_database_size(current_database())").Scan(&version, &size))
	items := []M{}
	entries, e := os.ReadDir(backupDir())
	if e != nil && !os.IsNotExist(e) {
		check(e)
	}
	for _, v := range entries {
		if !v.IsDir() && strings.HasSuffix(v.Name(), ".dump") {
			i, e := v.Info()
			check(e)
			items = append(items, M{"name": v.Name(), "bytes": i.Size(), "date": i.ModTime()})
		}
	}
	q.send(M{"version": version, "size": size, "copies": items, "time": env("BACKUP_TIME", "02:00"), "requests": calls.Load(), "errors": failures.Load(), "uptime": fmt.Sprint(time.Since(opened).Round(time.Second)), "pool": db.Stats().OpenConnections})
}
