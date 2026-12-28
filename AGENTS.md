# AGENTS.md

## Layout and entrypoints
- Go module `github.com/anton-dev-telecom/sim-registry` (Go 1.27.5). Root `package main` (`main.go`, `service_*.go`) only wires CLI commands, config, startup and Windows service; all other code lives under `internal/`.
- `internal/core` holds `Actor`, `Problem` with `Error`/`HTTPStatus`, `MapError`/`ToProblem`/`FromError`, shared DB handle (`DB`), `InTx` transaction/audit helper (`TxSession`, `WriteAudit`, sets `app.actor`/`app.ip`), counters and CLI panic helpers (`Check`/`Fail`/`Require`). It must not import `net/http`.
- `internal/config` parses `sim.conf` and reads env settings. `internal/httpapi` contains transport helpers independent of domain packages: JSON decoding with body limit, JSON/text/error responses, `HandlerFunc`→`http.Handler` adapter, error mapper types and middleware (security headers, body limit, panic recovery).
- `internal/server` has `Connect`, `Migrate`, `Serve`, the HTTP `Handler` built on `http.ServeMux` with method+path patterns, application middleware (counters, client IP, `X-Registry`/`Origin`, auth session middleware) and HTTP handlers/DTOs in `auth.go`, `cards.go`, `imports.go`, `backups.go` and `*_handlers.go`; it imports domain packages and maps returned errors via `core.MapError`. Unknown paths return 404 and known paths with an unsupported method return 405.
- Domain packages are HTTP-free services with typed inputs/results and `error`: `internal/auth` (login/sessions/OTP/LDAP/users/roles/bootstrap), `internal/cards` (13 card fields/validation/query/catalog/history/Excel export), `internal/imports` (Excel preview/apply/undo/reports), `internal/backups` (backup dump/system/scheduler). They do not use `*core.Req`, `http.ResponseWriter` or `net/http`.
- `main.go` embeds `ui/dist`, `migrations`, and `docs/openapi.yaml` via `//go:embed` and passes the `embed.FS` into `server.Serve`/`server.Migrate`. Server changes that touch static files or migrations require rebuilding the binary; there are no runtime asset files.
- UI source is under `ui/src/`: `main.tsx`/`App.tsx` are the entry and top-level providers/switch; `api/` holds the fetch client and typed domain requests (components/pages never call `fetch` directly); `domain/` holds shared types, card fields/sets and permissions; `state/` holds `AuthContext` and `ToastContext`; `hooks/` holds shared data/theme hooks; `components/` holds shared UI plus `layout/` (`AppShell`, `Sidebar`, `Topbar`, `navigation`); `auth/` holds login and account dialogs; `pages/` holds top-level pages and their subcomponents/state (`registry/`, `import/`, `admin/`); `utils/` holds formatting helpers; `styles/app.css` is the single stylesheet. `ui/index.html` is the HTML entry. UI build outputs `index.html`, `app.js`, `app.css`, and `*.woff2` into `ui/dist/` (all gitignored except `.gitkeep`) — never hand-edit generated files and always build the UI before `go build`/before committing UI changes.
- Runtime needs PostgreSQL 14+ with `pg_trgm`, and `pg_dump` matching the server major version.

## Commands
- UI lint + typecheck + bundle: `(cd ui && npm ci && npm run lint && npm run build)`. `npm run lint` uses ESLint flat config (`ui/eslint.config.mjs`) with warnings treated as errors; `npm test` alone is only `tsc` (does not update `ui/dist/`).
- Go unit tests (no DB needed): `go test ./...`; single: `go test ./... -run TestValidation`. Also `go vet ./...`.
- Format and lint Go (golangci-lint v2 config in `.golangci.yml`): `golangci-lint fmt` (gofmt + goimports), `golangci-lint run ./...`.
- Lint SQL (config in `.sqlfluff`, PostgreSQL dialect): `sqlfluff lint migrations deploy/Create.sql`; fix with `sqlfluff fix migrations deploy/Create.sql`. Also run by `make lint` (`SQLFLUFF=/path/to/sqlfluff` override supported).
- Lint Markdown (config in `.markdownlint-cli2.yaml`; `AGENTS.md` is ignored): `markdownlint-cli2 '**/*.md'`. Also run by `make lint` (`MDLINT=/path/to/markdownlint-cli2` override supported).
- Binaries go to `build/` (gitignored): `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o build/sim-register .`; Windows: same with `GOOS=windows` and output `build/SimRegister.exe`.
- Rebuild UI before producing a binary whenever `ui/` changed, since the binary embeds `ui/dist/`. `make build` / `make build-windows` do this automatically (`ui` target installs deps if missing and runs `npm run build`). Go itself has no pre-build hook; always use `make build` or run `(cd ui && npm run build)` before `go build`.
- No CI config exists.

## Integration tests
- `tests/*.py` are not unit tests and are not safe against real data: they mutate a freshly initialized database.
- Prerequisites: Python 3 with `httpx` and `openpyxl`; a disposable server initialized with `init`, where `TEST_PASSWORD` is the admin password and `TEST_URL` is its origin without a trailing slash.
- Run `python tests/smoke.py` first, then `python tests/access.py` against the same fresh instance. `tests/bench.py` requires a separate empty database whose name starts with `bench`, plus working `psql`/`pg_dump` and the same `TEST_*` variables.
- `internal/dbtest` contains Go integration tests for PostgreSQL. Create a separate test database. Install the `pg_trgm` extension in this database. Set `SIM_TEST_DATABASE_URL` to the connection URL. Run `SIM_TEST_DATABASE_URL='postgresql://user:password@127.0.0.1:5432/testdb?sslmode=disable' go test ./internal/dbtest -count=1`. Each test creates a unique schema. Each test drops its schema after the test. Do not run these tests against production data. Without `SIM_TEST_DATABASE_URL`, the tests skip.
- Every other `internal/` package has DB-free unit tests: card validation/ImportIPv4, config parsing, core error mapping/`InTx` transactions, HTTP helpers/middleware, auth password/OTP/throttle, backup locking/failure, import permission gates, architecture import boundaries (`net/http`/legacy absence), and server routing/handlers with stub DB/services.

## Runtime and config gotchas
- On startup the process `chdir`s to the executable's directory and reads `sim.conf` there (or the path in `SIM_CONFIG`). Format is `KEY=VALUE` lines, no quotes; existing environment variables win over the file.
- CLI subcommands: `init`, `migrate`, `backup`, `audit-restore`. `init` runs migrations then bootstrap; it needs `INIT_PASSWORD` and creates `admin` only when `staff` is empty.
- Server refuses to start unless an enabled `Администратор` exists (run `init` first). It serves HTTP only (no TLS). Default `LISTEN=127.0.0.1:38764`; behind a reverse proxy set `PUBLIC_URL` to the external HTTP origin and `TRUST_PROXY=1` when the proxy is on another host.
- DB config comes from `PG*` env vars (`server.Connect()` plus `lib/pq`). Defaults include `DB_POOL=20`, `PASS_MIN=12`, `BACKUP_DIR=backups`, `BACKUP_TIME=02:00`.
- Migrations are embedded goose SQL files in `migrations/NNN_*.sql`; add new numbered migrations rather than editing released ones.
- `deploy/` contains native deployment templates (`sim-register.service`, `register-service.ps1`), `Create.sql` and `sim.conf.example`; Prometheus/Grafana examples live in `docs/monitoring/`. Never commit `sim.conf`.

## Documentation
- Write documentation and instructions in the ASD-STE100 Simplified Technical English style: short sentences (no more than 20 words for procedures and 25 for descriptions), active voice, imperative mood for steps, one instruction per sentence, consistent terminology, and simple wording. Preserve exact Russian UI labels and user-facing strings.

## API and domain conventions
- User-facing strings (UI, API errors, audit actions, Excel headers, statuses, roles) are Russian; preserve wording when editing existing flows.
- `internal/cards/cards.go` defines the 13 card fields as parallel `Fields` (Russian headers), `cols` (DB columns), and `Row` indices. Schema changes must stay aligned across migrations, validation, import/export, OpenAPI (`docs/openapi.yaml`), and UI.
- API lives under `/api/`. Sessions use the `sim_session` cookie. Every mutating (non-GET) request must send `X-Registry: sim` and either no `Origin` or the exact expected origin; POST `/api/login` is the only unauthenticated route.
- HTTP handlers and domain services return `error` explicitly (normally `core.Problem{Code, Msg}` or normalized DB errors); `httpapi.Adapter` + `core.MapError` map PostgreSQL constraint/serialization errors to 409/400 and unknown errors to a safe 500 in `text/plain`. Panic/recover is only a defensive safety net (middleware and `InTx` rollback), not the normal error mechanism. Writes use `core.InTx` (sets `app.actor`/`app.ip`, which DB audit triggers read via `current_setting`), stay transactional, and record audit via `TxSession.Audit`/`TxSession.SetAction` in the same transaction. CLI/startup paths (`main.go`, `server.Connect/Migrate/Serve`, `auth.Bootstrap`, `backups.Schedule`/`MakeBackup`) may still use `core.Check`/`core.Fail`.
- `audit_log` is intentionally protected by a trigger against UPDATE/DELETE/TRUNCATE; do not weaken it.
- Excel import is staged: `/api/preview` (`stage=headers`, then mapping/mode; saved in `previews`) → `/api/apply` → `/api/undo`. Pre-import backups are controlled by `PRE_IMPORT_BACKUP` (default on); undo is rejected after subsequent edits.
