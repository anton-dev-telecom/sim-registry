// Package httpapi содержит общие транспортные хелперы net/http: чтение
// JSON-тела с ограничением размера, запись JSON, текста, пустых ответов и
// ошибок в формате text/plain, адаптер HandlerFunc → http.Handler и общие
// middleware.
//
// Пакет не импортирует доменные пакеты (auth, cards, imports, backups) и
// internal/core. Прикладные ошибки подключаются через интерфейс StatusError
// или пользовательский ErrorMapper, поэтому внутренние детали ошибок не
// попадают в HTTP-ответ.
package httpapi
