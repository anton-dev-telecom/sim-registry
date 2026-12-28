package core

import (
	"database/sql"
	"sync/atomic"
	"time"
)

// DB — общий пул подключений к PostgreSQL, используемый доменными пакетами.
var DB *sql.DB

// Fail паникует значением Problem с кодом 400 и пользовательским сообщением s.
// Предназначена для CLI/startup-кода (main, backup, audit-restore и т.п.); HTTP-путь
// возвращает ошибки явно через error.
func Fail(s string) { panic(Problem{Code: 400, Msg: s}) }

// Require паникует значением Problem с кодом 403 («Нет доступа к этой
// операции»), если ok равно false. Предназначена для CLI/startup-кода; HTTP-путь
// проверяет права и возвращает ошибки явно.
func Require(ok bool) {
	if !ok {
		panic(Problem{Code: 403, Msg: "Нет доступа к этой операции"})
	}
}

// Check паникует значением e, если e не равно nil. Предназначена для
// CLI/startup-кода, где фатальная ошибка завершает процесс через recover в main;
// HTTP-обработчики и сервисы возвращают ошибки через error.
func Check(e error) {
	if e != nil {
		panic(e)
	}
}

// Calls — счётчик HTTP-запросов к /api/, увеличиваемый middleware countRequests.
var Calls atomic.Int64

// Failures — счётчик HTTP-ответов /api/ со статусом >= 400.
var Failures atomic.Int64

// Opened — время запуска процесса, используемое для расчёта аптайма.
var Opened = time.Now()

// Actor — аутентифицированный сотрудник и его права в области видимости запроса.
type Actor struct {
	Login, Role, Dept, IP string
	Rights                []string
	OTP                   bool
	Min                   int
}
