# Verification commands

## Unit / characterization / embedded JavaScript

```sh
go test -count=1 ./...
go test -race -count=1 ./...   # requires a supported CGO/C toolchain
go vet ./...
make test-ui                 # requires Node.js 18+; no silent JS skip
make build                   # target-native c-shared plugin
```

`page_test.go` obtains the HTML directly from `usagePageHTML()`, writes it to a
Go test temp directory and executes `page.test.cjs` with Node's built-in test
runner. There is no separate production JavaScript copy. The Node tests use
random synthetic credentials and mocked network/DOM boundaries; they do not
log in to any real account. Go backend tests use `t.TempDir()` databases/logs.

On Windows set `TMP`, `TEMP`, `TMPDIR` and `GOTMPDIR` to an existing **native
absolute path** if Git Bash supplies `/tmp`. A Linux WSL run needs Linux Go,
Node and a C compiler; a Windows Node executable cannot read Linux temp paths.

## Real CPA / Management Center integration

`browser.integration.cjs` is an **opt-in, destructive disposable-lab test**.
Never use a real database, access log, credential, production server or copied
operational configuration. It edits model prices and exchange rates, appends an
expired fixture, and invokes cleanup. It rejects non-loopback origins and
requires both an explicit opt-in and the named audit lab path.

The verified setup uses:

- CPA v8.0.51 official Linux amd64 binary (verify its published SHA-256).
- CPAMC v1.27.3 official `management.html`, served from the CPA `static/` directory.
- The newly built `usage-statistics.so` in an isolated `plugins/` directory.
- `server.host: 127.0.0.1`, port `18317`, `management.allow-remote: false`.
- For the remote-denial test only, `server.trusted-proxies: [127.0.0.1]`.
- `management.disable-auto-update-panel: true`, local auth directory, no provider
  credentials or client API keys, and `-local-model`.
- Plugin configuration with explicit absolute **new** log/database paths,
  poll interval 1 second, detail retention 365 days, aggregate retention 730 days,
  and `write-access-log: false`.
- Four JSONL fixtures dated 0, 3, 14 and 60 days ago (not in the future): first two
  use `gpt-4o`, last two `gpt-4o-mini`; each has prompt_tokens=1000000,
  completion_tokens=500000 and total_tokens=1500000. Use a one-minute safety margin.
- Generate a random management key solely for the lab. Store it in the lab's
  `fixture-credential.json` as `{ "key": "<generated fixture value>" }` and use the
  same value in the disposable CPA config. Do not put real account keys here.

Install Playwright outside the project if desired, then point to it explicitly:

```sh
CPA_DISPOSABLE_LAB=yes \
CPA_TEST_ORIGIN=http://127.0.0.1:18317 \
CPA_TEST_LAB=/absolute/path/containing/cpa-usage-auth-audit/lab \
CPA_TEST_BROWSER=/absolute/path/to/chrome \
PLAYWRIGHT_MODULE=/absolute/path/to/node_modules/playwright \
node tests/browser.integration.cjs
```

The browser logs in through stock CPAMC, checks its remembered-login behavior,
opens the real plugin iframe, tests ranges/currencies/settings/cleanup and
reads back writes. It checks all 11 management routes without a key and remote
management refusal. It then injects **only timing/transport failures** to test
logout handling and queue stopping; normal data checks are not mocked.

Outputs in the lab directory:

- `browser-results.json`: machine-readable assertion results.
- `before-restart.json`: persisted values to compare after real restart.
- `dashboard.png`: actual screenshot.

Run restart and disable/enable separately with the lab host, compare the above
snapshot, and verify the access.log hash is unchanged by lifecycle actions.
The task's recorded results are in `docs/verification-results.json`. Reusing a
lab changes rule versions/cleanup counts, so a fresh per-run directory is
preferred. Preserve old database/log evidence instead of deleting it.

Stop only the lab process after verification, with PID/executable identity checks.
Operating-system/libc compatibility of the produced library must still be
checked against the actual deployment target before installation.
