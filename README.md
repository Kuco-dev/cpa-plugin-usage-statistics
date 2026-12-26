# Usage Statistics — CLIProxyAPI Plugin

**English** | [한국어](README_KO.md)

`usage-statistics` is a CLIProxyAPI dynamic library plugin that collects token
usage from `logs/access.log` (JSON Lines), stores normalized events in SQLite
(`data/stats.db`), and exposes a **Usage & Cost** page in the Management
Center plus a Management API under `/v0/management/usage-statistics/`.

No CLIProxyAPI or Management Center source changes are required. The menu
appears automatically via the plugin resource system, so the stock
`management.html` (auto-downloaded by CLIProxyAPI) keeps working — routing,
refresh, dark mode, and the single-HTML production build are all handled by
the unmodified Management Center.

## Features

- **Incremental log collection** — resumes from the last byte offset,
  detects log rotation and truncation, holds a truncated final JSON line and
  re-processes it on the next run, survives server restarts
- **Duplicate prevention** — HMAC-SHA256 fingerprint over normalized fields
  plus file identity and byte offset (raw log lines are never persisted)
- **Cost calculation** — per-model USD per 1M token pricing rules with
  versioning, integer nano-USD arithmetic to avoid floating point drift,
  historical costs change only on explicit recalculation
- **USD/KRW currency toggle** — costs are stored in USD; KRW is a
  display-time conversion using a manually configured rate (no external
  exchange-rate API). When unset the UI shows "rate not configured", never ₩0
- **Retention policy** — 365-day detail retention by default, daily
  aggregates built before deletion, cleanup runs at most once per 24h,
  transactional deletes
- **Honest UI** — fields absent from the log (provider, latency, TTFT,
  status code, …) are reported as not collected instead of fabricated zeros;
  the frontend builds itself from the capabilities endpoint

## Architecture

Layers (isolated so future CLIProxyAPI changes stay contained):

| Layer | File | Role |
| --- | --- | --- |
| ABI adapter | `abi.go` | C ABI entry points (cgo) |
| RPC dispatch | `plugin.go` | plugin.register / usage.handle / management.* |
| Config | `config.go` | YAML parsing, install-root-relative path resolution |
| Log input adapter | `collector.go` | incremental JSONL tailing, rotation/truncate detection |
| Schema adapter + normalization | `schema.go` | 5-field JSONL → normalized event, HMAC fingerprint |
| Storage | `store.go` | SQLite (pure-Go `modernc.org/sqlite`, WAL, migrations) |
| Pricing engine | `pricing.go` | integer nano-USD arithmetic |
| Service | `service.go` | lifecycle, poll loop, daily retention, usage.handle → access.log |
| Management API | `management.go` | summary / timeseries / models / events / pricing / exchange-rate / cleanup / health / capabilities |
| Admin UI | `page.go` | embedded HTML page (USD/KRW toggle, charts, dark mode) |

### Data flow

```
CLIProxyAPI request → usage.handle(UsageRecord)
    → (write-access-log: true) append 5-field JSONL to logs/access.log
logs/access.log → collector (10s poll, incremental offset)
    → normalize + HMAC fingerprint → SQLite data/stats.db
Management Center → plugin menu "Usage & Cost" (iframe)
    → /v0/management/usage-statistics/* (Bearer management key)
```

Only one ingestion path exists (the log file), so records from `usage.handle`
and records written by any other producer are never double counted; the
fingerprint (HMAC-SHA256 over normalized fields + file identity + byte offset)
also dedupes re-reads while keeping legitimately identical requests at
different offsets.

The confirmed log schema is exactly:

```json
{"timestamp":"...","model":"...","prompt_tokens":0,"completion_tokens":0,"total_tokens":0}
```

Fields that do not exist in this log (provider, latency, TTFT, status code,
cache/reasoning tokens, …) are reported as `false` in the capabilities
endpoint and the UI shows "수집되지 않음" instead of fabricating zeros.

## Build

Requires Go 1.26+ and CGO (a C toolchain). On the deployment server the
easiest path matches the CLIProxyAPI builder image:

```bash
# linux .so built inside golang:1.26-bookworm (same base as CLIProxyAPI's Dockerfile)
make docker-build
# or natively:
make build            # produces dist/usage-statistics.{so|dylib|dll}
make test             # Go suite; Node.js 18+ also runs page JavaScript tests
make test-ui          # requires Node.js; fails instead of skipping frontend tests
```

## Install (Docker Compose)

Verified container facts (CLIProxyAPI main `f71ec0eb`, v7.2.95): WORKDIR is
`/CLIProxyAPI` (not `/app`), single instance, root user, and the stock
compose file already mounts `./logs:/CLIProxyAPI/logs` and
`./plugins:/CLIProxyAPI/plugins`.

1. Copy the plugin binary to the host plugins directory:

   ```bash
   cp dist/usage-statistics.so /path/to/CLIProxyAPI/plugins/usage-statistics.so
   ```

2. Add the persistent data volume — copy
   `deploy/docker-compose.override.yml` next to `docker-compose.yml`:

   ```bash
   cp deploy/docker-compose.override.yml /path/to/CLIProxyAPI/
   ```

3. Merge `deploy/config.snippet.yaml` into `config.yaml` (`plugins:` section).

4. Restart:

   ```bash
   docker compose up -d
   ```

5. Log in to the Management Center at the **same origin as CPA** with
   **Remember password** enabled, then open **Usage & Cost**. The dashboard
   automatically reuses that saved login; it has no key input, Connect button,
   or separate credential storage. If the saved login is unavailable or rejected,
   renew the Management Center login and reload the dashboard.

### Authentication compatibility and limits

- CPAMC v1.27.3 uses `cli-proxy-auth` with `enc::v2::` reversible obfuscation
  (salt + host, no user agent). Verified legacy `enc::v1::` saved logins remain
  supported. Plaintext, standalone legacy keys, unknown formats, cross-origin
  embeddings, and saved API bases that do not match this origin are rejected.
- This is a **read-only compatibility adapter**, not a public session API.
  CPAMC does not currently pass its in-memory login to plugin iframes. Therefore
  memory-only logins (Remember password off), separate frontend origins, and
  reverse-proxy subpath bases are not supported by this plugin-only solution.
- The plugin never writes a management key to localStorage/sessionStorage, HTML,
  or URLs. CPAMC itself still stores the remembered key with reversible XOR;
  this is **not encryption** and does not remove that pre-existing exposure.
- Every read and mutation uses the same authenticated API function. Requests
  are serialized; a 401/403 or indeterminate transport failure blocks further
  submissions of that credential within the page, including after switching
  between saved logins. There is no automatic authentication retry.
  reloading a rejected login: a fresh document cannot retain the rejection state
  without additional persistence, and CPA bans repeated failures.
- Cookies do not authenticate the Management API. CPA still validates the
  Bearer header and the remote-management restriction. Public resources serve
  only the HTML shell; data, pricing, exchange rate and cleanup remain protected.
- To support every login without browser-persisted keys, a separately approved
  Management Center change is required: a source/origin-checked, route-allowlisted
  parent request broker that never sends the key to the iframe. No host changes
  are included here.

### SDK and ABI

The dependency stays at `github.com/router-for-me/CLIProxyAPI/v7 v7.2.95`.
CPA v8.0.51 uses native ABI 1 and RPC schema 10, and explicitly accepts older
plugin schemas including this plugin's schema 1. Plugin management/resource
paths still use `/v0/management` and `/v0/resource/plugins`; CPAMC's core API
move to `/v8/management` does not move plugin routes. Do not blindly upgrade
SDK or rewrite those prefixes. See `docs/AUTH_COMPATIBILITY_KO.md` for evidence
and the verification boundary.

### Single writer

One CLIProxyAPI instance + one SQLite writer is the supported topology (the
plugin runs inside the single CPA process). Do not run multiple replicas
against the same `data/stats.db`. For replicas, either restrict the plugin to
one instance or move to an external multi-writer database.

## Management API

All routes require the standard management authentication
(`Authorization: Bearer <key>` or `X-Management-Key`):

```
GET  /v0/management/usage-statistics/capabilities
GET  /v0/management/usage-statistics/summary?from=&to=
GET  /v0/management/usage-statistics/timeseries?from=&to=&bucket=hour|day
GET  /v0/management/usage-statistics/models?from=&to=
GET  /v0/management/usage-statistics/events?from=&to=&model=&limit=&offset=
GET  /v0/management/usage-statistics/health
GET  /v0/management/usage-statistics/pricing
PUT  /v0/management/usage-statistics/pricing     {"model","inputPricePerMillion","outputPricePerMillion","recalculate":false}
GET  /v0/management/usage-statistics/exchange-rate
PUT  /v0/management/usage-statistics/exchange-rate  {"rate":1380,"sourceName":"..."}
POST /v0/management/usage-statistics/cleanup
```

Resource page (menu): `GET /v0/resource/plugins/usage-statistics/usage`

## Pricing and currency semantics

- Costs are computed and stored in **USD** (`estimated_cost_usd`); the
  applied `pricing_rule_id`/`pricing_rule_version` is recorded per event.
- Changing a model price creates a new rule version. Past events keep their
  recorded cost unless the administrator explicitly requests recalculation
  (`"recalculate": true`).
- KRW is a display-time conversion using the manually configured USD/KRW
  rate. When no rate is set the UI shows **환율 미설정** ("exchange rate not
  configured"), never ₩0.
- No external exchange-rate API is called; the rate is manual by design.
- Internal cost arithmetic uses integer nano-USD to avoid floating point
  accumulation drift (covered by tests).

## Retention

- Detail events: `retention-days` (default 365).
- Daily aggregates: `aggregate-retention-days` (0 = same as detail).
- The cleanup job runs at most once per 24h (checked hourly and on startup),
  aggregates expiring rows into `daily_usage_aggregates`, then deletes them
  in one transaction. Changing the retention setting never deletes data
  immediately; deletion happens only in the scheduled/explicit cleanup run.

## Backup / restore / rollback

```bash
# Backup (container running is fine thanks to WAL, but pause for consistency):
docker compose stop
cp data/stats.db data/stats.db.bak   # plus stats.db-wal/-shm if present
docker compose start

# Restore:
docker compose stop
cp data/stats.db.bak data/stats.db
rm -f data/stats.db-wal data/stats.db-shm
docker compose start

# Rollback (disable the plugin):
#   1. Set plugins.configs.usage-statistics.enabled: false in config.yaml, or
#   2. Remove plugins/usage-statistics.so
# Then: docker compose restart
# The stats database and logs are left untouched.
```

## Update

```bash
make docker-build
cp dist/usage-statistics.so /path/to/CLIProxyAPI/plugins/usage-statistics.so
docker compose restart
```

Schema migrations run automatically (see `schema_migrations`).

## Server verification checklist

```bash
docker compose build --no-cache   # only if building the CPA image locally
docker compose up -d
docker compose ps
docker compose logs --tail=200
```

1. CLIProxyAPI starts; log shows the plugin registered.
2. Management Center login works.
3. "Usage & Cost" menu is visible.
4. Existing `logs/access.log` lines are ingested (`summary.events` > 0).
5. New requests appear incrementally (poll interval 10s).
6. `data/stats.db` exists on the host volume.
7–8. `docker compose restart` / `down && up -d`: data persists.
9. USD/KRW toggle works after setting an exchange rate.
10. Without a rate, KRW shows "환율 미설정" (rate not configured).
11. `POST .../cleanup` removes >365d fixtures and records aggregates.
12. Existing admin features unaffected (plugin adds routes only).
13. `management.html` remains the stock auto-downloaded asset.
