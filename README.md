# LocalMonitor

English | [简体中文](README_zh.md)

![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-19-61DAFB?logo=react&logoColor=black)
![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-555)
![License](https://img.shields.io/badge/License-MIT-green)

A **local-first, self-hosted personal monitoring platform** that runs directly on your machine—no external server, database, or Docker required.

## Vision

`LocalMonitor` is designed as a single lightweight daemon and Web UI that brings together personal monitoring and local automation modules without requiring you to rent or maintain a remote server:

- **Local-First & Self-Contained**: Compiles into a single Go binary with the React frontend embedded via `//go:embed`, stores state in local SQLite (WAL mode), and binds to `127.0.0.1:19097` by default.
- **Modular Architecture**: New capabilities plug in through the `Module` interface in `internal/core/module.go`, making it straightforward to add system metrics, network probes, or public API queries over time.
- **Cross-Platform**: Runs on macOS, Windows, and Linux, with one-command background service scripts for macOS (`LaunchAgent`) and Windows (Task Scheduler).
- **Tech Stack**: Go (`modernc.org/sqlite`, `publicsuffix`, `go-winio`) + React 19, TypeScript, Vite (`pnpm`), ECharts, and Lucide Icons. Automatically follows system light/dark mode and supports English (`en-US`) and Simplified Chinese (`zh-CN`).

## Built-in Modules

### 1. Clash Traffic Monitor & Attribution (`internal/modules/clash`)

Traffic collection, billing-cycle pacing, and multi-dimensional attribution for Clash Verge Rev (`mihomo` core):

- **Billing Cycle & Quota Pacing**: Configure a target proxy group (e.g., `PROXY` or `ISP`), monthly reset day, safety target, and hard cap with daily average pacing and end-of-cycle projections.
- **Kernel Reconciliation & Health Audit**: Tracks `mihomo` global counters (`uploadTotal`/`downloadTotal`) alongside attributed connection deltas (excluding `dialer-proxy` underlay tunnels) to report coverage %, unattributed short-connection gap, core restarts, and sampling gaps.
- **Multi-Dimensional Rankings, Drill-Down & Export**: Rank by application (normalized macOS `.app` / Windows `.exe`), domain (with root-domain grouping via Mozilla Public Suffix List), and Clash rules; includes a searchable connection explorer and CSV export.
- **Auto-Discovery**: Supports macOS/Linux Unix Sockets (including `/tmp/verge/verge-mihomo.sock` fallback), Windows Named Pipes (`\\.\pipe\verge-mihomo`), and HTTP controllers.

### 2. Codex Auto-Resume & Quota Watcher (`internal/modules/codex`)

Quota visibility and scheduled/automatic continuation for ChatGPT Plus / Codex 5-hour rolling and weekly limits:

- **Live Quota & Session Picker**: Reads `~/.codex/state_*.sqlite` and session rollout logs in read-only mode to display 5-hour and weekly usage with exact `resets_at` timestamps. Lists sessions by renamed title and latest reply, with live hover preview of the last 5 messages.
- **Smart Mode**: Watches a selected session, detects usage-limit stops, and schedules resumption at `resets_at + buffer`. Performs a fail-closed re-check before firing (skips if you already resumed manually) and optionally re-watches for the next limit cycle.
- **Manual Scheduled Mode**: Pick any session, exact trigger date/time (with a one-click `5h reset +1m` preset), and message for reliable one-shot delivery.
- **Official Delivery Channel**: Invokes `codex queue --thread <UUID> --message <TEXT> --resume` directly—no fragile GUI clicking, works on both macOS and Windows.

### 3. AI Session Usage & Network Attribution (`internal/modules/aiusage`)

Unified read-only analytics across **Codex**, **Antigravity**, and **Claude Code** sessions paired with Clash minute-level traffic buckets:

- **Token Breakdown & Equivalent API Cost**: Tracks uncached input, cache read, cache write, and output tokens plus cache hit rate per conversation, with reference API cost estimates (for comparison only; subscriptions incur no extra charge).
- **Non-Invasive Traffic Correlation**: Correlates inference-domain Clash traffic (excluding telemetry hosts) back to active sessions by minute—exact attribution when a single session is active, token-weighted split during concurrent minutes, and hourly fallback for older history.
- **Filtering & Export**: Filter by tool and time range, search, sort by cost/tokens/network/recency, and export to CSV.

## Quick Start

### Prerequisites

- Go `1.22+`
- Node.js + `pnpm` (for building the embedded web UI)

### Clone & Install

```bash
git clone https://github.com/SJasonP/LocalMonitor.git
cd LocalMonitor
```

- **macOS (build & install `LaunchAgent`)**:
  ```bash
  bash scripts/install_service.sh
  # Force rebuild of the frontend before compiling:
  bash scripts/install_service.sh --rebuild-web
  # Uninstall service (preserves data/):
  bash scripts/uninstall_service.sh
  ```
- **Windows PowerShell (build & install logon scheduled task)**:
  ```powershell
  .\scripts\install_service.ps1
  # Force rebuild of the frontend:
  .\scripts\install_service.ps1 -RebuildWeb
  # Uninstall scheduled task (preserves data/):
  .\scripts\uninstall_service.ps1
  ```

Open `http://127.0.0.1:19097` in your browser. Personal settings (target proxy group, reset day, monthly cap) are saved to `data/config.json` (gitignored) without touching `config.default.json`.

### Development & Testing

```bash
# Run all Go unit tests
go test -v ./...

# Frontend dev server with HMR (proxies /api to 127.0.0.1:19097)
cd web && pnpm install && pnpm dev
```

## Project Structure

```
LocalMonitor/
├── cmd/localmonitor/         # Entrypoint: SQLite init, module registry, and HTTP server
├── internal/
│   ├── core/                 # Core framework: Module interface, config, billing cycle, SQLite, HTTP
│   └── modules/
│       ├── aiusage/          # AI session usage (Codex / Antigravity / Claude tokens, cost, network)
│       ├── clash/            # Clash traffic monitor (collector, audit, rankings, API, tests)
│       └── codex/            # Codex quota watcher & auto-resume (smart/manual scheduler, API, tests)
├── web/                      # React + TypeScript + Vite + ECharts UI (embedded via embed.go)
├── config.default.json       # Default configuration template
├── scripts/                  # macOS & Windows service install/uninstall scripts
├── bin/                      # Compiled binaries (gitignored)
├── data/                     # Runtime SQLite DB and personal config.json (gitignored)
└── logs/                     # Service logs (gitignored)
```

## Notes

- **Traffic Units**: Uses binary gigabytes (`1 GB = 1024 MB / GiB`) to match common proxy dashboards.
- **HTTPS Scope**: Proxy-level telemetry records app/process, host, destination IP/port, matched rule, proxy chain, and byte counts without TLS MITM decryption.
- **Retention**: Hourly buckets (`traffic_buckets`) and audit buckets are kept long-term; minute buckets (`traffic_minute_buckets`) are retained for 30 days; closed connection details (`connections`) are retained for 60 days by default.

## License

[MIT](LICENSE)
