# План: удалить резервное копирование из приложения

Область плана: убрать запуск резервного копирования из приложения, удалить
право `backup`, оставить страницу «Система» без блока копий и сохранить очистку
сеансов и предпросмотров. Резервное копирование становится задачей
администратора PostgreSQL и выполняется на сервере БД.

Удаление Windows-версии, сборка `.deb` и обсуждение `postgresql-client` в этот
план не входят. Эти изменения обсудим после завершения плана.

## Правила выполнения шагов

* Каждый шаг завершается зелёными тестами, линтерами и сборкой.
* Шаг не ссылается на символы, файлы и маршруты, которые появятся только в
  следующих шагах.
* После любого шага приложение компилируется, запускается и проходит
  существующие тесты.
* Новые изменения схемы и данных БД оформляются новым файлом
  `migrations/005_*.sql`; старые миграции не изменяются.
* Пользовательские строки API и интерфейса остаются на русском языке.
* `deploy/sim.conf.example` и service-файл обновляются в шаге 4, документация,
  OpenAPI и `AGENTS.md` — в шаге 5.

## Шаг 1. Убрать право `backup`

### Изменения

1. Создать миграцию `migrations/005_remove_backup_right.sql`:

   ```sql
   -- +goose Up
   UPDATE roles SET rights = array_remove(rights, 'backup');
   ```

   Миграция удаляет устаревшее право из уже созданных ролей. В стандартных
   ролях из `001_base.sql` права `backup` нет.

2. В `internal/auth/service.go` убрать `backup` из списка допустимых прав в
   `SaveRole`.
3. В `internal/imports/imports.go` изменить `RequireUndoRights`:
   * проверять полный охват и право `import` через
     `cards.RequireGlobal(actor, "import")`;
   * сохранить проверки `cards.Can` для `edit`, `archive` и `icc`;
   * обновить комментарии, не упоминая право `backup`.
4. В `internal/backups/backups.go` заменить проверку права `backup` на проверку
   администратора (`auth.RequireGlobal(actor, "*")`). Переименовать
   `RequireBackupRight` в `RequireAdmin` и обновить вызовы в
   `internal/server/backups_handlers.go` и тестах. Ручное копирование и
   системный статус пока остаются в коде и доступны администратору.
5. В интерфейсе:
   * удалить `backup` из `ui/src/domain/permissions.ts`;
   * в `ui/src/components/layout/navigation.ts` показывать пункт «Система»
     только администратору (`globalRight("*")`);
   * в `ui/src/pages/import/ImportHistory.tsx` заменить
     `globalRight("backup")` на `globalRight("import")`; остальные проверки
     `can("icc")`, `can("archive")`, `can("edit")` сохранить.
6. Обновить тесты:
   * в `internal/server/backups_handlers_test.go` и
     `internal/server/service_db_test.go` разрешать системные маршруты только
     администратору; акторов с правом `backup` считать запрещёнными;
   * в `internal/backups/backups_test.go` обновить тесты `RequireAdmin`;
   * в `internal/server/imports_handlers_test.go` проверить, что для отката
     достаточно полного охвата и прав `import`, `edit`, `archive`, `icc`;
   * в `internal/dbtest/db_test.go` обновить ожидаемую версию Goose с 4 на 5 и
     количество применённых миграций.
7. Обновить комментарии в затронутых Go-файлах, где ещё упоминается право
   `backup`.

### Проверка

```sh
go test ./...
go vet ./...
(cd ui && npm run lint && npm run build)
make build
```

При наличии базы:

```sh
SIM_TEST_DATABASE_URL='...' go test ./internal/dbtest -count=1
```

### Результат шага

Права `backup` больше нет. Раздел «Система» доступен только администратору,
откат импорта использует существующие права. Резервное копирование ещё
выполняется приложением, но только для администратора.

## Шаг 2. Убрать резервные копии из интерфейса

### Изменения

1. В `ui/src/pages/SystemPage.tsx`:
   * удалить блок «Резервные копии», кнопку «Создать копию», список копий и
     время планового копирования;
   * сохранить карточку состояния системы с версией приложения, версией
     PostgreSQL, объёмом базы, соединениями, временем работы и счётчиками;
   * удалить неиспользуемые импорты и переменные.
2. В `ui/src/api/system.ts` удалить `createBackup` и обновить комментарии;
   оставить только `getSystem`.
3. В `ui/src/domain/types.ts` удалить поля `time` и `copies` из `SystemData`.
4. Серверный API `/api/system` пока возвращает прежние поля, а
   `POST /api/backup`, планировщик, CLI и копия перед импортом продолжают
   работать. Интерфейс перестаёт ими пользоваться.

### Проверка

```sh
(cd ui && npm run lint && npm run build)
go test ./...
go vet ./...
make build
```

### Результат шага

На странице «Состояние системы» остались только показатели приложения и
PostgreSQL. Кнопки и списка резервных копий в интерфейсе больше нет.

## Шаг 3. Убрать HTTP-маршрут ручного резервного копирования

### Изменения

1. В `internal/server/routes.go` удалить маршрут `POST /api/backup` и обновить
   комментарии о составе маршрутов и сервисов.
2. В `internal/server/backups.go`:
   * удалить метод `Backup` из интерфейса `BackupsService`;
   * удалить DTO `backupResponse`.
3. В `internal/server/backups_handlers.go` удалить обработчик `Backup`.
4. В `internal/backups/backups.go` удалить `BackupResult` и метод
   `Service.Backup`. Функции `CreateBackup`, `CreateBackupWithDB` и
   `MakeBackup` пока нужны планировщику, копии перед импортом и CLI.
5. Обновить тесты:
   * в `internal/server/backups_handlers_test.go` удалить тесты обработчика
     `Backup`, поле `backupFn` и проверки `POST /api/backup` в тестах
     маршрутизации и прав;
   * в `internal/server/server_test.go` убрать `POST /api/backup` из таблицы
     маршрутов и уменьшить ожидаемое число маршрутов с 29 до 28;
   * в `internal/server/service_db_test.go` убрать вызовы `svc.Backup` и
     проверки его результата; тесты `System` и fallback сохранить;
   * в `internal/backups/backups_test.go` удалить тесты `Service.Backup` и
     оставить тесты блокировки и ошибок `CreateBackup`/`MakeBackup`, пока эти
     функции используются.
6. Обновить комментарии в `internal/server/imports_handlers.go` и других
   файлах, где ещё перечисляются права отката или маршрут `/api/backup`.

### Проверка

```sh
go test ./...
go vet ./...
(cd ui && npm run lint && npm run build)
make build
```

### Результат шага

Ручное создание резервной копии через HTTP API удалено. Планировщик, CLI и
автоматическая копия перед импортом ещё существуют.

## Шаг 4. Убрать оставшиеся механизмы копирования и переименовать модуль

### Изменения

1. В `main.go`:
   * удалить ветку CLI `backup`;
   * удалить импорт `internal/backups`;
   * обновить текст ошибки: `audit-restore | version`;
   * обновить комментарий о CLI-командах.
   В `internal/core/core.go` обновить комментарий к `Fail`, убрав `backup`.
2. В `internal/imports/imports.go`:
   * удалить импорт `internal/backups` и `internal/config`, если они больше не
     используются;
   * удалить блок `PRE_IMPORT_BACKUP` и вызов `backups.CreateBackupWithDB` из
     `Apply`;
   * обновить комментарии: импорт выполняется одной транзакцией без
     автоматической копии.
3. Заменить пакет `internal/backups` на `internal/system`:
   * оставить `Service{DB}`, `SystemStatus` и метод `System` без полей `Copies`
     и `Time` и без чтения `BACKUP_DIR`/`BACKUP_TIME`;
   * удалить `Copy`, `BackupResult`, `backupLock`, `backupDir`,
     `CreateBackup`, `CreateBackupWithDB`, `MakeBackup`, `Service.Backup`,
     `os/exec` и логику `pg_dump`;
   * сохранить `RequireAdmin` для доступа к системному статусу;
   * сохранить `Schedule` и очистку просроченных сеансов и предпросмотров:
     убрать из тика создание копии, параметры `now`/`last` и `BACKUP_TIME`.
4. Переименовать серверные файлы и типы:
   * `internal/server/backups.go` → `internal/server/system.go`,
     `BackupsService` → `SystemService`, `BackupsHandlers` →
     `SystemHandlers`, файлы обработчиков и тестов — в `system_handlers.go` и
     `system_handlers_test.go`;
   * в `internal/server/routes.go` использовать `system.Service{DB: core.DB}`;
   * в `internal/server/server.go` вызывать `system.Schedule(schedCtx)` и
     обновить комментарии;
   * из ответа `/api/system` удалить `copies` и `time`, из `systemResponse`
     удалить соответствующие DTO и преобразования.
5. Обновить `deploy/sim-register.service`: удалить `Environment=BACKUP_DIR=...`,
   `StateDirectory=sim-register` и `ReadWritePaths=/var/lib/sim-register`.
   Обновить `deploy/sim.conf.example`: удалить `PRE_IMPORT_BACKUP`,
   `BACKUP_TIME`, `BACKUP_DIR` и `PG_DUMP`.
6. Обновить тесты:
   * заменить `internal/backups/backups_test.go` на
     `internal/system/system_test.go`: проверить `System` без копий, доступ
     администратора, заполнение версии и метрик, очистку, отмену контекста и
     ошибки очистки;
   * обновить `internal/server/system_handlers_test.go`: поля ответа без
     `copies`/`time`, права администратора, ошибки и маршрутизацию;
   * в `internal/server/imports_handlers_test.go` удалить настройки
     `PRE_IMPORT_BACKUP`/`BACKUP_DIR` и проверки файлов копий; сохранить тесты
     успешного импорта, ошибок и повторного применения;
   * в `internal/server/service_db_test.go` удалить `installFakePGDump` и
     проверки копии перед импортом, обновить тест `System` и fallback на
     `system.Service`;
   * в `internal/dbtest/db_test.go` убрать `backupDir`, `PRE_IMPORT_BACKUP`,
     `BACKUP_DIR` и проверку каталога копий из `TestImports`; проверить, что
     импорт и откат работают без копии;
   * в `internal/core/arch_test.go` и `internal/auth/arch_test.go` заменить
     `backups` на `system`;
   * проверить, что в коде и шаблонах больше нет вызовов `pg_dump` и
     параметров `BACKUP_*`, `PRE_IMPORT_BACKUP`, `PG_DUMP`.

### Проверка

```sh
go test ./...
go vet ./...
(cd ui && npm run lint && npm run build)
make build
```

При наличии базы:

```sh
SIM_TEST_DATABASE_URL='...' go test ./internal/dbtest -count=1
```

### Результат шага

Приложение не запускает `pg_dump`, не хранит резервные копии и не требует
каталога `BACKUP_DIR`. Остаются системный статус, очистка сеансов и
предпросмотров, CLI `audit-restore` и `version`.

## Шаг 5. Обновить документацию, OpenAPI и инструкции для агентов

### Изменения

1. `docs/openapi.yaml`:
   * удалить путь `/api/backup`;
   * удалить поля `copies` и `time` из ответа `GET /api/system`;
   * обновить описание системного статуса и оставшихся маршрутов.
2. `README.md`:
   * убрать команду `backup` из таблицы команд;
   * обновить описание возможностей и требований: резервное копирование
     выполняет администратор PostgreSQL, приложению `pg_dump` не нужен.
3. `docs/Install.md`:
   * убрать из таблицы параметров `PRE_IMPORT_BACKUP`, `BACKUP_TIME`,
     `BACKUP_DIR`, `PG_DUMP`;
   * обновить описание `sim.conf` и примеры путей, убрав `BACKUP_DIR`;
   * в инструкциях systemd убрать создание каталога резервных копий и
     переменную `BACKUP_DIR` в unit-файле;
   * заменить раздел «Резервное копирование и восстановление» на инструкцию для
     администратора БД: копии создаются на сервере PostgreSQL средствами
     `pg_dump`, `pg_basebackup`, `pgBackRest` или штатной системой копирования;
     при необходимости исключаются данные `sessions` и `previews`; после
     восстановления выполняется `audit-restore`;
   * обновить разделы Windows Server и Linux, удалив примеры `PG_DUMP` и
     `BACKUP_DIR`;
   * обновить разделы про импорт и обновление, убрав автоматическую копию
     перед импортом.
4. `docs/Guide.md`:
   * убрать право «Резервирование и откат» из таблицы прав и описания ролей;
   * обновить права отката: полный охват и права «Загрузка Excel», «Изменение
     данных», «Архивирование», «Замена ICC»;
   * в разделе загрузки убрать автоматическую копию перед импортом;
   * переименовать раздел «Система и резервные копии» в «Состояние системы»,
     убрать кнопку, список и время копий; указать, что раздел доступен только
     администратору.
5. `docs/Architecture.md`:
   * заменить `internal/backups` на `internal/system`, обновить состав
     серверных файлов и планировщика очистки;
   * обновить CLI-команды: `audit-restore`, `version`;
   * удалить описание `pg_dump`, `BACKUP_DIR`, `BACKUP_TIME`,
     `PRE_IMPORT_BACKUP`, права `backup` и копии перед импортом;
   * описать резервное копирование как внешнюю задачу администратора БД.
6. `AGENTS.md`:
   * обновить описание пакетов, серверных файлов, CLI-команд, тестов и
     шаблонов развёртывания;
   * убрать `backup` из перечня прав и конфигурации;
   * отметить миграцию `005_remove_backup_right.sql` и отсутствие `pg_dump` в
     приложении;
   * описать, что очистка сеансов и предпросмотров остаётся в `internal/system`.
7. Проверить поиском, что в коде, шаблонах, OpenAPI и документации не осталось
   упоминаний удалённого функционала. Упоминания в файлах планов допустимы.

### Проверка

```sh
go test ./...
go vet ./...
make lint
make build
```

При наличии базы:

```sh
SIM_TEST_DATABASE_URL='...' go test ./internal/dbtest -count=1
```

### Результат шага

Код, API, интерфейс и документация описывают единый порядок: приложение не
запускает резервное копирование, страница «Система» доступна только
администратору, откат импорта использует существующие права, а копии БД
создаются внешними средствами на сервере PostgreSQL.

## Итоговые критерии готовности

* В приложении нет `pg_dump`, `BACKUP_DIR`, `BACKUP_TIME`, `PRE_IMPORT_BACKUP`
  и `PG_DUMP`.
* Нет маршрута `POST /api/backup` и команды `sim-register backup`.
* Нет автоматической копии перед импортом и запланированного копирования.
* Очистка просроченных сеансов и предпросмотров работает в `internal/system`.
* Страница «Система» и `GET /api/system` доступны только администратору.
* Права `backup` нет; откат импорта требует полного охвата и прав `import`,
  `edit`, `archive`, `icc`.
* Из миграций и существующих ролей удалено право `backup`.
* `deploy/sim-register.service` не содержит каталога копий и лишних
  `ReadWritePaths`.
* `README.md`, `docs/Install.md`, `docs/Guide.md`, `docs/Architecture.md`,
  `docs/openapi.yaml` и `AGENTS.md` не описывают удалённые возможности.
* Проходят `go test ./...`, `go vet ./...`, `make lint`, `make build` и
  интеграционные тесты с `SIM_TEST_DATABASE_URL`.
