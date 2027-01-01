# Changelog

All notable changes to Godis are recorded here. The GitHub release body is
shown in the in-app update dialog, so keep the release notes short and
user-facing.

## 0.8.0 - 2027-01-01

### Added

- Native MyGo desktop UI (no WebView) for standalone, Sentinel and Cluster
  Redis, with layered on-demand key tree loading and a dedicated scan pool.
- Read-only by default; Writable mode with confirmation for staging and
  production connections, and a backend read-only guard for every write.
- Key tree with type chips, multi-selection (including across databases and
  shards), batch delete, Literal / Glob / Regex search and type filters.
- Viewers and editors for String, Hash, List, Set, Sorted set and Stream,
  TTL editing, rename, copy, create and single-key JSON export.
- Connection modes: Auto / Standalone / Sentinel / Cluster, TLS (custom CA,
  client certificates) and SSH tunnels (password, key, ssh-agent, known_hosts).
- Command console with per-connection history and read-only command allowlist.
- Connection import/export without passwords, remembered pane widths,
  session-only light/dark toggle and keyboard shortcuts.
- Lightweight in-app update check: About's **Check for updates…** queries
  the latest GitHub release, compares versions and opens the release page
  to download the installer; Homebrew Cask installs show
  `brew upgrade --cask godis` instead. About also links to the GitHub
  repository.
- Support button in the top bar (heart icon) with WeChat Pay QR code and
  PayPal donation options, mirrored in the README.
- Packaging for macOS (arm64 / amd64), Windows (amd64 / arm64) and Linux
  (amd64 / arm64), with AGPL-3.0-only licensing and a CLA for contributions.

### Fixed

- Scope-qualified key type lookup no longer mixes types of same-named keys
  from different databases.
- Filtered tree rows are cached instead of being rebuilt on every repaint;
  "Load more" merges pages in linear time.
- Focus rings use a crisp 1px border instead of a spread shadow that left
  corner notches on rounded inputs.
