# Godis

A Redis desktop client built on [MyGo](https://mygo.run) **native UI** (no WebView, no HTML/JS). After connecting it lists only the first level (databases / shards) and **loads deeper levels on demand when you open a node**. Read-only by default; one click in the top bar enables writable mode.

![Godis workspace](images/screenshot.png)

## Advantages

| Area | Details |
| --- | --- |
| **Size · Lightweight** | No WebView or browser engine — drawn with Go + MyGo native controls; the macOS arm64 DMG is **6.5 MiB** (19.2 MB binary) |
| **Performance · Large keyspaces** | Layered on-demand scanning, dedicated scan pool isolated from interactive reads, bounded memory, cached and incremental rendering |
| **UI · Native feel** | Borderless single-panel layout, flat fills, light/dark themes that follow the system |
| **Platforms · Everywhere** | macOS, Windows and Linux (arm64 + amd64) from one Go codebase |
| **Security · Safe by default** | Read-only by default, TLS and SSH transport security, passwords kept in the system keychain |
| **Features · Daily troubleshooting** | All connection modes, browsing and editing, search and batch actions, export and CLI history |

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
- **Lightweight update check & distribution** — About has **Check for updates…**, which asks the GitHub API for the latest release, compares versions and opens the release page to download the installer; Homebrew Cask installs skip the in-app check and show `brew upgrade --cask godis` instead. macOS and Windows builds can be code-signed and notarized through CI secrets.

## Install

Download the installer for your platform from the [latest release](https://github.com/Tamolab/Godis/releases/latest), or install from the terminal.

### Homebrew Cask (macOS)

```sh
brew tap tamolab/tap
brew install --cask --no-quarantine godis
brew upgrade --cask godis      # upgrade to the latest version
```

`--no-quarantine` is needed while macOS builds are ad-hoc signed (no Apple notarization). Homebrew installs skip the in-app update check; About shows `brew upgrade --cask godis` instead.

### Command-line download with `wget`

You can also fetch a release asset directly from a terminal with `wget` (or `curl -L`). Set `VERSION` to the release you want:

```sh
VERSION=0.8.0
BASE="https://github.com/Tamolab/Godis/releases/download/v${VERSION}"
wget "${BASE}/godis-${VERSION}-arm64.dmg"   # macOS Apple Silicon
```

| Platform | Release asset |
| --- | --- |
| macOS (Apple Silicon / Intel) | `godis-<version>-arm64.dmg`, `godis-<version>-amd64.dmg` |
| Windows (amd64 / arm64) | `godis-setup-<version>-amd64.exe`, `godis-setup-<version>-arm64.exe` |
| Linux (amd64 / arm64) | `godis-<version>-linux-amd64.tar.gz` / `-arm64.tar.gz`, `godis_<version>_amd64.deb` / `_arm64.deb`, `godis-<version>-1.x86_64.rpm` / `-1.aarch64.rpm`, `install.sh` |

On macOS, open the DMG and drag `Godis.app` into Applications (right-click → Open on first launch while the build is ad-hoc signed). On Linux, unpack the tarball or install the `.deb` / `.rpm`.

## Build & run

Requires Go 1.27+ (the toolchain comes through `GOTOOLCHAIN`); no cgo. The MyGo build CLI is a pinned Go tool (`go tool mygo`).

```sh
go run ./cmd/godis       # run directly
make dev                 # MyGo dev app with inspector
make build               # package for the current platform → build/<os>-<arch>/
make build-all           # macOS (arm64 + amd64), Windows and Linux (amd64 + arm64)
```

## Known limitations

- Each expanded tree node is one full `SCAN MATCH` pass; a node keeps at most 500 direct children (shown as `500+`, all visible in the key list) and the key list pages up to 5,000 keys.
- Pre-expand depth 1 scans every database on connect — keep the default 0 for large databases. Stream views show the latest 100 entries.
- SSH jump hosts do not verify fingerprints unless a `known_hosts` file is given; `ProxyJump` chains are not supported. Cluster replica reads are not routed; TLS exposes no min-version/ALPN settings.
- Regex search (and `SCAN TYPE` on Redis < 6) filters on the client, so it may scan more keys than Literal / Glob. Empty databases need `CONFIG`; `SCAN TYPE` needs Redis 6+.

## Support

If Godis saves you time, consider supporting its development — the same options are available in the app from the heart button in the top bar, right before the theme toggle:

| WeChat 赞赏 | PayPal |
| :---: | :---: |
| <img src="internal/app/assets/wechat-donate.png" alt="WeChat 赞赏" width="180"> | [Donate via PayPal](https://www.paypal.com/paypalme/wanjun0) |

## License & contributing

- **AGPL-3.0-only** — see [`LICENSE`](LICENSE) and [`NOTICE`](NOTICE).
- **Dual licensing**: a commercial license is available for closed-source use without AGPL obligations; see [`LICENSING.md`](LICENSING.md).
- **Contributions** require accepting the [CLA](CLA.md); acceptance is recorded in [`CLA-SIGNATURES.md`](CLA-SIGNATURES.md). CI posts instructions when it is missing.
