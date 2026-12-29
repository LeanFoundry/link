# Link

> Link is a fork of [3x-ui](https://github.com/MHSanaei/3x-ui) by MHSanaei and
> contributors. It is not affiliated with or supported by that project.

Link is a self-hosted VPN portal for [Xray-core](https://github.com/XTLS/Xray-core).
People sign in with single sign-on, add their own devices and get a sing-box profile for
each one. Administrators run one Xray instance on one server from the same web app.

The program, its settings and its environment variables keep their original names
(`x-ui`, `XUI_*`), so an existing installation upgrades in place.

**[Website](https://leanfoundry.github.io/link/)** ·
**[Manual](https://leanfoundry.github.io/link/manual.html)**: install with Docker, add
users, set up the sing-box client.

## Install with Docker

You need a server with Docker, ports 80 and 443 open, and a domain name that points to it.

```bash
mkdir link && cd link
curl -fLO https://raw.githubusercontent.com/LeanFoundry/link/main/examples/docker/compose.yaml
curl -fLO https://raw.githubusercontent.com/LeanFoundry/link/main/examples/docker/Caddyfile
echo LINK_DOMAIN=vpn.example.com > .env   # your domain
docker compose up -d
docker compose logs link | grep Password  # the generated sign-in
```

Then open your domain in a browser and follow the
[manual](https://leanfoundry.github.io/link/manual.html).

For a server with no open TCP ports, use [`examples/invisible`](examples/invisible) instead:
the web page goes through a Cloudflare Tunnel, and one UDP port carries the VPN. It works
with Docker and Kubernetes; the manual has [the steps](https://leanfoundry.github.io/link/manual.html#invisible).

## Features

- **Devices** — each person adds, renames and removes their own devices, up to a limit
  set by the administrator. Every device is a separate client with its own key, traffic
  and online status.
- **Connections** — WebSocket through a CDN such as Cloudflare, WebSocket straight to the
  server, and direct UDP (Hysteria2). Each one has its own profile URL, and the
  administrator sets the order in which the portal offers them.
- **Split and full profiles** — "Private network only" sends the private ranges and DNS
  through the VPN; "All traffic" sends everything. One setting decides which private
  ranges the profiles use and the server allows: all of them (the default) or your list.
- **VLESS inbounds** over TCP (Raw), mKCP, WebSocket, gRPC, HTTPUpgrade and XHTTP,
  secured with TLS or REALITY. A built-in target scanner helps pick a REALITY
  destination. Fallbacks serve several services on one port.
- **Per-client management** — traffic quotas, expiry, IP limits (enforced through
  Fail2ban), HWID device limits, scheduled renewal cycles, online status, share links
  and QR codes.
- **Traffic statistics** per inbound and per client, with reset controls.
- **Xray settings** — routing rules, DNS, basic and advanced configuration, with
  browsable geosite and geoip categories.
- **Overview** with the connected devices, live CPU, memory and network history, Xray
  control and logs.
- **OIDC single sign-on** — users sign in through an external identity provider and
  open My VPN to manage their devices. Each device has secret profile URLs, with a QR code,
  for sing-box's remote-profile import. Admin access is mapped from configured email
  addresses. A first device is created at the first visit when
  `XUI_OIDC_AUTO_CREATE_CLIENT` is on (the default).
- **Tunnel health monitor** (optional) that restarts Xray after repeated probe failures.
- **Storage** — SQLite (default) or PostgreSQL, with an SQLite-to-PostgreSQL migration command.
- **Installable panel (PWA)**, 14 UI languages, dark and light themes.

## Removed compared to 3x-ui

- Every protocol except VLESS and Hysteria2 (VMess, Trojan, Shadowsocks, WireGuard,
  AmneziaWG, TUIC, MTProto, HTTP, SOCKS, Dokodemo-door, TUN) and their sidecars.
- Multi-node support.
- The subscription server (raw, JSON and Clash output) and hosts.
- Telegram and Discord bots, email and other notifications, LDAP.
- Scoped API tokens; the REST API uses the panel session.
- The panel's own TLS listener, domain and certificate settings; put a reverse proxy
  in front for HTTPS.
- Outbound subscriptions and the WARP, NordVPN and PIA integrations.

## Build

Requirements: Go 1.27 with a C compiler (the SQLite driver uses CGo) and Node 26
(`.nvmrc`).

```bash
make build        # build the frontend into internal/web/dist, then the Go binary
make verify       # the full local gate: codegen check, lint, format, typecheck, tests, build
make help         # list every target
```

`make build` only compiles; to get a binary, run `go build -o x-ui main.go` after
the frontend is built.

Docker, from a clone of this repository:

```bash
docker compose up -d
```

`docker-compose.yml` builds the image from the `Dockerfile` (multi-stage: Vite
frontend, Go binary, Alpine runtime with Fail2ban) and publishes the panel on port
2053. Fail2ban needs the `NET_ADMIN` and `NET_RAW` capabilities, which the compose
file grants. With `docker run`, pass `--cap-add=NET_ADMIN --cap-add=NET_RAW`.

To move an existing SQLite database to PostgreSQL, copy the data before you switch
the panel; after the switch it reads only PostgreSQL:

```bash
docker compose --profile postgres up -d postgres
docker compose exec 3xui /app/x-ui migrate-db --dsn "postgres://xui:xui@postgres:5432/xui?sslmode=disable"
```

Then uncomment `XUI_DB_TYPE` and `XUI_DB_DSN` in `docker-compose.yml` and run
`docker compose --profile postgres up -d`.

`migrate-db`, `run`, `migrate` and `setting` (`-show`, `-reset`, `-port`, `-username`,
`-password`, `-webBasePath`, `-resetTwoFactor`) belong to the panel binary: `/app/x-ui`
in the container, `/usr/local/x-ui/x-ui` on an installed system. The `x-ui` command is
the `x-ui.sh` menu script, which does not take them.

## Environment variables

| Variable | Description | Default |
| --- | --- | --- |
| `XUI_DB_TYPE` | Database backend: `sqlite` or `postgres` | `sqlite` |
| `XUI_DB_DSN` | PostgreSQL connection string | — |
| `XUI_DB_FOLDER` | Directory of the SQLite file | `/etc/x-ui` |
| `XUI_DB_MAX_OPEN_CONNS`, `XUI_DB_MAX_IDLE_CONNS` | Connection pool limits | open 8 (SQLite) or 25 (PostgreSQL); idle 4 or 25 |
| `XUI_DB_JOURNAL_MODE`, `XUI_DB_SYNCHRONOUS` | SQLite pragmas | built-in |
| `XUI_BIN_FOLDER` | Directory holding the Xray binary and geo files | `bin` |
| `XUI_LOG_FOLDER` | Log directory | `/var/log/x-ui` (`./log` on Windows) |
| `XUI_LOG_LEVEL` | `debug`, `info`, `warning`, `error` | `info` |
| `XUI_DEBUG` | Debug mode (serves JS and CSS from disk) | `false` |
| `XUI_PORT` | Overrides the panel port saved in the settings | saved setting (`2053`) |
| `XUI_INIT_WEB_BASE_PATH` | Initial URI base path of the panel | `/` |
| `XUI_ENABLE_FAIL2BAN` | Fail2ban-based IP-limit enforcement | `true` |
| `XUI_GOGC`, `XUI_MEMORY_LIMIT`, `GOMEMLIMIT`, `XUI_MEMORY_RELEASE_INTERVAL` | Go memory tuning (MiB for `XUI_MEMORY_LIMIT`, minutes for the interval) | unset |
| `XUI_PPROF` | Expose pprof on `127.0.0.1:6060` | `false` |
| `XRAY_LOCATION_ASSET` | Directory of the geo files | `XUI_BIN_FOLDER` |
| `XUI_TUNNEL_HEALTH_MONITOR` | Enable the tunnel health monitor | `false` |
| `XUI_TUNNEL_HEALTH_PROXY` | Proxy for the probe, for example `socks5://127.0.0.1:1080` | — |
| `XUI_TUNNEL_HEALTH_URL` | Probed URL | `https://www.cloudflare.com/cdn-cgi/trace` |
| `XUI_TUNNEL_HEALTH_INTERVAL`, `_TIMEOUT`, `_COOLDOWN` | Probe interval, per-probe timeout, delay between restarts | `30s`, `10s`, `5m` |
| `XUI_TUNNEL_HEALTH_FAILURES` | Consecutive failures before a restart | `3` |

OIDC (all optional; `/me` and the SSO button need `XUI_OIDC_ENABLED=true`). Settings
saved in the panel override these values.

| Variable | Description | Default |
| --- | --- | --- |
| `XUI_OIDC_ENABLED` | Turn OIDC on | `false` |
| `XUI_OIDC_ISSUER_URL`, `XUI_OIDC_CLIENT_ID`, `XUI_OIDC_CLIENT_SECRET` | Identity provider and credentials | — |
| `XUI_OIDC_REDIRECT_URL` | Callback URL (`<panel>/auth/oidc/callback`) | — |
| `XUI_OIDC_ADDITIONAL_REDIRECT_URLS` | Extra HTTPS callbacks, comma or space separated | — |
| `XUI_OIDC_SCOPES` | Requested scopes (`openid` is always added) | `openid email profile` |
| `XUI_OIDC_PROVIDER_NAME` | Label on the login button | `SSO` |
| `XUI_OIDC_AUTO_REDIRECT` | Skip the local login form | `false` |
| `XUI_OIDC_AUTO_CREATE_CLIENT` | Create a client on first login | `true` |
| `XUI_OIDC_DEFAULT_INBOUND_REMARK` | Inbound that receives auto-created clients | — |
| `XUI_OIDC_ALLOW_ALL` | Admit every authenticated identity; without it or an allow list, logins are refused | `false` |
| `XUI_OIDC_ALLOWED_DOMAINS`, `_ALLOWED_EMAILS`, `_ALLOWED_SUBJECTS` | Allow lists | — |
| `XUI_OIDC_ADMIN_EMAILS` | Emails that become panel administrators | — |
| `XUI_OIDC_ADMIN_USERNAME` | Panel account that administrator logins sign in as | — |
| `XUI_OIDC_INSECURE_ALLOW_UNVERIFIED_EMAIL` | Accept emails the provider has not verified | `false` |

## Credits and license

Based on [3x-ui](https://github.com/MHSanaei/3x-ui) by MHSanaei and contributors, itself
a fork of X-UI by [alireza0](https://github.com/alireza0/). Licensed under
[GPL-3.0](LICENSE). Routing rules in the bundled geo data come from
[Iran v2ray rules](https://github.com/chocolate4u/Iran-v2ray-rules) and
[Russia v2ray rules](https://github.com/runetfreedom/russia-v2ray-rules-dat), both GPL-3.0.
