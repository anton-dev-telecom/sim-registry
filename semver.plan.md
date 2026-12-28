# План версионирования SIM Register 0.1.0

Цель: перейти на SemVer `0.1.0`, настроить `release-please`, убрать
выдуманные версии 2.0/3.0 и их технические следы.

Общие правила:

* Каждый шаг выполняется отдельным коммитом в Conventional Commits.
* `semver.plan.md` не входит в коммиты и не удаляется.
* Перед каждым коммитом запускайте форматирование Go:
  `golangci-lint fmt`.
* Каждый шаг заканчивается проверкой:
  `make lint`, `make test`, `make build`, `golangci-lint run ./...`.
* Если шаг меняет только документацию, `make build` всё равно запускается
  для проверки встроенных ресурсов.
* После проверки рабочее дерево должно содержать только изменения шага
  (и неотслеживаемый `semver.plan.md`).

Перед первым шагом выполните базовую проверку без коммита:

```sh
make lint
make test
make build
git status --short
```

## Шаг 1. Удалить перенос из версии 2.0

Коммит: `refactor: remove legacy v2 migration`

Изменения:

* Удалить команду `from-v2` из `main.go` и сообщение об использовании.
* Удалить `imports.FromV2` из `internal/imports/imports.go` и лишние
  импорты, если они станут неиспользуемыми.
* Убрать упоминания `from-v2` из `internal/core/core.go`, `README.md`,
  `docs/Architecture.md`, `docs/Install.md`, `AGENTS.md`.
* Удалить из `docs/Install.md` раздел «Перенос данных из версии 2.0» и
  ссылки на него.
* Обновить тесты, если они ссылаются на удалённую команду.

Проверка:

```sh
grep -rnE 'from-v2|FromV2' . --exclude-dir=.git --exclude=semver.plan.md
make lint
make test
make build
golangci-lint run ./...
```

Ожидается: `grep` не находит совпадений, все проверки зелёные.

## Шаг 2. Убрать версии 2.0/3.0 из названий и метаданных

Коммит: `refactor: remove legacy product version labels`

Изменения:

* `ui/src/components/Brand.tsx`: заменить «Реестр SIM 3.0» на
  «Реестр SIM», обновить JSDoc.
* `README.md`: заголовок «SIM Register 3.0» заменить на «SIM Register»,
  обновить описание переноса и упоминания «3.0».
* `docs/Guide.md`, `docs/Install.md`: убрать «3.0» из названия продукта и
  переписать абзац про «поля версии 2.0/3.0» нейтрально.
* `docs/Architecture.md`: убрать ссылки на поколение 3.0, если остались.
* `deploy/sim-register.service`: `Description=SIM Register`.
* `deploy/register-service.ps1`: `DisplayName 'SIM Register'`.
* `internal/server/server.go`: лог запуска «SIM Register» без номера
  (версия будет добавлена в шаге 4).
* `docs/monitoring/grafana.json`: заголовок «Реестр SIM».
* `ui/package.json` и `ui/package-lock.json`: версия `0.1.0`.
* `docs/openapi.yaml`: `info.version: 0.1.0`. Поле `openapi: 3.0.3`
  оставить без изменений: это версия спецификации OpenAPI.

Проверка:

```sh
grep -rnE 'SIM Register 3|Реестр SIM 3|3\.0\.0|версии 2|версия 3' \
  README.md docs deploy internal ui/src ui/package.json \
  --exclude=grafana.json
make lint
make test
make build
golangci-lint run ./...
```

Ожидается: остались только технические версии зависимостей и
`openapi: 3.0.3`; все проверки зелёные.

## Шаг 3. Переименовать технические идентификаторы с версией 3

Коммит: `refactor: rename versioned internal identifiers`

Изменения:

* Go-модуль: заменить `registry3` на
  `github.com/anton-dev-telecom/sim-registry` в `go.mod`, всех импортах,
  тестах архитектуры и `AGENTS.md`.
* Cookie сеанса: в `internal/auth/session.go` изменить `CookieName` на
  `sim_session`. Обновить комментарии, тесты, `docs/Architecture.md`,
  `docs/openapi.yaml` и `AGENTS.md`.
* Заголовок API: в `internal/server/middleware.go` заменить значение
  `X-Registry` с `"3"` на `"sim"`. Вынести значение в константу, если это
  не нарушает стиль файла. Обновить `ui/src/api/client.ts`, тесты Go,
  `tests/*.py`, все `enum` и описания в `docs/openapi.yaml`, `AGENTS.md`.
* Мониторинг: в `docs/monitoring/prometheus.yml` заменить job `sim3` на
  `sim-registry` и файл токена на `/etc/prometheus/sim-registry.token`.
  В `docs/monitoring/grafana.json` обновить селектор `job`.
* Проверить остальные упоминания `sim3` и `registry3` в документации.

Проверка:

```sh
grep -rnE 'registry3|sim3' . --exclude-dir=.git --exclude=semver.plan.md
make lint
make test
make build
golangci-lint run ./...
```

Ожидается: старых идентификаторов нет, все проверки зелёные.

## Шаг 4. Встроить и показать версию приложения

Коммит: `feat: embed and display application version`

Изменения:

* Добавить `version.txt` с содержимым `0.1.0`.
* Создать пакет `internal/version` с переменной `Version = "dev"`.
* `Makefile`: читать версию из `version.txt` и передавать её во всех целях
  сборки через
  `-ldflags "-s -w -X github.com/anton-dev-telecom/sim-registry/internal/version.Version=$(VERSION)"`.
* `main.go`: обработать команду `version` до `loadConfig`, чтобы она не
  требовала `sim.conf` и PostgreSQL. Команда печатает
  `SIM Register <версия>`. Добавить `version` в список команд.
* `internal/server/server.go`: писать версию в лог запуска.
* `internal/backups/backups.go`: добавить `AppVersion` в `SystemStatus` и
  заполнять его из `internal/version`.
* `internal/server/backups.go`: добавить поле `appVersion` в JSON ответа
  `GET /api/system` и обновить комментарии.
* Обновить тесты сервиса и HTTP-обработчика для нового поля.
* `ui/src/domain/types.ts`: добавить `appVersion` в `SystemData`.
* `ui/src/pages/SystemPage.tsx`: показать версию приложения рядом с
  версией PostgreSQL.
* `docs/openapi.yaml`: описать поле `appVersion` в ответе `/api/system`.
* `docs/Guide.md`: обновить описание страницы «Состояние системы».
* `README.md`: добавить команду `version` в таблицу команд и упомянуть
  `version.txt` как источник версии.
* `AGENTS.md`: обновить список CLI-команд и описание процесса сборки.

Проверка:

```sh
grep -rnE 'version\.txt|AppVersion|appVersion' \
  Makefile main.go internal ui/src docs README.md AGENTS.md
make lint
make test
make build
./build/sim-register version
golangci-lint run ./...
```

Ожидается: команда печатает `SIM Register 0.1.0` без `sim.conf` и БД;
все проверки зелёные.

## Шаг 5. Настроить release-please

Коммит: `chore: configure release-please`

Изменения:

* Добавить `release-please-config.json`:
  * пакет `"."` с `release-type: "simple"`;
  * `initial-version: "0.1.0"` для первого релиза;
  * `bump-minor-pre-major: true`;
  * `extra-files` для `ui/package.json` (`$.version`),
    `ui/package-lock.json` (`$.version` и
    `$.packages[""].version`) и `docs/openapi.yaml`
    (`$.info.version`);
  * не задавать `bootstrap-sha`: первый changelog собирается из всей
    истории Conventional Commits.
* Добавить `.release-please-manifest.json` с содержимым `{}`.
* Добавить `.github/workflows/release-please.yml` с запуском на `push` в
  `master` и `workflow_dispatch`, правами `contents: write`,
  `pull-requests: write`, `issues: write` и действием
  `googleapis/release-please-action@v4`.
* Добавить `CHANGELOG.md` в `ignores` файла `.markdownlint-cli2.yaml`:
  файл генерируется release-please и может не соответствовать MD013.

Проверка:

```sh
cat version.txt
jq . release-please-config.json .release-please-manifest.json
make lint
make test
make build
golangci-lint run ./...
```

Ожидается: JSON корректен, версия `0.1.0`, все проверки зелёные.
После отправки коммитов включите в GitHub настройку «Allow GitHub Actions
to create and approve pull requests». Release Please создаст PR для
`0.1.0`; проверьте в PR `CHANGELOG.md`, `version.txt` и обновление
метаданных. После слияния появятся тег `v0.1.0` и GitHub Release.

## Шаг 6. Описать версионирование и процесс выпуска

Коммит: `docs: document versioning and release process`

Изменения:

* `README.md`: добавить раздел о SemVer, `version.txt`, команде `version`,
  правилах Conventional Commits и процессе выпуска через release-please.
  Указать, что `CHANGELOG.md` и теги создаёт release-please.
* `AGENTS.md`: добавить команды `version`, `make`-сборку с версией,
  требование Conventional Commits и порядок выпуска.
* `docs/Install.md` и `docs/Guide.md`: добавить проверку версии после
  установки и упоминание `./sim-register version`.
* Проверить, что в документации не осталось ссылок на удалённый перенос.

Проверка:

```sh
grep -rnE 'from-v2|SIM Register 3|Реестр SIM 3|sim3|registry3' \
  README.md docs deploy ui/src internal main.go AGENTS.md
make lint
make test
make build
golangci-lint run ./...
```

Ожидается: поиск пустой, все проверки зелёные. После слияния первого
release PR проверьте тег `v0.1.0`, GitHub Release и
`.release-please-manifest.json` со значением `0.1.0`.
