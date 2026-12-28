# SIM Register

> Сетевой реестр SIM-карт для корпоративной сети: один сервер на Go и
> PostgreSQL, доступ пользователей через браузер.

Сервер обслуживает рабочие места по HTTP, отдаёт встроенный веб-интерфейс и API.
Клиентам не нужны клиент PostgreSQL или дополнительные программы — только
современный браузер. Статические файлы интерфейса, SQL-миграции и OpenAPI
встроены в исполняемый файл.

## Возможности

- **Реестр SIM-карт** — 13 полей карточки, уникальные номер и ICC, история
  назначений, массовая правка, защита от конфликтующих изменений.
- **Поиск и фильтры** — полнотекстовый поиск по всем полям, условия по столбцам,
  сортировка, настройка видимых и закреплённых колонок.
- **Импорт и экспорт Excel** — предпросмотр, отчёты о дубликатах и ошибках,
  применение пакетом, откат импорта, выгрузка до 100 000 строк.
- **Доступ** — роли и права, ограничение по подразделениям, локальные учётные
  записи и LDAP/LDAPS, управление сеансами, TOTP.
- **Аудит и обслуживание** — журнал действий, состояние системы для
  администратора, метрики Prometheus и панель Grafana. Резервное копирование
  выполняет администратор PostgreSQL на сервере БД.
- **Единый исполняемый файл** — веб-интерфейс React/TypeScript собирается
  заранее и встраивается в бинарник Go.

## Требования

| Компонент | Требования |
| --- | --- |
| Сервер | Linux x86-64 или Windows Server x86-64 |
| База данных | PostgreSQL 14+ с расширением `pg_trgm` |
| Клиент | Современный браузер |
| Сборка из исходников | Go 1.27.5, Node.js с npm |

Приложению `pg_dump` не нужен. Программа не запускает утилиты копирования и не
хранит файлы резервных копий. Копии базы создаёт администратор PostgreSQL на
сервере БД внешними средствами.

Поддержка PostgreSQL 14 завершена 12 ноября 2026 года. Для новой эксплуатации
согласуйте с администратором БД поддерживаемую версию и проверьте её на копии
базы.

## Быстрый старт из исходников

Подготовьте базу данных и конфигурацию:

```sh
make build
psql -h 127.0.0.1 -p 5432 -U postgres -d postgres -W -f deploy/Create.sql
cp deploy/sim.conf.example build/sim.conf
# Укажите в build/sim.conf параметры PostgreSQL
```

Запустите сервер:

```sh
./build/sim-register
```

Сервер применит встроенные миграции при старте. По умолчанию он доступен
только локально по адресу <http://127.0.0.1:38764/>. Откройте этот адрес в
браузере. На странице «Первичная настройка» задайте произвольные логин и
пароль и нажмите «Создать администратора». Затем на странице «Вход в систему»
войдите с созданным логином и паролем. При необходимости смените пароль через
пункт «Смена пароля» в профиле и создайте запасного администратора.

Для Windows используйте сборку `make build-windows` и файл
`build/SimRegister.exe`. Программа читает `sim.conf` из папки, в которой
находится исполняемый файл.

## Основные команды

| Команда | Назначение |
| --- | --- |
| `./build/sim-register` | Запуск сервера (миграции применяются автоматически при старте) |
| `./build/sim-register audit-restore` | Очистка сеансов и предпросмотров, запись факта восстановления |
| `./build/sim-register version` | Показ версии приложения без `sim.conf` и БД |

## Разработка

```sh
make test          # Go-тесты
make lint          # ESLint, go vet, sqlfluff, yamllint, markdownlint
make yaml-lint     # yamllint
make md-lint       # markdownlint
make build         # интерфейс + сервер Linux
make build-windows # интерфейс + сервер Windows
make publish       # комплект для Linux и Windows в build/publish/
make publish PLATFORM=linux   # только Linux
make publish PLATFORM=windows # только Windows
make clean         # удалить сборки
```

Цели `make` (`build`, `build-windows`, `publish`) читают версию из `version.txt`
и встраивают её в бинарник через `-ldflags -X`. Без `make` (через `go build`)
версия равна `dev`.

После изменений в `ui/` обязательно пересоберите интерфейс: `ui/dist`
встраивается в бинарник при сборке.

### Непрерывная интеграция

Файл `.github/workflows/ci.yml` запускает проверки на pull request, push в
`master` и вручную через `workflow_dispatch`. CI выполняет:

- Go unit-тесты `go test ./... -count=1`;
- `golangci-lint run ./...`;
- `sqlfluff lint migrations deploy/Create.sql`, `yamllint .` и
  `markdownlint-cli2 '**/*.md'`;
- `npm ci`, `npm run lint` и `npm run build` в каталоге `ui/`.

Интеграционные тесты `internal/dbtest` в CI пропускаются, так как
`SIM_TEST_DATABASE_URL` не задан. Для локального запуска этих тестов задайте
`SIM_TEST_DATABASE_URL`.

Основные каталоги:

| Путь | Содержимое |
| --- | --- |
| `main.go`, `service_*.go` | Точка входа, CLI и служба Windows |
| `internal/` | Сервер, работа с карточками, импортом, доступом и состоянием системы |
| `ui/` | Исходники и сборка веб-интерфейса |
| `migrations/` | SQL-миграции Goose |
| `deploy/` | Шаблоны `sim.conf`, `Create.sql`, systemd и Windows-службы, шаблон импорта `Template.xlsx` |
| `docs/` | Документация, OpenAPI и примеры мониторинга |
| `licenses/` | Лицензии сторонних компонентов и их индекс |

## Лицензии

Исходный код SIM Register распространяется под лицензией
[Apache License 2.0](LICENSE). Copyright 2026 Anton Zavedeev, Sergei Mukhin.
Лицензии сторонних компонентов находятся в каталоге
[`licenses/`](licenses/README.md). Команда `make publish` включает `LICENSE`,
`NOTICE` и каталог `licenses/` в комплект поставки.

## Версионирование и выпуск

Приложение использует семантическое версионирование
[SemVer](https://semver.org/lang/ru/) в формате `MAJOR.MINOR.PATCH`. Единый
источник версии — файл `version.txt` в корне репозитория. Цели `make` встраивают
это значение в бинарник.

Проверьте встроенную версию командой `version`:

```sh
./build/sim-register version   # после сборки через make build
./sim-register version         # из каталога дистрибутива Linux
```

Команда печатает `SIM Register <версия>` и работает без `sim.conf` и PostgreSQL.
В интерфейсе версия показана в разделе «Система» на странице «Состояние системы»
в поле «Версия приложения». Раздел доступен только администратору.

### Conventional Commits

Оформляйте все коммиты по правилам
[Conventional Commits](https://www.conventionalcommits.org/ru/). Формат
сообщения: `<тип>: <описание>` или `<тип>(<область>): <описание>`. Пишите тип
строчными латинскими буквами. Для несовместимых изменений добавляйте `!` перед
двоеточием. Вместо `!` можно указать в конце сообщения отдельный абзац
`BREAKING CHANGE: <описание>`.

| Тип коммита | Назначение | Изменение версии release-please |
| --- | --- | --- |
| `feat` | новая функция | увеличивает `MINOR` (`0.1.0` → `0.2.0`) |
| `fix` | исправление ошибки | увеличивает `PATCH` (`0.1.0` → `0.1.1`) |
| `feat!`, `fix!`, `BREAKING CHANGE:` | несовместимое изменение | увеличивает `MINOR` до `1.0.0`, а с `1.0.0` — `MAJOR` |
| `docs`, `chore`, `refactor`, `test`, `build`, `ci` | прочие изменения | сами по себе не инициируют выпуск |

Примеры корректных сообщений:

```text
feat: add card filter by department
fix(auth): check session expiry on each request
refactor!: rename system status response fields
```

До версии `1.0.0` несовместимые изменения увеличивают `MINOR`, а не `MAJOR`. Это
задаёт параметр `bump-minor-pre-major: true` в `release-please-config.json`.

### Выпуск через release-please

Выпуск выполняет release-please через GitHub Actions. Workflow описан в файле
`.github/workflows/release-please.yml` и использует действие
`googleapis/release-please-action@v4`. Он запускается при отправке коммитов в
ветку `master` и вручную через `workflow_dispatch`.

Файл `CHANGELOG.md` и теги `v<версия>` создаёт release-please. GitHub Release
также создаёт release-please. Не создавайте релизные теги вручную. Не меняйте
`version.txt` и `CHANGELOG.md` вручную.

В PR на выпуск release-please обновляет:

- `version.txt` (стратегия `release-type: "simple"`);
- `ui/package.json` (`$.version`);
- `ui/package-lock.json` (`$.version` и `$.packages[""].version`);
- `docs/openapi.yaml` (`$.info.version`).

Параметры выпуска заданы в `release-please-config.json` и
`.release-please-manifest.json`. Начальная версия первого выпуска — `0.1.0`
(`initial-version`).

Перед первым выпуском один раз включите настройку «Allow GitHub Actions to
create and approve pull requests». Она находится в `Settings` → `Actions` →
`General` → `Workflow permissions` в настройках репозитория GitHub.

Порядок выпуска:

1. Влейте изменения в ветку `master` коммитами Conventional Commits.
2. Дождитесь завершения workflow `release-please` в GitHub Actions.
3. Откройте release PR, созданный release-please.
4. Проверьте `CHANGELOG.md` и `version.txt` в этом PR.
5. Сверьте версию в `ui/package.json` и `docs/openapi.yaml` с `version.txt`.
6. Влейте release PR в ветку `master`.
7. Убедитесь, что release-please создал тег `v<версия>` и GitHub Release.
8. Проверьте значение новой версии для `"."` в `.release-please-manifest.json`.

Если вы отправите новые коммиты в `master` до слияния release PR, release-please
обновит этот PR автоматически. Для первого выпуска проверьте тег `v0.1.0`,
GitHub Release и значение `0.1.0` в `.release-please-manifest.json`. Для сборки
пакетов поставки переключитесь на созданный тег. Затем выполните `make publish`.

## Документация

- [Руководство пользователя](docs/Guide.md) — работа с реестром, импортом и
  справочниками.
- [Установка и эксплуатация](docs/Install.md) — установка, настройка сети,
  обслуживание БД и мониторинг.
- [Архитектура и безопасность](docs/Architecture.md) — устройство данных,
  границы доступа и ограничения.
- [OpenAPI](docs/openapi.yaml) — описание API; также доступно с работающего
  сервера по `/openapi.yaml`.
- [Мониторинг](docs/monitoring/) — примеры конфигурации Prometheus и Grafana.

## Безопасность

Приложение работает только по HTTP и не принимает TLS-соединения. По умолчанию
оно слушает `127.0.0.1`. Для доступа из сети разрешайте только доверенные
подсети либо используйте обратный прокси с TLS и настройками `PUBLIC_URL` и
`TRUST_PROXY=1`. Не публикуйте порт приложения напрямую в интернет.

Файл `sim.conf` содержит пароль пользователя БД — не добавляйте его в
репозиторий и ограничьте права на чтение. Перед вводом в эксплуатацию
согласуйте с администратором БД порядок внешнего резервного копирования.
Проверьте восстановление копии на отдельной базе.
