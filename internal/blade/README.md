# Blade

An API Gateway built in Go using Gin, ported from the .NET YARP-based gateway.

In fact, it's not the next generation gateway, it's the prev generation.
Because Solar Network is built by pure Go at the v2, and migrated to .NET at v3, now we planned to move some core services to Go again.

## Features

- **Reverse Proxy Routing** - Routes requests to backend microservices
- **Health Monitoring** - Background health checks every 10 seconds
- **Service Discovery** - Redis-backed leased instance registry over gRPC
- **L4 Relays** - Optional TCP relay nodes (`cmd/relay`) that route by TLS SNI without terminating TLS
- **Readiness Gating** - Returns 503 if core services are unhealthy
- **CORS Support** - Allows all origins with custom headers
- **Special Routes** - Fully configurable route system via `routes`
- **Route Transforms** - Strips service prefix, adds `/api` prefix
- **Maintenance Mode** - Returns 503 globally or per configured services

## Configuration

Edit `configs/config.toml`:

```toml
siteUrl = "https://solian.app"

[cache]
serializer = "JSON"

[services]
# Optional static fallbacks. Registered instances take precedence; a service
# that registers needs no entry here. Keep an entry while migrating, or remove
# it to make Blade depend entirely on discovery.
ring = { http = "http://ring:5000", grpc = "ring:5001" }
pass = { http = "http://pass:5000", grpc = "pass:5001" }
drive = { http = "http://drive:5000", grpc = "drive:5001" }
sphere = { http = "http://sphere:5000", grpc = "sphere:5001" }
develop = { http = "http://develop:5000", grpc = "develop:5001" }
insight = { http = "http://insight:5000", grpc = "insight:5001" }
zone = { http = "http://zone:5000", grpc = "zone:5001" }
messager = { http = "http://messager:5000", grpc = "messager:5001" }
wallet = { http = "http://wallet:5000", grpc = "wallet:5001" }
ideask = { http = "http://ideask:5000", grpc = "ideask:5001" }

[endpoints]
serviceNames = ["ring", "pass", "drive", "sphere", "develop", "insight", "zone", "messager", "wallet", "ideask"]
coreServiceNames = ["ring", "pass", "drive", "sphere"]

[rateLimit]
requestsPerMinute = 240
burstAllowance = 30

[health]
checkIntervalSeconds = 10

[discovery]
enabled = true
prefix = "blade:discovery"
leaseSeconds = 30
leaderLeaseSeconds = 15
# Relay control plane only; in-network gRPC registration needs no token.
registrationToken = "replace-with-a-relay-secret"
relayServiceName = "relay"
# Optional one-hop aliases: alternative name -> registered name. They apply to
# HTTP routing, blade:/// gRPC targets, Resolve, health, and readiness gating.
# [discovery.aliases]
# dist = "express"

[server]
port = "6000"
readTimeout = 60
writeTimeout = 60

[websocket]
enabled = true
path = "/ws"
keepAliveSeconds = 60
maxMessageBytes = 4096

[maintenance]
enabled = false
mode = "full" # "full" or "service"
services = [] # used when mode = "service"
```

### Maintenance Mode

```toml
[maintenance]
enabled = true
mode = "full" # blocks all proxied requests with 503
```

```toml
[maintenance]
enabled = true
mode = "service" # blocks only listed services
services = ["sphere", "drive"]
```

Legacy key `maintaince` is also supported for backward compatibility.

### Environment Variables

| Variable         | Description           | Default               |
| ---------------- | --------------------- | --------------------- |
| `CONFIG_PATH`    | Path to config file   | `configs/config.toml` |
| `RELAY_CONFIG_PATH` | Path to relay config file | `configs/relay.toml` |
| `GIN_MODE`       | `debug` or `release`  | `debug`               |
| `ZEROLOG_PRETTY` | Enable pretty logging | `false`               |
| `LOG_LEVEL`      | Log level (`debug`, `info`, `warn`, `error`) | `info` (`debug` when pretty) |

### Service Discovery

When `discovery.enabled` is set, Blade requires `cache.redisUrl`. In-network
services register an HTTP/gRPC endpoint through
`DyServiceDiscoveryService/Register`, then renew the lease before it expires.
That internal gRPC API is unauthenticated, so bind it to the cluster network
only. Only the Redis-elected Blade replica probes registered HTTP endpoints; all
replicas read the same healthy instance set for proxy routing.

`discovery.registrationToken` is used only by the public relay control plane
(`PUT`/`DELETE /relays/{id}`). Leave it empty to disable relay registration while
keeping in-network service discovery enabled.

Configured `[services]` targets remain a fallback until that service has a
registered instance, allowing incremental migration. Blade also resolves its
own outbound gRPC targets (the websocket auth/profile services) through the
same registry, so those can move without editing `[services]`.

### L4 Relay Nodes

`cmd/relay` is a second binary shipped in the same image, selected with the
container command `relay` (config `configs/relay.toml`, path overridable with
`RELAY_CONFIG_PATH`). It accepts TCP connections, peeks the cleartext TLS
ClientHello for the SNI, and copies bytes to an upstream chosen from a static
allowlist. TLS is never terminated:
certificates, client certificates, and ECH-less SNI routing all stay
end-to-end. Unlisted SNI is rejected unless `relay.defaultUpstream` is set.

Relays are deployed outside the cluster network, so they announce themselves
over the gateway's **public HTTPS entry** — `PUT <discovery.url>/relays/{id}`
with `discovery.registrationToken` — publishing a `tcp` endpoint
(`relay.publicHost:relay.publicPort`), a region, and a weight. The heartbeat
carries the relay's own health report: the elected checker never dials a relay,
because it cannot reach one, and a relay that stops reporting expires out of
the catalog. Blade serves the resulting list at `GET /relays`:

```json
{"relays":[{"id":"jp-01","endpoint":"relay-jp.solian.app","port":443,"region":"jp","weight":1,"healthy":true}]}
```

`GET /relays` is the intentionally public, client-facing discovery contract:
clients fetch it anonymously and dial the returned `endpoint:port`, sorting the
picker by `region`, `weight`, and `healthy`, so those fields are part of the
client API and the route is not gated. It returns `503` when
`discovery.enabled` is false. The gateway owns the registry service name
(`discovery.relayServiceName`, default `relay`). Those routes are mounted ahead
of the readiness gate so a relay can register while core services are unhealthy.
See
[RELAY_DEPLOYMENT.md](docs/RELAY_DEPLOYMENT.md) for the node's deployment,
configuration reference, and operations.

### Special Routes Configuration

The gateway supports fully configurable special routes:

```toml
[[routes]]
path = "/.well-known/openid-configuration"
service = "pass"
target = "/auth/.well-known/openid-configuration"
prefix = false

[[routes]]
path = "/activitypub"
service = "sphere"
target = "/activitypub"
prefix = true           # true for wildcard matching
```

| Field     | Description                                                             |
| --------- | ----------------------------------------------------------------------- |
| `path`    | Source path to match (e.g., `/ws`, `/.well-known/openid-configuration`) |
| `service` | Target service name                                                     |
| `target`  | Path on the backend service                                             |
| `prefix`  | If `true`, match path as prefix (e.g., `/activitypub/**`)               |

## Build & Run

### Local

```bash
# Build
go build -o gateway ./cmd/main.go

# Run
./gateway

# Or with custom config
CONFIG_PATH=./configs/config.toml ./gateway
```

### Relay Node

```bash
# Build
go build -o relay ./cmd/relay

# Run (needs relay.listen; :443 requires privileges)
RELAY_CONFIG_PATH=./configs/relay.toml ./relay
```

### Docker

```bash
# Build — one image, both binaries
docker build -t lighthouse-blade .

# Run the gateway (the default command)
docker run -p 6000:6000 lighthouse-blade

# Run a relay node
docker run -p 443:443 lighthouse-blade relay

# Run with custom config
docker run -p 6000:6000 -v ./configs/docker.toml:/app/configs/docker.toml:ro lighthouse-blade
docker run -p 443:443 -v ./configs/relay.toml:/app/configs/relay.toml:ro lighthouse-blade relay
```

## Endpoints

| Endpoint                | Description                                                        |
| ----------------------- | ------------------------------------------------------------------ |
| `GET /health`           | Gateway health document (`application/health+json`, never gated)   |
| `GET /health/{service}` | Per-service health document (`200` pass, `503` fail, `404` unknown) |
| `GET /relays`           | Public client-facing catalog of registered L4 relay nodes |
| `GET /.well-known/routes` | Configured aliases and special routes, with the resolved target service |
| `/<service>/**`         | Proxied to backend service (e.g., `/ring/**` → `ring:5000/api/**`) |
| `/ws`                   | Native WebSocket gateway (configurable via `websocket.path`)       |
| `/.well-known/*`        | .well-known endpoints (configurable via `routes`)                  |
| `/activitypub/**`       | ActivityPub (configurable via `routes`)                            |
| `/swagger/<service>/**` | Swagger docs → service                                             |
| `gRPC DyServiceDiscoveryService` | Register, renew, remove, and resolve service instances             |

### Health Checks

`GET /health` answers with a health check document in the
[health+json](https://datatracker.ietf.org/doc/html/draft-inadarei-api-health-check-06)
format and is mounted ahead of the readiness gate, so it reports *why* the
gateway is not ready instead of the gate's generic `503`. `status` is `fail`
(HTTP `503`) when any core service is unhealthy, `warn` (HTTP `200`) when only
non-core services are, and `pass` (HTTP `200`) otherwise. Each tracked service
appears under `checks` as a one-element array.

```json
{
  "status": "warn",
  "serviceId": "blade",
  "description": "Solar Network API gateway",
  "output": "one or more non-core services are unhealthy",
  "checks": {
    "ring": [
      {
        "componentId": "ring",
        "componentType": "component",
        "status": "pass",
        "time": "2026-10-04T11:42:16Z",
        "source": "registry",
        "links": { "self": "https://api.solian.app/health/ring" }
      }
    ],
    "sphere": [
      {
        "componentId": "sphere",
        "componentType": "component",
        "status": "fail",
        "time": "2026-10-04T11:42:16Z",
        "source": "config"
      }
    ]
  },
  "links": {
    "self": "https://api.solian.app/health"
  }
}
```

`Cache-Control: max-age` mirrors `health.checkIntervalSeconds`, the period at
which the aggregator refreshes the snapshot. Every check carries `source`:
`registry` when the endpoint and health come from a live registered instance,
`config` when Blade is still using the static `[services]` address because the
service has no registration.

```json
{
  "status": "fail",
  "serviceId": "blade",
  "output": "service \"sphere\" is unhealthy",
  "checks": {
    "sphere": [
      {
        "componentId": "sphere",
        "componentType": "component",
        "status": "fail",
        "time": "2026-10-04T04:07:13Z",
        "links": { "self": "https://api.solian.app/health/sphere" }
      }
    ]
  },
  "links": { "self": "https://api.solian.app/health/sphere" }
}
```

### Route Introspection

`GET /.well-known/routes` is public and mounted ahead of the readiness gate.
It reports the configured aliases, the special `routes` table, and the service
each route resolves to after alias canonicalisation:

```json
{
  "aliases": { "dist": "express", "passport": "stargate" },
  "routes": [
    {
      "path": "/.well-known/badges",
      "target": "/.well-known/badges",
      "prefix": true,
      "service": "passport",
      "resolved_service": "stargate"
    }
  ],
  "counts": { "aliases": 2, "routes": 1 }
}
```

### WebSocket Authentication Notes

Current implementation follows `DysonTokenAuthHandler` behavior:

- Token extraction order: `tk` query, `Authorization` header (`Bearer`, `AtField`, `AkField`), `AuthToken` cookie
- Token validation: remote gRPC call to `DyAuthService/Authenticate` using the configured `websocket.authService` target
- Request IP is forwarded to auth service as `ip_address`

### Edge Risk Control

`[rateLimit]` enables per-client token buckets in front of proxied traffic:
reads use the general bucket and get a grace window after a valid proof, while
mutations (`POST`/`PUT`/`PATCH`/`DELETE`), login-challenge opens
(`POST /auth/challenge`, QR/passkey starts), and factor-code requests have
stricter policies. Elevation (`POST /auth/sudo`) opens are exempt: their caller
already holds an authenticated, interactive session, so they never see a
challenge. Factor-code requests (`POST /auth/challenge/{id}/factors/{factorId}`)
always require a fresh proof, even when the read grace window is active.
When a client exceeds a bucket Blade answers `423 Locked` with:

- `X-Captcha-Required: 1`
- `X-Captcha-Header: X-Captcha-Token`
- ApiError code `CAPTCHA_REQUIRED`

The client solves the captcha (for example through Stargate's
`/auth/captcha/verify`, which returns a unified proof JWT) and retries with
`X-Captcha-Token: <jwt>`. Browsers may instead deliver the same token in the
`CaptchaToken` cookie. Blade verifies the RS256 token against Stargate's JWKS
(`<services.stargate.http>/.well-known/jwks` by default), checks expiry,
issuer/audience, token use `captcha`, and the `ip` claim, then grants a grace
window (`captchaGraceSeconds`) and resets the bucket. A token's `jti` is
accepted once. Captcha endpoints, health/status, `/.well-known/*`, preflight
requests, and the relay catalog are exempt so a challenged client can reach
the surface that unblocks it.

```toml
[rateLimit]
enabled = true
requestsPerMinute = 240
burstAllowance = 30
mutationRequestsPerMinute = 60
mutationBurstAllowance = 15
challengeRequestsPerMinute = 4
challengeBurstAllowance = 1
captchaGraceSeconds = 300
captchaCookieName = "CaptchaToken"
captchaJwksUrl = "http://stargate:5000/.well-known/jwks"
captchaIssuer = "https://api.solian.app"
captchaAudience = "https://solian.app"
```

Each `requestsPerMinute` field is the sustained refill and its `burstAllowance`
adds to the one-minute accumulated bucket capacity. A fresh proof resets the
current bucket, but only reads receive the time-based grace bypass; mutations
and challenge opens keep counting against their stricter buckets.

### Website Coverage

`[websites]` configures Host-based reverse proxy rules for service web pages
and outside sites, and covers those websites with the same risk buckets:

```toml
[websites]
captchaPageUrl = "https://id.solian.app/auth/captcha"

[[websites.domains]]
host = "id.solian.app"
service = "stargate"                 # service web page: path preserved, no /api

[[websites.domains]]
host = "solian.app"
upstream = "http://app:3000"         # explicit http(s) URI for outside services

[[websites.domains.routes]]
path = "/docs"
prefix = true
target = "/"
upstream = "https://docs.example.com"
```

- A matching Host is proxied straight to the service's web server or the
  configured `upstream` URI. The request path is preserved; Blade never adds
  `/api` for website domains.
- `routes` match before the domain default. `prefix = true` replaces the
  matched prefix with `target`; without `target` the path stays intact.
- Browser document navigations on configured websites that trigger a risk
  bucket are redirected (`302`) to `<captchaPageUrl>?redirect_uri=<original>&mode=managed`
  instead of receiving the API `423` JSON response. Static assets and XHR
  subresources are not captcha-gated, so the captcha page and normal page
  assets load even while a client is challenged.
- In `mode=managed`, the captcha page exchanges the proof for a unified JWT,
  stores it in the `CaptchaToken` cookie (shared on the deployment's cookie
  domain), and redirects back to the original URL without adding `?captcha_tk`.
  The banner on the captcha page names the target website. For hosts outside
  the captcha page's cookie domain, Blade's `/__blade/captcha/callback`
  handoff sets a first-party cookie and redirects back.
- Per-site risk can be tuned with `risk` on a domain (`low`, `normal`, `high`,
  `strict`, or `always`) and with `riskRules` for specific paths. `low` doubles
  the bucket capacity/refill, `high` halves it, and `strict` quarters it.
  `always` requires a captcha proof for matching requests and keeps a scoped
  grace window after a valid proof. Rules match exact paths by default,
  prefixes with `prefix = true`, or Go regular expressions with
  `regex = true`.

```toml
[[websites.domains]]
host = "src.solsynth.dev"
upstream = "http://sweetcompute:3000"
risk = "high"

[[websites.domains.riskRules]]
path = "/compare"
prefix = true
risk = "always"

[[websites.domains.riskRules]]
path = "^/[^/]+/[^/]+/compare(/|$)"
regex = true
risk = "always"
```

## Request Flow

```
Client Request
    ↓
Risk Control (per-client token bucket; 423 + captcha proof → grace)
    ↓
Readiness Middleware (503 if core services unhealthy)
    ↓
Reverse Proxy (routes based on path)
    ↓
Backend Service
```
