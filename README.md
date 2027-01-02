# Godis

A small Redis desktop client written in Go with [MyGo](https://mygo.run) native UI. No WebView, no Electron — the macOS arm64 DMG is about 6.6 MiB.

![Godis workspace](images/screenshot.png)

Connections are read-only by default. Flip the switch in the top bar when you need to write.

## What it does

- Standalone, Sentinel, Cluster, or auto-detect. TLS and SSH tunnels can be used together.
- On connect it only loads the first level (databases or cluster shards). Deeper levels are scanned with `SCAN MATCH` when you open a node, so big keyspaces don't stall the app.
- View and edit String, Hash, List, Set, ZSet and Stream. Large strings preview the first 256 KB, with "Load all" up to 1 MB.
- Literal / Glob / Regex search, type filter, multi-select and batch delete, single-key JSON export, and a read-only command console.
- Passwords go to the system keychain, and connection import/export strips them.
- About has a "Check for updates" button; it checks GitHub and opens the release page, nothing is installed automatically.

Shortcuts: `Cmd/Ctrl+K` search, `Cmd/Ctrl+J` console, `Cmd/Ctrl+N` new connection, `Cmd/Ctrl+R` refresh, `→` / `←` expand and collapse.

## Install

macOS with Homebrew:

```sh
brew tap tamolab/tap
brew install --cask --no-quarantine godis
brew upgrade --cask godis
```

`--no-quarantine` is needed until the macOS builds are notarized. Homebrew installs skip the in-app update check; About shows the `brew upgrade` command instead.

Or download from [Releases](https://github.com/Tamolab/Godis/releases/latest). With `wget`:

```sh
VERSION=0.8.0
wget "https://github.com/Tamolab/Godis/releases/download/v${VERSION}/godis-${VERSION}-arm64.dmg"
```

Change the filename for your platform: `godis-<ver>-amd64.dmg` (Intel macOS), `godis-setup-<ver>-amd64.exe` / `-arm64.exe` (Windows), `godis-<ver>-linux-amd64.tar.gz` / `-arm64.tar.gz`, `.deb` or `.rpm` (Linux). On macOS, right-click → Open on first launch while the build is ad-hoc signed.

## Build

Go 1.27+, no cgo.

```sh
go run ./cmd/godis
make build        # package for this machine into build/<os>-<arch>/
make build-all    # all 6 targets
```

## Caveats

- Expanding a node runs a full `SCAN MATCH` over that prefix. A node shows up to 500 direct children and the key list pages up to 5,000 keys.
- Keep pre-expand depth at 0 on large databases. Stream views show the latest 100 entries.
- No `ProxyJump` chains, no cluster replica reads, no TLS min-version / ALPN settings.
- Regex search and `SCAN TYPE` on Redis < 6 filter on the client. Empty databases need `CONFIG`.

## Support

| WeChat 赞赏 | PayPal |
| :---: | :---: |
| <img src="internal/app/assets/wechat-donate.png" alt="WeChat 赞赏" width="160"> | [paypal.me/wanjun0](https://www.paypal.com/paypalme/wanjun0) |

Same options are in the app via the heart button in the top bar.

## License

[AGPL-3.0-only](LICENSE) ([NOTICE](NOTICE)), with a [commercial license](LICENSING.md) available. Contributions require the [CLA](CLA.md).
