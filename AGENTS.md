# AGENTS.md

## Layout and entrypoints
- Go module `registry3` (Go 1.27.5). Root `package main` (`main.go`, `service_*.go`) only wires CLI commands, config, startup and Windows service; all other code lives under `internal/`.
- `internal/core` holds request context (`Req`), `Actor`, `Problem`/panic helpers, shared DB handle (`DB`), transaction/audit/query helpers and counters.
- `internal/config` parses `sim.conf` and reads env settings. `internal/server` has `Connect`, `Migrate`, `Serve` and the HTTP `Handler` (routes are switched in `handle()`); it imports all domain packages.
- Domain packages: `internal/auth` (login/sessions/OTP/LDAP/users/roles/bootstrap), `internal/cards` (13 card fields/validation/query/catalog/history/Excel export), `internal/imports` (Excel preview/apply/undo/reports/from-v2), `internal/backups` (backup dump/system/scheduler). Domain handlers are functions taking `*core.Req` (e.g. `cards.Save(q)`), since methods cannot be defined on types from another package.
- `main.go` embeds `ui/dist`, `migrations`, and `docs/openapi.yaml` via `//go:embed` and passes the `embed.FS` into `server.Serve`/`server.Migrate`. Server changes that touch static files or migrations require rebuilding the binary; there are no runtime asset files.
- UI source is under `ui/src/`: `main.tsx`/`App.tsx` are the entry and top-level providers/switch; `api/` holds the fetch client and typed domain requests (components/pages never call `fetch` directly); `domain/` holds shared types, card fields/sets and permissions; `state/` holds `AuthContext` and `ToastContext`; `hooks/` holds shared data/theme hooks; `components/` holds shared UI plus `layout/` (`AppShell`, `Sidebar`, `Topbar`, `navigation`); `auth/` holds login and account dialogs; `pages/` holds top-level pages and their subcomponents/state (`registry/`, `import/`, `admin/`); `utils/` holds formatting helpers; `styles/app.css` is the single stylesheet. `ui/index.html` is the HTML entry. UI build outputs `index.html`, `app.js`, `app.css`, and `*.woff2` into `ui/dist/` (all gitignored except `.gitkeep`) — never hand-edit generated files and always build the UI before `go build`/before committing UI changes.
- Runtime needs PostgreSQL 14+ with `pg_trgm`, and `pg_dump` matching the server major version.

## Commands
- UI lint + typecheck + bundle: `(cd ui && npm ci && npm run lint && npm run build)`. `npm run lint` uses ESLint flat config (`ui/eslint.config.mjs`) with warnings treated as errors; `npm test` alone is only `tsc` (does not update `ui/dist/`).
- Go unit tests (no DB needed): `go test ./...`; single: `go test ./... -run TestValidation`. Also `go vet ./...`.
- Format and lint Go (golangci-lint v2 config in `.golangci.yml`): `golangci-lint fmt` (gofmt + goimports), `golangci-lint run ./...`.
- Lint SQL (config in `.sqlfluff`, PostgreSQL dialect): `sqlfluff lint migrations deploy/Create.sql`; fix with `sqlfluff fix migrations deploy/Create.sql`. Also run by `make lint` (`SQLFLUFF=/path/to/sqlfluff` override supported).
- Binaries go to `build/` (gitignored): `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o build/sim-register .`; Windows: same with `GOOS=windows` and output `build/SimRegister.exe`.
- Rebuild UI before producing a binary whenever `ui/` changed, since the binary embeds `ui/dist/`. `make build` / `make build-windows` do this automatically (`ui` target installs deps if missing and runs `npm run build`). Go itself has no pre-build hook; always use `make build` or run `(cd ui && npm run build)` before `go build`.
- No CI config exists.

## Integration tests
- `tests/*.py` are not unit tests and are not safe against real data: they mutate a freshly initialized database.
- Prerequisites: Python 3 with `httpx` and `openpyxl`; a disposable server initialized with `init`, where `TEST_PASSWORD` is the admin password and `TEST_URL` is its origin without a trailing slash.
- Run `python tests/smoke.py` first, then `python tests/access.py` against the same fresh instance. `tests/bench.py` requires a separate empty database whose name starts with `bench`, plus working `psql`/`pg_dump` and the same `TEST_*` variables.
- Every `internal/` package has DB-free unit tests: card validation/ImportIPv4, config parsing, core request helpers, auth password/OTP/throttle, backup locking/failure, import permission gates, and server static/security routing. There is no Go HTTP+DB integration harness.

## Runtime and config gotchas
- On startup the process `chdir`s to the executable's directory and reads `sim.conf` there (or the path in `SIM_CONFIG`). Format is `KEY=VALUE` lines, no quotes; existing environment variables win over the file.
- CLI subcommands: `init`, `migrate`, `from-v2`, `backup`, `audit-restore`. `init` runs migrations then bootstrap; it needs `INIT_PASSWORD` and creates `admin` only when `staff` is empty.
- Server refuses to start unless an enabled `Администратор` exists (run `init` first). It serves HTTP only (no TLS). Default `LISTEN=127.0.0.1:38764`; behind a reverse proxy set `PUBLIC_URL` to the external HTTP origin and `TRUST_PROXY=1` when the proxy is on another host.
- DB config comes from `PG*` env vars (`server.Connect()` plus `lib/pq`). Defaults include `DB_POOL=20`, `PASS_MIN=12`, `BACKUP_DIR=backups`, `BACKUP_TIME=02:00`.
- Migrations are embedded goose SQL files in `migrations/NNN_*.sql`; add new numbered migrations rather than editing released ones.
- `deploy/` contains native deployment templates (`sim-register.service`, `register-service.ps1`), `Create.sql` and `sim.conf.example`; Prometheus/Grafana examples live in `docs/monitoring/`. Never commit `sim.conf`.

## API and domain conventions
- User-facing strings (UI, API errors, audit actions, Excel headers, statuses, roles) are Russian; preserve wording when editing existing flows.
- `internal/cards/cards.go` defines the 13 card fields as parallel `Fields` (Russian headers), `cols` (DB columns), and `Row` indices. Schema changes must stay aligned across migrations, validation, import/export, OpenAPI (`docs/openapi.yaml`), and UI.
- API lives under `/api/`. Every mutating (non-GET) request must send `X-Registry: 3` and either no `Origin` or the exact expected origin; POST `/api/login` is the only unauthenticated route.
- Handlers use panic/recover with `core.Problem{Code, Msg}`; `handle()` maps PostgreSQL constraint/serialization errors to 409/400. Writes use `q.Begin()` (sets `app.actor`/`app.ip`, which DB audit triggers read via `current_setting`), stay transactional, and record `q.Audit()` in the same transaction.
- `audit_log` is intentionally protected by a trigger against UPDATE/DELETE/TRUNCATE; do not weaken it.
- Excel import is staged: `/api/preview` (`stage=headers`, then mapping/mode; saved in `previews`) → `/api/apply` → `/api/undo`. Pre-import backups are controlled by `PRE_IMPORT_BACKUP` (default on); undo is rejected after subsequent edits.
