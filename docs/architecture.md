# 3x-ui — Architecture & Code Map

> Navigation map for contributors and AI coding agents (referenced from `CLAUDE.md`).
> Goal: jump to the right file in one hop instead of grepping the whole tree.
> Tracks the `main` branch — paths reflect the latest changes, so verify against the live
> tree rather than a pinned release (Go module `github.com/mhsanaei/3x-ui/v3`).
>
> **How to use this file:** read "Mental model" + "Request lifecycle" first, then
> use the **Symptom → File index** to locate work. Respect the **Layering rules**
> when adding code. Verify with the commands in **Build / Test / Lint**.

---

## 1. Mental model (the 30-second version)

3x-ui is a **web control panel for [Xray-core](https://github.com/XTLS/Xray-core)**. This fork
is a minimal single-node, VLESS-only build. The Go backend is the source of truth: it stores
inbounds/clients/settings in a DB, renders an Xray JSON config from that state, supervises the
Xray child process, and exposes a REST + WebSocket API. A React SPA (built by Vite, embedded
into the Go binary) is the UI. Signed-in OIDC users without admin rights see only its My VPN page.

Everything is launched from `main.go`:

| Server / process | Package                        | Purpose                                                     | Default port      |
| ---------------- | ------------------------------ | ----------------------------------------------------------- | ----------------- |
| **Panel**        | `internal/web`                 | Admin REST/WS API, the embedded SPA and its My VPN page     | 2053              |
| **Xray-core**    | supervised via `internal/xray` | The actual proxy engine; a child process, not Go code       | `inbounds[].port` |

The DB → Xray config pipeline is the key idea behind most of the complexity: inbounds/clients
live in the DB, and on every change the backend regenerates the Xray config and applies it,
preferring a _hot diff_ (live gRPC API mutation) over a full process restart. See §5.1.

---

## 2. Tech stack

**Backend (Go 1.27):**

- Web framework: **Gin** (`gin-gonic/gin`) + sessions (cookie store), gzip.
- ORM: **GORM** with **SQLite** (default) or **PostgreSQL** (`XUI_DB_TYPE=postgres`).
- Scheduler: **robfig/cron/v3** (seconds-precision) for all background jobs.
- Xray: **xtls/xray-core** vendored as a library; the panel talks to the running core over
  its **gRPC API** and also shells out to manage the process.
- Auth: local admin user (bcrypt, optional TOTP 2FA) and OIDC (**coreos/go-oidc**). i18n: **nicksnyder/go-i18n**.
- Misc: gorilla/websocket, gopsutil (system stats), go-qrcode, gotp (2FA TOTP).

**Frontend (`frontend/`):**

- **React 19** + **Ant Design 6** + **Vite 8** + **TypeScript**.
- Data layer: **TanStack Query** (`@tanstack/react-query`) over the native **Fetch API**; **Zod 4** schemas.
- Router: **react-router 8**. Charts: **uPlot** (`frontend/src/components/viz/Sparkline.tsx`). Editor: **CodeMirror 6**.
- **Build output goes to `internal/web/dist/`** (see `vite.config.js` → `outDir`) and is
  embedded into the Go binary with `go:embed`. Two HTML entries: `index.html` (panel SPA) and
  `login.html`. The Go server serves the SPA; there is no separate frontend deployment.

**Important:** the legacy Go-template UI and `web/assets/` are **gone**. All HTML/JS comes
from the embedded Vite `dist/`. Don't look for `.html` templates in `internal/web`.

---

## 3. Request lifecycle (follow the data)

### 3.1 Admin API request (e.g. "add a client")

```
Browser (React, fetch)
  → POST {basePath}/panel/api/...
    → Gin engine (internal/web/web.go: initRouter)
      → middleware chain: SecurityHeaders → MaxBodyBytes (10 MiB; importDB exempt)
                          → gzip → sessions("3x-ui")
                          → base-path/cache-control context → Localizer
                          → API routes add: CSRF
        → Controller (internal/web/controller/*.go)   // HTTP concerns only: bind, validate, respond
          → Service (internal/web/service/*.go)        // business logic + transactions
            → GORM → DB (internal/database)            // persistence
            → runtime.Runtime dispatch                 // apply to the local Xray
              → Local:  internal/xray (gRPC API or config regen + restart)
```

The controller layer is thin. **Business logic lives in services.** When something is wrong
with _behavior_, the bug is almost always in a service file, not a controller.

### 3.2 My VPN request (a signed-in person fetching their own profile)

```
Browser → GET {basePath}me, {basePath}me/api/profile, me/api/qr, me/api/devices
  → GET /panel/my-vpn serves the SPA shell to anyone signed in; /me redirects there
    (window.X_UI_IS_ADMIN decides which pages the sidebar and router offer)
  → internal/web/controller/me.go   (/me/api/* JSON for the signed-in identity)
    → service/panel/oidc_user.go    (OIDC user lookup) + service/device.go (their devices)

Sing-box import (no session): GET {basePath}p/<subId>/<slug>/{split,full}.json, or p/<subId>/singbox.json
  → me.go profileByToken            (empty 404 unless the subId is 16+ chars and the client may use the connection)
    → service/connection_profile.go (singbox.json = first enabled connection, split mode)
```

Sign-in itself is `internal/web/controller/oidc.go` (`/auth/oidc/{config,login,callback}`),
configured by the `XUI_OIDC_*` env vars read in `internal/web/service/panel/oidc_settings.go`.

### 3.3 Background work (cron jobs)

Scheduled in `internal/web/web.go` → `startTask()`. Each job is a struct in
`internal/web/job/`. Examples: poll Xray traffic every 5s, check client IP limits every 10s,
periodic traffic resets (hourly/daily/weekly/monthly). See §5.4.

---

## 4. Directory map (what lives where)

```
link/
├── main.go                     # Entry point: CLI (run / migrate / migrate-db / setting),
│                               #   bootstrap, signal handling, restart loop
├── go.mod / go.sum             # Go deps (module path ends in /v3)
│
├── internal/                   # ALL backend Go code (private packages)
│   ├── config/                 # Env-var config: paths, DB kind/DSN, log level, version
│   │                           #   Every XUI_* env var is read here (config.go)
│   ├── database/
│   │   ├── db.go               # InitDB: connect, AutoMigrate, seeders. DB hotspot.
│   │   ├── migrate_data.go     # SQLite → Postgres data copy (migrationModels list)
│   │   ├── dialect.go          # SQLite vs Postgres SQL differences
│   │   ├── dump_sqlite.go      # DB export/backup
│   │   └── model/              # **ALL GORM models** (model.go + node_client_ip.go (client IP
│   │                           #   entries), oidc_user.go). ⭐ Start here for data shape.
│   ├── tunnelmonitor/          # Optional tunnel health probe (XUI_TUNNEL_HEALTH_* env vars):
│   │                           #   HTTP probe (default Cloudflare trace); repeated failures
│   │                           #   trigger an Xray restart hook. Independent of panel settings.
│   ├── xray/                   # Xray-core integration (the proxy engine wrapper)
│   │   ├── process.go          # Spawn/supervise the Xray child process
│   │   ├── api.go              # gRPC client to a running Xray (add/remove user, stats)
│   │   ├── hot_diff.go         # ⭐ Compute minimal live changes to avoid full restart
│   │   ├── config.go           # Xray config object model
│   │   ├── inbound.go          # Inbound JSON shaping
│   │   ├── client_traffic.go   # ClientTraffic model (persisted as client_traffics)
│   │   ├── traffic.go          # Traffic type helpers
│   │   ├── log_writer.go       # Pipe Xray stdout/stderr into the panel logger
│   │   ├── dnsconf/            # Xray DNS config helpers
│   │   └── geodata/            # Browse geosite/geoip .dat: streaming protowire reader,
│   │                           #   cached category index, routing-token parsing (token.go)
│   │
│   ├── web/                    # The panel server
│   │   ├── web.go              # ⭐ Server bootstrap: initRouter (all routes) + startTask (all cron jobs)
│   │   ├── controller/         # HTTP handlers (thin). One file per resource:
│   │   │   ├── inbound.go      #   /panel/api/inbounds
│   │   │   ├── client.go       #   /panel/api/clients (CRUD + bulk + ips + onlines)
│   │   │   ├── server.go       #   /panel/api/server  (status, xray version, logs, DB import/export)
│   │   │   ├── setting.go      #   /panel/api/setting (panel settings)
│   │   │   ├── xray_setting.go #   /panel/api/xray    (raw Xray config editor, geodata)
│   │   │   ├── api.go          #   /panel/api gateway (session auth, CSRF wiring)
│   │   │   ├── index.go        #   login/logout/csrf/2FA
│   │   │   ├── oidc.go         #   /auth/oidc/* (config, login, callback)
│   │   │   ├── me.go           #   My VPN (page, profile, QR, sing-box config)
│   │   │   ├── spa.go          #   SPA fallback for /panel UI routes
│   │   │   └── websocket.go    #   WS upgrade endpoint
│   │   ├── service/            # ⭐⭐ Business logic. This is where most real work happens.
│   │   │   ├── inbound.go              # Inbound CRUD core
│   │   │   ├── inbound_node.go         # Local runtime lookup, online-client tracking
│   │   │   ├── inbound_traffic.go      # Per-client traffic accounting
│   │   │   ├── inbound_clients.go      # Client-within-inbound operations
│   │   │   ├── inbound_sublink.go      # Inbound-level share-link helpers
│   │   │   ├── inbound_migration.go    # Inbound schema/format migrations
│   │   │   ├── client_crud.go          # Client create/read/update/delete
│   │   │   ├── client_bulk.go          # Bulk client ops
│   │   │   ├── client_inbound_apply.go # ⭐ Apply client changes to the runtime
│   │   │   ├── client_link.go          # Per-client share-link generation
│   │   │   ├── client_paging.go        # Server-side pagination/sort/filter for client lists
│   │   │   ├── server.go               # ServerService: status, xray install, DB ops
│   │   │   ├── setting.go              # SettingService: all panel settings + defaults
│   │   │   ├── traffic_writer.go       # Batched persistence of traffic deltas to the DB
│   │   │   ├── xray.go                 # ⭐ XrayService: config gen + restart/hot-apply
│   │   │   ├── xray_setting.go         # Raw Xray config persistence
│   │   │   ├── geodata.go              # Geo database browsing + routing-token validation
│   │   │   ├── metric_history.go       # Historical system metrics
│   │   │   ├── reality_scan.go         # REALITY target scanner
│   │   │   ├── url_safety.go           # Outbound URL validation (SSRF guards)
│   │   │   ├── port_conflict.go        # Detect inbound port collisions
│   │   │   ├── fallback.go             # Xray fallback (SNI/ALPN routing on shared port)
│   │   │   └── panel/                  # Cross-cutting panel services:
│   │   │       ├── panel.go            #   panel-level helpers
│   │   │       ├── user.go             #   admin user auth (bcrypt)
│   │   │       ├── oidc_settings.go    #   OIDC env-var settings
│   │   │       ├── oidc_user.go        #   OIDC user records
│   │   │       └── websocket.go        #   WS hub / push service
│   │   ├── runtime/            # ⭐ The Runtime interface (see §5.2): runtime.go, local.go,
│   │   │                       #   local_api.go, manager.go
│   │   ├── job/               # Cron job structs (one file per job — see §5.4)
│   │   ├── middleware/        # Gin middleware: security.go (headers), bodylimit.go, validate.go (CSRF)
│   │   ├── global/           # Global singletons: web server handle, restart hook
│   │   ├── network/          # Custom net listeners (e.g. proxy-protocol aware)
│   │   ├── session/          # Session/cookie helpers
│   │   ├── websocket/        # WS hub implementation
│   │   ├── locale/ + translation/  # i18n middleware + 14 locale JSON catalogs
│   │   ├── entity/           # Shared request/response DTOs
│   │   └── dist/             # ⚠️ Vite build output, embedded via go:embed (generated — do not hand-edit)
│   │
│   ├── logger/              # App logger (op/go-logging + lumberjack rotation)
│   └── util/                # Leaf helpers (no business logic):
│       ├── common/          #   errors, misc
│       ├── crypto/          #   key/cert generation (x25519, ML-KEM/ML-DSA, ECH)
│       └── random/, json_util/, reflect_util/, sys/, netproxy/, netsafe/, maskcompat/, totp/, version/
│
├── frontend/                 # React SPA (built into internal/web/dist)
│   ├── vite.config.js        # ⭐ Build config: outDir → ../internal/web/dist, dev on :5173
│   │                         #   (strict) proxying to :2053, entries index/login.html
│   ├── package.json          # scripts: dev / build / preview / lint / typecheck / test / gen
│   └── src/
│       ├── main.tsx / routes.tsx / routes/panelRoutes.tsx / queryClient.ts      # SPA entry, router, query client
│       ├── entries/          # Extra HTML entry point: login.tsx
│       ├── pages/            # ⭐ Route screens. Mirrors the panel's feature areas:
│       │   ├── inbounds/     #   inbound list + the big inbound form (protocols/security/transport)
│       │   ├── clients/      #   client management screens
│       │   ├── xray/         #   raw Xray config UI (routing, dns, outbounds, balancers, overrides)
│       │   ├── index/        #   dashboard/home
│       │   └── settings/, login/, api-docs/
│       ├── api/              # ⭐ Data layer: http-init, QueryProvider, queryKeys, websocket bridge
│       │   └── queries/      #   TanStack Query hooks (useStatusQuery, …)
│       ├── schemas/          # Zod schemas: protocols, forms, api, primitives
│       ├── generated/        # ⚠️ GENERATED from Go (see §5.5): schemas.ts, types.ts, zod.ts, examples.ts
│       ├── components/       # Reusable UI (clients/ form/ geodata/ ui/ viz/ feedback/ utility/)
│       ├── lib/              # Frontend domain logic (xray/ inbounds/ clients/)
│       ├── hooks/, models/, layouts/, i18n/, utils/, styles/
│       └── test/             # Vitest + golden fixtures (config-generation snapshot tests)
│
├── tools/openapigen/         # ⭐ Go program that emits frontend/src/generated/* from Go types (§5.5)
├── docs/                     # Markdown docs (this file, xray-dns.md, real-client-ip.md, …)
│
├── Dockerfile / docker-compose.yml / DockerEntrypoint.sh / DockerInit.sh   # Container build/run
├── x-ui.sh                                                 # VPS management CLI
├── x-ui.service.*  / x-ui.rc                               # systemd units (debian/rhel/arch) + rc script
├── windows_files/                                          # Windows service support
└── ../.github/workflows/     # Release builds only: release.yml (binaries), docker.yml (image)
```

---

## 5. Cross-cutting subsystems (the parts that span many files)

### 5.1 DB → Xray config pipeline (config generation & application)

The panel never edits Xray's running config directly from controllers. The flow is:

1. A service mutates DB state (inbound/client/setting).
2. `XrayService` (`service/xray.go`) builds a fresh `xray.Config` from DB state
   (`GetXrayConfig`).
3. It tries a **hot apply** (`tryHotApply` → `xray/hot_diff.go`): diff old vs new config and
   push only the deltas over the Xray gRPC API (add/remove inbound, add/remove user) — **no
   process restart**, so live connections survive.
4. If the diff isn't hot-applicable (structural change), it falls back to a **full restart**
   of the Xray process (`xray/process.go`).

Restart is debounced via an atomic "need restart" flag (`SetToNeedRestart` /
`IsNeedRestartAndSetFalse`), consumed by a `@every 30s` cron task registered in `startTask()`
— any number of mutations inside the window causes at most one restart.

**Key files:** `service/xray.go` (orchestration), `xray/hot_diff.go` (the diff algorithm),
`xray/process.go` (process lifecycle), `xray/api.go` (gRPC calls), `xray/config.go` (config model).

Inbound-list statistics read only UUID, email and subscription ID from `clients`, joined
through `client_inbounds` in batches of up to 400 distinct inbound IDs. Full client records
remain the source for Xray. Missing shared-client traffic is fetched by
email, including rows owned by an inbound outside the requested list; enrichment preserves
the stored traffic, lifecycle and last-online fields.

### 5.2 Runtime abstraction (local only)

Every state-changing inbound/client operation goes through the `runtime.Runtime` interface
(`internal/web/runtime/runtime.go`: `Name`, `AddInbound`, `DelInbound`, `UpdateInbound`,
`AddUser`, `RemoveUser`). The only implementation is **`Local`** (`local.go`, `local_api.go`),
which calls this box's Xray gRPC API. `manager.go` → `Manager.Current()` returns it
(remote nodes are not supported).

### 5.3 Traffic accounting

Per-client and per-inbound up/down counters originate from Xray's stats API and are persisted
to the DB. The Xray traffic job polls the core.

**Key files:** `service/inbound_traffic.go`, `service/traffic_writer.go`,
`job/xray_traffic_job.go`, model `xray.ClientTraffic`.
Periodic resets: `job/periodic_traffic_reset_job.go` (keyed off `Inbound.TrafficReset`).

### 5.4 Background jobs (cron)

All registered in `web.go` → `startTask()`. Each is a struct with a `Run()` method in `internal/web/job/`:

| Schedule     | Job                                                                                              | Purpose / condition                                                             |
| ------------ | ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------- |
| `@every 1s`  | `check_xray_running_job`                                                                          | Restart Xray if it died (2 consecutive down checks)                             |
| `@every 30s` | (inline func in `startTask`)                                                                     | Debounced Xray restart — consumes the "need restart" flag (§5.1)                |
| `@every 5s`  | `xray_traffic_job`                                                                               | Pull traffic stats from Xray (5s start delay)                                   |
| `@every 10s` | `check_client_ip_job`                                                                            | Record client IPs (30-min window) and enforce per-client IP limits              |
| `@every 10m` | `PruneXrayLogsJob` (`clear_logs_job.go`)                                                         | Truncate Xray access/error logs once either exceeds 64 MiB                      |
| `@hourly`    | `periodic_traffic_reset_job("hourly")`                                                           | Traffic resets                                                                  |
| `@daily`     | `clear_logs_job`, `periodic_traffic_reset_job("daily")`, `periodic_traffic_reset_job("monthly")` | IP-limit and Xray access/error log cleanup; daily resets and due monthly resets |
| `@weekly`    | `periodic_traffic_reset_job("weekly")`                                                           | Weekly traffic resets                                                           |
| configurable | `free_os_memory`                                                                                 | Only if `sys.MemoryReleaseIntervalMinutes() > 0`; returns heap to OS            |

To change _when_ something runs, edit `startTask()`. To change _what_ it does, edit the job file.

### 5.5 Type generation (Go → TypeScript) ⚠️ don't hand-edit generated files

The Go backend is the schema source of truth. `tools/openapigen` (a Go program, with a
`StructAllow` allowlist of exported types) emits
`frontend/src/generated/{schemas,types,zod,examples}.ts`. The frontend build runs this first:

- `npm run gen:zod` → `go run ./tools/openapigen` (regenerate from Go)
- `npm run gen:api` → builds the OpenAPI doc (`scripts/build-openapi.mjs`, driven by the
  hand-maintained endpoint registry `src/pages/api-docs/endpoints.ts`)
- `npm run build` runs `gen:api` then `vite build`.

**Implication:** if you change a Go model/DTO that crosses the API boundary, regenerate the
frontend types (`cd frontend && npm run gen`) instead of editing `src/generated/` by hand.

### 5.6 Share links

The panel builds per-client VLESS links for the UI's "copy link" / QR and for the My VPN page:
`service/vless_link.go`, `service/vless_link_params.go`, `service/client_link.go`,
`service/inbound_sublink.go`. The frontend mirrors the logic in `frontend/src/lib/xray/inbound-link.ts`
and holds protocol schemas under `frontend/src/schemas/protocols/`. A malformed link for a
transport combo (e.g. XHTTP + Reality) is usually a field-lookup mismatch in those files or
in the golden fixtures under `frontend/src/test/golden/fixtures/`.

### 5.7 Tunnel health monitor

`internal/tunnelmonitor/` is an optional watchdog configured **only via env vars**
(`XUI_TUNNEL_HEALTH_*`, read in `internal/config/`), deliberately independent of panel
settings so it can be enabled from a systemd `EnvironmentFile` even when the panel is
unreachable. It periodically probes an HTTP URL (default: Cloudflare trace endpoint) through
the tunnel; after N successive failures (default 3) it fires a recovery callback wired to an
Xray restart.

---

## 6. Data model cheat-sheet

GORM models in `internal/database/model/` (main file `model.go` + siblings); all registered
for AutoMigrate in `internal/database/db.go`.

| Model                 | Table role                              | Notable fields                                                                                              |
| --------------------- | --------------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| `User`                | Admin login                             | bcrypt password, `LoginEpoch` (invalidates sessions)                                                        |
| `OIDCUser`            | OIDC identity                           | email, admin flag; looked up by My VPN                                                                      |
| `Inbound`             | An Xray inbound                         | `Tag` (unique), `Port`, `Protocol`, `Settings`/`StreamSettings`/`Sniffing` (JSON), `Enable`, `TrafficReset` |
| `Client`              | In-memory client view                   | UUID/email/flow/limits (parsed from inbound JSON; not persisted)                                            |
| `ClientRecord`        | Persisted client (`clients`)            | `Email` (unique), `SubID`, `UUID`, `TotalGB`, `ExpiryTime`, `LimitIP`, `Reset`                              |
| `ClientInbound`       | Client↔inbound join                     | many-to-many wiring, `FlowOverride`                                                                         |
| `xray.ClientTraffic`  | Per-client counters (`client_traffics`) | `Email`, `Up`, `Down`, `Total`, `ExpiryTime`, `LastOnline`                                                  |
| `InboundClientIps`    | IP set per client email                 | drives IP-limit enforcement                                                                                 |
| `Setting`             | Key/value panel settings                | everything configurable                                                                                     |
| `InboundFallback`     | Fallback routing on a shared port       | SNI/ALPN/path → dest                                                                                        |
| `HistoryOfSeeders`    | Seeder bookkeeping                      | prevents re-running one-off migrations                                                                      |

---

## 7. Symptom → File index (start here when debugging)

| Symptom / task                                                           | Primary file(s)                                                              | Then check                                                                                          |
| ------------------------------------------------------------------------ | ---------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| Add/modify an **API endpoint**                                           | `controller/<resource>.go` (route registration at top of each file)          | corresponding `service/*.go`, `frontend/src/pages/api-docs/endpoints.ts`                            |
| **Inbound** create/update/delete behavior                                | `service/inbound.go`, `service/inbound_clients.go`                           | `runtime/*`, `service/xray.go`                                                                      |
| **Client** CRUD / limits / expiry                                        | `service/client_crud.go`, `service/client_inbound_apply.go`                  | model `ClientRecord`, `service/inbound_traffic.go`                                                  |
| **Bulk** client operations slow/wrong                                    | `service/client_bulk.go`                                                     | `service/client_paging.go`                                                                          |
| Xray **won't apply** a config change                                     | `service/xray.go` (`RestartXray`, `tryHotApply`)                             | `xray/hot_diff.go`, `xray/process.go`                                                               |
| Xray **restarts when it shouldn't** (kills connections)                  | `xray/hot_diff.go` (diff not classified as hot)                              | `service/xray.go`                                                                                   |
| **Traffic** counts wrong / reset behavior                                | `service/inbound_traffic.go`, `job/xray_traffic_job.go`                      | `service/traffic_writer.go`, `job/periodic_traffic_reset_job.go`                                    |
| **Share link / QR** malformed                                            | `service/client_link.go`, `service/vless_link.go`                            | `frontend/src/lib/xray/inbound-link.ts`, `frontend/src/schemas/protocols/`                          |
| **My VPN** or **OIDC login** broken                                      | `controller/me.go`, `controller/oidc.go`                                     | `service/panel/oidc_settings.go`, `service/panel/oidc_user.go`                                      |
| **Settings** not saving / defaults                                       | `service/setting.go`, `controller/setting.go`                                | model `Setting`                                                                                     |
| **Login / 2FA / sessions / CSRF**                                        | `controller/index.go`, `service/panel/user.go`, `middleware/`                | `session/`                                                                                          |
| **Port conflict** on inbound add                                         | `service/port_conflict.go`                                                   | `controller/inbound.go`                                                                             |
| **Fallbacks** (shared 443, SNI routing)                                  | `service/fallback.go`, `controller/inbound.go`                               | model `InboundFallback`                                                                             |
| **Geo category browser** empty / won't open                              | `xray/geodata/` (`Store`, `reader.go`), `service/geodata.go`                 | `controller/xray_setting.go` (`/panel/api/xray/geodata/*`), asset dir = `config.GetBinFolderPath()` |
| **`geosite:`/`geoip:` token** reported unknown in a routing rule         | `xray/geodata/token.go`, `service/geodata.go` (`Validate`)                   | `frontend/src/lib/xray/geoTokens.ts`, `frontend/src/components/geodata/`                            |
| Xray auto-restart on **dead tunnel**                                     | `internal/tunnelmonitor/`                                                    | `XUI_TUNNEL_HEALTH_*` in `internal/config/`                                                         |
| **DB migration** / new column                                            | `internal/database/db.go` (AutoMigrate list), `migrate_data.go`              | `model/model.go`                                                                                    |
| **Cron schedule** changes                                                | `web.go` → `startTask()`                                                     | the specific `job/*.go`                                                                             |
| **Security headers**                                                     | `middleware/security.go`, `web.go` (`initRouter`)                            | `config/` (env)                                                                                     |
| **Env vars / paths / DB type**                                           | `internal/config/config.go`                                                  | `.env.example`                                                                                      |
| **Frontend route / screen**                                              | `frontend/src/pages/<area>/`, `frontend/src/routes/panelRoutes.tsx`          | `frontend/src/api/queries/`                                                                         |
| **Frontend ↔ backend type mismatch**                                     | regenerate: `cd frontend && npm run gen` (`tools/openapigen`)                | `frontend/src/generated/`                                                                           |
| **System status / CPU / metrics**                                        | `service/server.go`, `service/metric_history.go`                             | `controller/server.go`, gopsutil                                                                    |

---

## 8. Layering rules (where new code belongs)

1. **Controllers are thin.** Only: bind/validate input, call one service, shape the HTTP
   response. No DB queries, no Xray calls, no business rules in `controller/`.
2. **Services own the logic and transactions.** All business rules, DB access, and decisions
   about applying changes live in `service/`. If you're tempted to query GORM from a
   controller, move it to a service.
3. **Never touch Xray's running state from a controller or job directly.** Go through
   `XrayService` / the `runtime.Runtime` interface.
4. **Any state-changing inbound/client op must dispatch through `runtime.Runtime`**, not
   straight to `xray/api.go`.
5. **`internal/util/*` is leaf-only** (no imports of `service`/`controller`/`database`). Keep
   helpers pure.
6. **Don't hand-edit generated files:** `frontend/src/generated/*` and `internal/web/dist/*`.
   Regenerate instead.
7. **Models are the contract.** Changing a model field that crosses the API boundary means:
   update `model.go` → handle migration in `db.go`/`migrate_data.go` → regenerate frontend types.

---

## 9. Build / Test / Lint (verify your changes)

The canonical gate is the **Makefile** (mirrors CI): `make verify`. Also: `make gen`
(regenerate Zod/OpenAPI), `make lint` (Go + frontend), `make test` (Go `-shuffle=on` +
frontend), `make race`, `make build`. Run `make help` for everything. Raw commands:

**Backend (Go):**

```bash
go build ./...                      # compile everything
go test ./...                       # run all Go tests (many *_test.go alongside sources)
go test ./internal/web/service/...  # focused: service-layer tests
go test ./internal/xray/...         # hot-diff / process / api tests
go vet ./...                        # static checks
golangci-lint run                   # full lint (gofumpt + goimports formatting)
go run main.go                      # run the panel locally (serves embedded dist if built)
```

**Frontend (`cd frontend`, Node 26 — see `.nvmrc`):**

```bash
npm install
npm run dev          # Vite dev server on :5173; proxies API to Go backend on :2053 (run `go run main.go` too)
npm run typecheck    # tsc --noEmit
npm run lint         # oxlint src
npm run test         # vitest (incl. golden config-generation snapshots)
npm run gen          # regenerate src/generated/* from Go (gen:zod + gen:api)
npm run build        # gen:api + vite build → outputs to internal/web/dist (then rebuild Go binary to embed)
```

**Full local loop:** `cd frontend && npm run build` (refresh embedded `dist/`) → back to repo
root → `go build ./...` / `go run main.go`.

**Docker:** `docker compose up -d` (uses `Dockerfile` + `DockerEntrypoint.sh`).

**CI** (`.github/workflows/` at the repository root): `release.yml` builds the binaries and
`docker.yml` the multi-arch image, on a version tag or by hand. Nothing else runs on GitHub.

---

## 10. Gotchas & conventions

- **Module path is `.../v3`.** Internal imports use `github.com/mhsanaei/3x-ui/v3/internal/...`.
- **SQLite vs Postgres.** Default is SQLite at `{XUI_DB_FOLDER}/x-ui.db`. Postgres via
  `XUI_DB_TYPE=postgres` + `XUI_DB_DSN`. Some SQL paths are dialect-aware (`database/dialect.go`);
  test both when touching raw queries (there are `*_scale_postgres_test.go` suites).
- **`Inbound.Settings` / `StreamSettings` / `Sniffing` are raw JSON strings**, not structured
  columns. Parsing/validation happens in services and the `xray` package, not in GORM.
- **Hot-reload is the default; full restart is the fallback.** Changes that look config-only
  but cause a restart usually mean the diff in `xray/hot_diff.go` didn't recognize them as hot.
- **Restart is signal-driven.** `main.go` traps SIGHUP to restart the panel server; the
  in-process restart hook (`global.SetRestartHook`) funnels into the same path.
- **i18n:** backend catalogs in `internal/web/translation/` (14 locales, shared with the
  frontend); frontend wiring in `frontend/src/i18n/`. Persian (`fa_IR`) is a first-class
  locale.
- **Tests live next to code** (`foo.go` ↔ `foo_test.go`), plus golden snapshots in
  `frontend/src/test/golden/fixtures/` for config generation — update fixtures intentionally,
  not blindly, when output changes.
