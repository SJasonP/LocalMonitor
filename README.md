# LocalMonitor

面向本机的统一**纯本地离线监控平台**。

## 项目定位

`LocalMonitor` 并非只针对某一个软件的单点工具，而是承接所有**纯本地监控需求**的统一框架与底座：

- **纯本地、零云端与强制回环安全**：
  - 不依赖云端服务、不向任何外部服务器通信或上报数据、不跨设备推送通知；所有采集、存储、分析与展示只在当前本机闭环。
  - **强制仅监听本机回环地址**（`127.0.0.1` / `::1` / `localhost`），并在 HTTP 层内置来源校验、**防 DNS 重绑定（Host 校验）**、**防跨站写请求（Origin / Sec-Fetch-Site 校验）**与安全响应头。
- **跨平台支持（macOS / Windows / Linux）**：支持 macOS Unix Socket、Windows Named Pipe（`\\.\pipe\verge-mihomo`，基于 `go-winio`）及 HTTP Controller 自动发现，提供 macOS LaunchAgent 与 Windows 计划任务一键安装脚本。
- **模块化可扩展架构**：核心通过 `core.Module` 注册机制承载不同本机监控能力。未来任何仅在本地生效的监控需求——无论是系统性能、更广义的网络观测，还是各类个性化、细粒度的本机状态监控——都将作为独立模块纳入 `internal/modules/`。
- **只做观测与展示**：默认以只读观测为原则，不侵入修改被监控对象配置，不替用户做破坏性自动操作。
- **成熟技术栈、不重复造轮子**：
  - **后端**：Go 单二进制常驻服务，基于 `modernc.org/sqlite`（WAL 模式）、`golang.org/x/net/publicsuffix`（Mozilla 权威主域名库）、`gopkg.in/yaml.v3` 等成熟组件，并通过 `//go:embed` 内嵌静态前端。
  - **前端**：React + TypeScript + Vite（`pnpm` 管理）+ ECharts + Lucide Icons，所有依赖保持最新正式版。

## 当前已实现模块

### 1. Clash 网络流量监控与归因（`internal/modules/clash`）

作为 `LocalMonitor` 的首个落地模块，提供针对 Clash Verge Rev（底层 `mihomo` 内核）的本地离线流量采集、账期预算与多维归因分析：

- **账期与预算管理**：默认按**每月 29 日重置**、指定链路 `ISP`、**90 GB 安全目标 / 100 GB 月度上限（预留 10 GB 富余）**计算消耗节奏与月末预测。
- **内核对账与采样健康审计**：同步追踪 mihomo 内核累计总量（`uploadTotal`/`downloadTotal`）与排除 `dialer-proxy` 底层中转后的连接明细归属总量，透明展示**覆盖率**、**未归属短连接差额**，并自动检测**内核重启**与**采样断点（如休眠唤醒）**。
- **多维归因、下钻与导出**：支持按应用程序（macOS `.app` 归一化）、域名（基于 `publicsuffix` 的**按主域名归并**切换）、Clash 命中规则进行排行与联动下钻，支持连接明细检索与 **CSV 一键导出**。
- **存储体积与基数防护**：SQLite 设有 `max_page_count` 上限，并对单日独立域名基数设上限（超出归并入 `__other__`），避免异常随机子域名撑爆数据库。
- **自动多路径发现**：优先连接当前用户的 Clash Verge Rev Service Unix Socket，并自动兜底探测 `/tmp/verge/verge-mihomo.sock`、`config.yaml` / `clash-verge.yaml` 与 HTTP Controller。

### 2. Codex 自动续跑与限额观测（`internal/modules/codex`）

针对 ChatGPT Plus / Codex 的 5 小时滚动限额与周限额重置场景，提供纯本地限额状态观测与双模式自动续跑：

- **实时限额快照与会话发现**：只读解析 `~/.codex/state_*.sqlite` 与会话 rollout 日志，展示 5 小时 / 周限额已用比例、官方精确 `resets_at` 重置时间以及近期活跃会话列表。
- **智能模式（Smart Mode）**：持续监听选定会话，自动识别限额触发事件并按官方 `resets_at + 缓冲秒数` 排程；触发前执行二次安全校验（若用户已人工恢复新回合则自动跳过，fail-closed 防重复发送），可选续跑后继续监听下一轮限额。
- **手动定时模式（Manual Mode）**：指定任意会话 Thread UUID、精确触发时间（支持一键填入 5h 重置后 +1 分钟）与续跑消息，到点单次精准执行。
- **官方通道精准投递**：直接调用本机 `codex queue --thread <UUID> --message <TEXT> --resume` 投递到原对话，无需模拟键鼠点击，macOS / Windows 通用。

### 3. AI 会话消耗与流量归因（`internal/modules/aiusage`）

统一以只读方式解析本机 **Codex**、**Antigravity** 与 **Claude Code** 的会话日志，结合 Clash 分钟级流量桶实现“Token + 折算费用 + 网络流量”三位一体观测：

- **精确 Token 与参考费用**：逐会话统计未缓存输入、缓存命中、缓存写入与输出 Token 及缓存命中率，并按公开 API 单价折算等价费用（\$，仅供对比参考，订阅制不产生额外扣费）。
- **零侵入时间窗流量归因**：将推理域名流量（严格排除 `play.googleapis.com` 等遥测）按活跃分钟关联回具体会话——单会话活跃分钟直接精准归属，多会话并发分钟按 Token 占比分摊，历史无分钟级数据时段自动回退至小时桶估算。
- **统一视图与 CSV 导出**：支持按工具（全部 / Codex / Antigravity / Claude Code）与时间范围筛选、排序、检索及 UTF-8 CSV 导出。

## 快速使用

- **打开 Web UI**：浏览器访问 `http://127.0.0.1:19097`
- **macOS：构建并安装/重启后台自启服务**：
  ```bash
  bash /Users/sjasonp/Projects/LocalMonitor/scripts/install_service.sh
  ```
  如需强制重新构建前端再编译：
  ```bash
  bash /Users/sjasonp/Projects/LocalMonitor/scripts/install_service.sh --rebuild-web
  ```
  卸载后台服务：
  ```bash
  bash /Users/sjasonp/Projects/LocalMonitor/scripts/uninstall_service.sh
  ```
- **Windows (PowerShell)：构建并安装/重启登录自启后台任务**：
  ```powershell
  .\scripts\install_service.ps1
  # 如需强制重新构建前端：
  .\scripts\install_service.ps1 -RebuildWeb
  # 卸载后台任务：
  .\scripts\uninstall_service.ps1
  ```
- **本地开发与测试**：
  ```bash
  # 运行 Go 单元测试
  go test -v ./...

  # 前端开发热更新（代理 /api 到 127.0.0.1:19097）
  cd web && pnpm dev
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
├── config.default.json       # 默认配置（端口、预算、重置日、采样周期等）
├── scripts/
│   ├── install_service.sh    # 编译单二进制并安装 macOS LaunchAgent (com.SJasonP.LocalMonitor)
│   └── uninstall_service.sh  # 卸载 LaunchAgent
├── bin/                      # 编译产物（已被 gitignore 忽略）
├── data/                     # 运行时数据（traffic.db, config.json，已被 gitignore 忽略）
└── logs/                     # 服务日志（已被 gitignore 忽略）
```

## 数据说明

- **流量单位**：与 Clash 订阅面板一致，按 `1 GB = 1024 MB (GiB)` 计算。
- **关于 HTTPS 完整 URL**：代理层可精确采集**应用名/进程路径、域名、目标 IP/端口、命中规则、代理链路及上下行字节**；但 HTTPS 路径受 TLS 加密保护，不做中间人解密因此不包含 URL path。
- **防重复计数与断点保护**：首次启动、内核重启或休眠唤醒断点时，会对已存在的长连接先建立字节基线，避免把历史累计误算为新流量；服务重启时会从 `connections` 与 `collector_audit_state` 加载状态继续累计。
- **底层中转去重**：在 Web UI 切换到“全部流量 (排除底层中转)”时，会自动过滤无规则且无进程的 `dialer-proxy` 底层隧道连接，避免与 `ISP` 流量重复统计。
- **历史保留**：小时级汇总表 `traffic_buckets` 与 `traffic_audit_buckets` 长期保留；`connections` 表中已关闭的明细连接默认保留 60 天。
- **账期初始修正**：如果在启用监控前本周期已经消耗过一部分 ISP 流量，可在 Web UI 右上角「设置」中填入「当前周期已用修正值 (GB)」。
