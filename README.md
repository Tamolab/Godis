# Godis

A Redis desktop client built on [MyGo](https://mygo.run) **native UI** (no WebView, no HTML/JS). After connecting it lists only the first level (databases / shards) and **loads deeper levels on demand when you open a node**. Read-only by default; one click in the top bar enables writable mode.

![Godis workspace](docs/screenshot.png)

> Design notes live in [`docs/design.md`](docs/design.md) (Chinese; historical concept plus implementation log); the current interactive prototype is [`docs/godis-redesign.html`](docs/godis-redesign.html), a product introduction is in [`docs/PRODUCT.md`](docs/PRODUCT.md), engineering conventions and MyGo pitfalls in [`docs/DEVELOPMENT.md`](docs/DEVELOPMENT.md), and release steps in [`docs/RELEASING.md`](docs/RELEASING.md) (all Chinese except the prototype).

## Highlights

- **Layered on-demand tree** — only databases (standalone) or master shards (cluster) load on connect; opening a node scans its next level with `SCAN MATCH prefix*`. No full keyspace pre-scan unless you set pre-expand depth to 1. Large scans cap their dedupe set at 100,000 keys, warn in a banner and can be **stopped** immediately (in-flight SCAN is cancelled; a stopped node keeps its children and offers "Scan again").
- **Concurrent, adjustable loading** — 2 scan workers by default, up to 4 (matching the dedicated scan connection pool, separate from interactive reads). Change concurrency live from the load-queue overlay; partial commits send only added/changed children.
- **All connection modes** — Auto / Standalone / Sentinel / Cluster. Auto reads `INFO cluster`; Sentinel supports its own credentials; a cluster discovered from one seed address shows every master and replica (role, address, slots) in the overview and Server Info card.
- **Secure by default** — new connections are read-only and every write is rejected in the backend; passwords live in the system keychain (falling back to a 0600 file). **TLS** (custom CA, client certificate, skip-verify) and **SSH tunnel** (password / private key / ssh-agent / known_hosts) are supported, including together.
- **Browsing & editing** — key tree with type chips, multi-selection (`Cmd/Ctrl`-click, `Shift`-click) and batch delete; key list with Literal / Glob / Regex search, type filter and "Load more" that resumes the SCAN cursor; viewers for String / Hash / List / Set / ZSet / Stream; large Strings preview the first 256 KB with "Load all" up to 1 MB; rename, copy, TTL, create and delete keys update the tree immediately; right-click a database to add a key and click the inspector's key name to copy it.
- **Cluster-aware input** — single-key JSON export, connection import/export **without passwords**, remembered split widths, per-connection CLI history; the top bar switches between saved connections.
- **Command console** — raw commands with quoting/escaping, history and redis-cli style replies; in read-only mode only allowlisted read commands run.
- **Auto reconnect** — PING heartbeat every 5 s with 0.4 s → 3 s backoff, rebuilding the session when the server returns; Disconnect stops retrying.
- **Native single-panel UI** — borderless, flat fills, light/dark follows the system with a session-only toggle in the top bar; keyboard navigation (`→` expand, `←` collapse, `Cmd/Ctrl+K` search, `Cmd/Ctrl+J` CLI, `Cmd/Ctrl+Enter` save, `Cmd/Ctrl+N` new connection, `Cmd/Ctrl+R` refresh).
- **Signed updates & distribution** — About has **Check for updates…**, backed by MyGo's updater (Ed25519-signed manifests and delta updates from GitHub Releases); Homebrew Cask installs skip in-app updates and show `brew upgrade --cask godis` instead. macOS and Windows builds can be code-signed and notarized through CI secrets.

## Build & run

Requires Go 1.27+ (the toolchain comes through `GOTOOLCHAIN`); no cgo. The MyGo build CLI is a pinned Go tool (`go tool mygo`).

```sh
go run ./cmd/godis       # run directly
make dev                 # MyGo dev app with inspector
make build               # package for the current platform → build/<os>-<arch>/
make build-all           # macOS (arm64 + amd64), Windows and Linux (amd64 + arm64)
```

`make build` packages per [`mygo.json`](mygo.json): macOS `.app` + `.dmg`, Windows `.exe` + NSIS installer, Linux binary + tar.gz / deb / rpm / PKGBUILD. Packaging this platform's installers needs its own tools (e.g. `makensis` on Windows builds); cross-compiling the binaries works from any OS.

Runtime: macOS 13+, Windows 10+, or Linux with GTK 4.14+ (system keyring needs `libsecret`; otherwise passwords fall back to `connections.json`). Releases are ad-hoc signed on macOS for now (no Apple certificate yet); the release workflow can pick up `macos.signingIdentity` + `macos.notarize` and `windows.certificate` from repository secrets later without code changes. Until notarized, macOS users open the app via right-click → Open, or install the cask with `--no-quarantine`.

### Releases & updates

- Tag `v<version>` (matching `mygo.json`) to run [`.github/workflows/release.yml`](.github/workflows/release.yml): it creates a draft release, builds every platform with `go tool mygo build -platform … -upload` (installers plus signed `update-<platform>.json`, update archives, delta updates and `install.sh`), then publishes it. Prerelease tags (with `-`) stay prereleases.
- The app checks `updates` in [`mygo.json`](mygo.json) (`publicKey`, `github: badnotes/Godedis`, `changelog: CHANGELOG.md`). Bump the version in `mygo.json`, `internal/version/version.go` and `CHANGELOG.md` together; a test keeps the first two in sync.
- Homebrew (macOS): `brew tap badnotes/tap && brew install --cask godis`. On each stable release [`.github/workflows/homebrew.yml`](.github/workflows/homebrew.yml) runs [`scripts/update-homebrew-cask.sh`](scripts/update-homebrew-cask.sh) to refresh `Casks/godis.rb` in `badnotes/homebrew-tap` with per-architecture sha256 values.
- Secrets, signing/notarization, the tap setup and troubleshooting are documented in [`docs/RELEASING.md`](docs/RELEASING.md).

CI (`.github/workflows/ci.yml`) runs `go vet`, `go tool mygo vet`, the full test suite, a 6-target cross compile and macOS/Linux packaging smoke tests. Passwords use `mygo.Secrets`: packaged builds use `com.badnotes.godis`, `make dev` uses `com.badnotes.godis.dev`, `go run` uses `Godis` — three independent keychain entries.

On first launch there are no connections: click "New connection", enter `host:port` (comma-separated for several) and connect.

## Tests

Tests start their own temporary `redis-server` (standalone, sentinel, TLS, 3-node cluster, fake RESP, in-process SSH jump host / ssh-agent) and skip integration parts when the binary is missing.

```sh
make test                                                                 # uses redis-server / redis-cli on PATH
REDIS_SERVER=/path/redis-server REDIS_CLI=/path/redis-cli go test -p 1 ./... -race
GODIS_SHOTS=/tmp/shots REDIS_SERVER=/path/redis-server go test ./internal/app -run TestShots
```

- `internal/tree`: layered loader — on-demand default, level order, concurrency, incremental commits, stop/rescan, abort cancellation, dedupe cap and warnings.
- `internal/redisx`: profiles, mode detection, `KeyScan` paging/abort, read-only guard, values and writes for every type, export/import, TLS, SSH, keychain, timeout and retry behaviour.
- `internal/app`: `ui.Tester` driven flows — connection validation, tree and key list, search modes, type filter, multi-selection, export, editors, dialogs, console, batch operations, reconnect, overlays, theme toggle and screenshots.
- `internal/glob`, `internal/version`, `cmd/godis`: glob escaping, version/manifest sync, Homebrew install detection and keychain round trip.

## Layout

```
cmd/godis/            entry point: one native UI window
internal/redisx/      Redis access: profile, conn, mode detection, keyscan, ssh, tls, secrets, exec, layout, history, stats
internal/glob/        Redis glob escaping (shared by redisx and tree)
internal/tree/        UI/Redis-independent layered loading engine (injectable Source, per-depth queues, incremental events)
internal/app/         MyGo native UI: state, session, explorer/tree, key ops, value views, dialogs, console, theme, icons
internal/version/     application version shared with the UI (kept in sync with mygo.json by a test)
docs/                 design notes, product introduction, development guide, release guide, screenshot, brand assets
packaging/homebrew/   Homebrew Cask template (filled in by scripts/update-homebrew-cask.sh)
scripts/              release helpers (Homebrew Cask update)
CHANGELOG.md          release notes, also shown in the in-app update window
mygo.json             MyGo app config (name, identifier, version, updates, packaging, Linux metadata)
resources/icon.png    app icon (per-platform icons generated at build time)
.github/workflows/    CI, CLA check, release, Homebrew tap update
```

A few invariants worth knowing:

- `tree.Loader` keeps a queue per depth; workers only take a task when no shallower task is running (strict level order), and user expansions jump the queue. Events are immutable snapshots (`EvScopes`, `EvChildren`, `EvNode`, `EvProgress`, `EvWarn`); the UI merges them on the main thread, and a node with the same key only updates its signal.
- A node that is both a key and a prefix is merged (`IsKey && HasChildren`).
- Tree scans use their own per-scope connection pool, so background scans never consume interactive read/write connections.

## Known limitations

- Each expanded tree node is one full `SCAN MATCH` pass; a node keeps at most 500 direct children (shown as `500+`, all visible in the key list) and the key list pages up to 5,000 keys.
- Pre-expand depth 1 scans every database on connect — keep the default 0 for large databases. Stream views show the latest 100 entries.
- SSH jump hosts do not verify fingerprints unless a `known_hosts` file is given; `ProxyJump` chains are not supported. Cluster replica reads are not routed; TLS exposes no min-version/ALPN settings.
- Regex search (and `SCAN TYPE` on Redis < 6) filters on the client, so it may scan more keys than Literal / Glob. Empty databases need `CONFIG`; `SCAN TYPE` needs Redis 6+.

## License & contributing

- **AGPL-3.0-only** — see [`LICENSE`](LICENSE) and [`NOTICE`](NOTICE).
- **Dual licensing**: a commercial license is available for closed-source use without AGPL obligations; see [`LICENSING.md`](LICENSING.md).
- **Contributions** require accepting the [CLA](CLA.md); acceptance is recorded in [`CLA-SIGNATURES.md`](CLA-SIGNATURES.md). CI posts instructions when it is missing.
