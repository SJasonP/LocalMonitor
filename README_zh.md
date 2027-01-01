# LocalMonitor

[English](README.md) | 简体中文

![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-19-61DAFB?logo=react&logoColor=black)
![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-555)
![License](https://img.shields.io/badge/License-MIT-green)

面向个人电脑的**本机自托管综合监控平台**。

## 项目定位

`LocalMonitor` 不是只服务于单一工具的脚本，而是把所有**无需自建或租赁远端服务器、直接在本机运行的监控与辅助任务**统一收纳到一个单二进制服务与 Web 面板里：

- **本机自托管（Local-First）**：无需额外服务器、数据库或 Docker，编译为单个 Go 二进制（通过 `//go:embed` 内嵌 React 前端），数据存储在本地 SQLite（WAL 模式），默认仅监听 `127.0.0.1:19097`。
- **模块化扩展**：核心通过 `internal/core/module.go` 的 `Module` 接口注册模块，方便持续接入更多本机观测或公开 API 查询能力。
- **跨平台支持**：支持 macOS、Windows 与 Linux，提供 macOS `LaunchAgent` 与 Windows 计划任务一键安装脚本。
- **技术栈**：Go + `modernc.org/sqlite` + `publicsuffix` + `go-winio`；前端使用 React 19 + TypeScript + Vite（`pnpm`）+ ECharts + Lucide Icons，界面自动跟随系统深浅色，支持 English 与简体中文。

## 当前内置模块

### 1. Clash 网络流量监控与归因（`internal/modules/clash`）

针对 Clash Verge Rev（底层 `mihomo` 内核）的本机流量采集、账期预算与多维归因分析：

- **账期与预算管理**：支持自定义目标策略组（如 `PROXY` / `ISP`）、每月账期重置日、安全目标与月度总上限，自动计算日均消耗与月末预测。
- **内核对账与采样健康审计**：同步追踪 mihomo 内核累计总量（`uploadTotal`/`downloadTotal`）与排除 `dialer-proxy` 底层中转后的明细归属总量，展示覆盖率、未归属短连接差额，并自动检测内核重启与休眠断点。
- **多维归因、下钻与导出**：支持按应用（macOS `.app` / Windows `.exe` 归一化）、域名（支持按主域名归并）、Clash 命中规则进行排行与联动下钻，提供连接明细检索与 CSV 导出。
- **自动端点发现**：支持 macOS/Linux Unix Socket（含 `/tmp/verge/verge-mihomo.sock` 兜底）、Windows Named Pipe（`\\.\pipe\verge-mihomo`）以及 HTTP Controller。

### 2. Codex 自动续跑与限额观测（`internal/modules/codex`）

针对 ChatGPT Plus / Codex 的 5 小时滚动限额与周限额重置场景：

- **限额快照与会话发现**：只读解析 `~/.codex/state_*.sqlite` 与 rollout 日志，展示 5 小时 / 周限额进度与官方 `resets_at` 重置时间；会话列表优先显示重命名后的名称并按最近回复倒序排列，支持悬停预览最近 5 条消息。
- **智能模式（Smart Mode）**：持续监听选定会话，触发限额后按 `resets_at + 缓冲秒数` 自动排程；发送前二次确认（若已人工恢复则自动跳过，防重复发送），可选续跑后继续监听下一轮限额。
- **手动定时模式（Manual Mode）**：指定目标会话、触发时间（支持一键填入 5h 重置后 +1 分钟）与续跑消息，到点单次精准执行。
- **官方通道投递**：直接调用本机 `codex queue --thread <UUID> --message <TEXT> --resume` 投递到原对话，macOS / Windows 通用。

### 3. AI 会话消耗与流量归因（`internal/modules/aiusage`）

统一以只读方式解析本机 **Codex**、**Antigravity** 与 **Claude Code** 的会话日志，结合 Clash 分钟级流量桶汇总每条会话的消耗：

- **Token 与参考费用**：统计每条会话的未缓存输入、缓存命中、缓存写入与输出 Token 及缓存命中率，按公开 API 参考单价折算等价费用（仅作对比参考，订阅制不产生额外扣费）。
- **时间窗流量归因**：将推理域名流量（排除遥测域名）按活跃分钟关联回具体会话——单会话活跃分钟直接归属，多会话并发分钟按 Token 占比分摊，历史无分钟数据时段回退至小时桶估算。
- **筛选与导出**：支持按工具与时间范围筛选、搜索、多维排序及 CSV 导出。

## 快速开始

### 环境要求

- Go `1.22+`
- Node.js + `pnpm`（用于构建前端静态资源）

### 克隆并启动

```bash
git clone https://github.com/SJasonP/LocalMonitor.git
cd LocalMonitor
```

- **macOS（编译并安装 LaunchAgent 后台自启）**：
  ```bash
  bash scripts/install_service.sh
  # 强制重新构建前端再编译：
  bash scripts/install_service.sh --rebuild-web
  # 卸载后台服务（保留 data/ 数据）：
  bash scripts/uninstall_service.sh
  ```
- **Windows PowerShell（编译并安装登录自启计划任务）**：
  ```powershell
  .\scripts\install_service.ps1
  # 强制重新构建前端：
  .\scripts\install_service.ps1 -RebuildWeb
  # 卸载后台任务（保留 data/ 数据）：
  .\scripts\uninstall_service.ps1
  ```

启动后在浏览器访问 `http://127.0.0.1:19097`，可在右上角「设置」中配置你的目标策略组、账期重置日与月度预算（个人配置保存在 `data/config.json`，不会污染仓库默认配置）。

### 本地开发与测试

```bash
# 运行全部 Go 单元测试
go test -v ./...

# 前端开发热更新（自动代理 /api 到 127.0.0.1:19097）
cd web && pnpm install && pnpm dev
```

## 目录结构

```
LocalMonitor/
├── cmd/localmonitor/         # 程序入口：初始化数据库、模块注册表与 HTTP 服务
├── internal/
│   ├── core/                 # 平台核心：Module 接口、配置管理、账期计算、SQLite、HTTP 服务
│   └── modules/
│       ├── aiusage/          # AI 会话消耗模块（Codex / Antigravity / Claude Token、费用与流量归因）
│       ├── clash/            # Clash 流量监控模块（采集、对账、统计、主域名归并、API、单测）
│       └── codex/            # Codex 限额观测与自动续跑模块（智能/手动双模式、防重校验、API、单测）
├── web/                      # React + TypeScript + Vite + ECharts 前端（embed.go 嵌入二进制）
├── config.default.json       # 默认配置模板
├── scripts/                  # macOS / Windows 后台自启安装与卸载脚本
├── bin/                      # 编译产物（已 gitignore）
├── data/                     # 运行时 SQLite 数据库与个人配置（已 gitignore）
└── logs/                     # 服务日志（已 gitignore）
```

## 说明

- **流量单位**：与常见代理面板一致，按 `1 GB = 1024 MB (GiB)` 计算。
- **HTTPS 采集边界**：代理层仅记录应用/进程、域名、目标 IP/端口、命中规则、代理链路及字节数，不做 TLS 中间人解密。
- **历史保留**：小时级汇总表 `traffic_buckets` 与对账表长期保留；分钟级桶 `traffic_minute_buckets` 默认保留 30 天；`connections` 中已关闭明细默认保留 60 天。

## License

[MIT](LICENSE)
