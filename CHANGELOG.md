# Changelog

All notable changes to Godis are recorded here. The section for a version is
shown in the in-app update window, so keep a heading in the form `## 0.1.0`
(or `## [0.1.0] - 2026-12-31`).

## 0.1.0 - 2026-12-31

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
- Native update window powered by MyGo's signed updater, checking GitHub
  releases with Ed25519-signed manifests and delta updates.
- Packaging for macOS (arm64 / amd64), Windows (amd64 / arm64) and Linux
  (amd64 / arm64), with AGPL-3.0-only licensing and a CLA for contributions.

### Fixed

- Scope-qualified key type lookup no longer mixes types of same-named keys
  from different databases.
- Filtered tree rows are cached instead of being rebuilt on every repaint;
  "Load more" merges pages in linear time.
- Focus rings use a crisp 1px border instead of a spread shadow that left
  corner notches on rounded inputs.
