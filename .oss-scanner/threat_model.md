# Link threat model

Link is a self-hosted, single-server VPN panel for Xray-core with a portal.
One Go binary stores inbounds, clients, devices and settings in SQLite
(default) or PostgreSQL, renders an Xray JSON config from that state,
supervises Xray-core as a child process, and serves an embedded React SPA.
People sign in with OpenID Connect, add their own devices and import a
sing-box profile. It runs on internet-facing servers, as root when installed
without Docker, usually behind a reverse proxy, and often leads into a private
network. Read `docs/architecture.md` in the scanned revision for the code map;
do not assume package names stay fixed.

## Trust boundaries and attackers

Trusted: the panel administrator, who signs in with the local account or as an
OIDC user marked as administrator. The admin can already edit the full Xray
config, install another Xray version, import a database and set file paths, so
admin-to-root is by design and out of scope. The configured OIDC provider is
trusted to identify people, but only through a correctly verified ID token.

Untrusted, in decreasing order of importance:

1. **Unauthenticated network attacker** reaching the panel port (default
   2053). Login (`POST /login`, 2FA), CSRF/session handling
   (`internal/web/session/`), the login rate limiter
   (`controller/login_limiter.go`) and the forwarded-header trust it relies on
   (`getRemoteIp` in `controller/util.go`), the `checkAPIAuth` gate in
   `controller/api.go`, `/csrf-token`, PWA/static routes, and the WebSocket
   `/ws` upgrade.
2. **OIDC sign-in** (`controller/oidc.go`,
   `service/panel/oidc_settings.go`). State, nonce, PKCE and redirect-host
   checks; who may sign in and who becomes an administrator (verified email,
   allow lists); ending sessions of people whose access was withdrawn.
3. **Signed-in people without admin rights.** They may use only My VPN and
   `/me/api/*` (`controller/me.go`, `service/device.go`). They must not reach
   `/panel/api/*` or `/ws`, see or change another person's devices, pass the
   device limit, or escape limits and blocks that an administrator set.
4. **Profile URLs.** `/p/{subId}/{slug}/split.json` and `full.json` need no
   sign-in: the subId is the credential. Check guessing, one client's URL
   serving another client's profile, profiles for disabled, expired or
   over-quota clients, and leaks of the URL through logs or headers.
5. **VPN users.** Xray-core carries their traffic. The config that Link
   renders must not let a client keep access after it was disabled or removed.
6. **Imported content** an admin may receive from a third party:
   geosite/geoip `.dat` files (`internal/xray/geodata/`).

Also in scope: stored or reflected XSS in the SPA from device names, OIDC
display names, emails or any other value a non-admin can influence; SQL
injection through GORM raw queries; path traversal in file or certificate
handling; secrets leaking into logs or into responses for non-admins.

## How to exercise it

- Checkout at `/src`; the panel binary is `/usr/local/bin/x-ui` (debug build),
  Xray-core is `/usr/local/bin/xray`, and the geo files are in `/src/build/bin`.
- Go tests: `cd /src && go test -count=1 ./...`. Real-DB helpers live in
  `internal/database/dbtest` (`dbtest.InitDB(t, path)`). `httptest` is used for
  HTTP; `newOIDCTestServer` in `internal/web/controller` runs the sign-in and
  the portal against a mock OIDC provider. `XRAY_E2E_BINARY`
  is set, so the xray gRPC end-to-end tests run.
- Frontend: `cd /src/frontend && npx vitest run --project unit --project components`.
  The Storybook browser project needs Chromium and is not provisioned.
- Running a live panel: `XUI_DB_FOLDER=/tmp/xui XUI_LOG_FOLDER=/tmp/xui
  XUI_BIN_FOLDER=/src/build/bin x-ui` (logs a generated username and password on
  first start; `x-ui setting -h` changes port, base path and credentials).
- Baseline logs from the image build: `/src/.oss-scanner-go-test.log` and
  `/src/.oss-scanner-vitest.log`. A built image does not prove the tests passed.
- PostgreSQL is not installed: tests gated on `XUI_TEST_PG_DSN` skip, so a
  green run says nothing about the Postgres dialect.

## Severity

- **Critical:** unauthenticated remote code execution; authentication bypass
  to admin; a signed-in person without admin rights obtaining admin control;
  reading the database or admin credentials unauthenticated.
- **High:** signing in as another person; reading or changing another person's
  devices, profiles or credentials without knowing their subId; stored XSS that
  a non-admin can plant in the admin panel; SQL injection reachable by a
  non-admin; a disabled or removed client keeping VPN access.
- **Medium:** remotely triggerable crash or resource exhaustion of the panel
  process without authentication (it takes the VPN down with it);
  CSRF on a state-changing admin action; login rate-limit bypass; secret
  leakage into logs.
- **Low / informational:** issues that need admin access, local shell access,
  or an attacker already able to modify the database or binaries.

## Reports and patches

Name the scanned commit, the attacker's starting position from the list
above, the configuration needed (default or not), the entry route, and the
full path to impact. Give a deterministic reproducer, ideally a Go test in the
package that owns the bug, using the real DB helpers rather than mocks.
Patches should fix the root cause, follow `CLAUDE.md` in the repository
(comments at most two lines, stdlib `testing`, state-changing inbound/client
operations dispatched through `runtime.Runtime`), and include a regression
test that fails without the fix. Merge findings sharing one root cause.

## Out of scope

- Anything requiring the admin account, including admin-supplied Xray config,
  custom geo files, Xray installation and DB import.
- Vulnerabilities inside Xray-core or other dependencies, unless Link itself
  makes them reachable in a way upstream does not; report the Link path.
- Vulnerabilities of the OIDC provider itself.
- The `docs/` site, `tools/`, install scripts and CI workflows.
- Missing hardening headers or cookie flags with no demonstrated exploit.
