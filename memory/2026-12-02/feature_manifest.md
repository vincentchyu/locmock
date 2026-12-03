# 2026-12-02 特性清单：LocMock 首期落地、真机加固与工程规范化

## 1. 背景与目标
构建一款面向 macOS 的 iOS USB 模拟定位软件（`LocMock`），支持在 Apple MapKit 地图上任意选点、搜索地点或输入多坐标系经纬度，自动完成中国大陆 GCJ-02 ↔ WGS-84 纠偏后，通过 USB（免 `sudo` userspace 隧道兼容 iOS 17.4+/18+，同时兼容 iOS ≤ 16）注入 iPhone 定位并维持长连接保活。

## 2. 关键变更与核心决策

### 2.1 Go Core 与双代 iOS USB 驱动
- **坐标系原语（`internal/coord/coord.go`）**：实现 `WGS84ToGCJ02`、`GCJ02ToWGS84`（牛顿迭代 `< 0.5m`）、`BD09` 互转与台湾/海外旁路判断。
- **真实驱动（`internal/driver/goios_*.go`）**：集成 `github.com/danielpaulus/go-ios v1.3.2`，实现 5 步体检与准备流水线（`usb_connected` → `paired_trusted` → `developer_mode` → `ddi_mounted` → `tunnel_ready`）；iOS 17.4+ 自动建立 userspace 无 sudo 隧道并缓存 Personalized DDI；iOS 17.0–17.3 通过内置 `locmock tunnel`（`internal/driver/tunnel_agent.go`，`utun` 内核隧道 + `remoted` 挂起/退出自动恢复 + `--parent-pid` 看门狗）配合 macOS App 一键 `osascript` 管理员授权实现开箱即用；建立 `dtservicehub` 会话时发送标准 `_notifyOfPublishedCapabilities:` 能力握手。
- **唯一调度中枢（`internal/service/location_controller.go`）**：供 `locmockd` 与 `locmock` CLI 统一复用；默认每 3s 执行 `±1m` 正交微抖动重推刷新，避免长期静止后被融合定位覆盖；重连失败时同步置 `simulating=false` 与 `sessionState=error`。

### 2.2 macOS SwiftUI + MapKit 原生应用
- **工程与通信（`macos/LocMockApp/`）**：基于 `project.yml` + `xcodegen`，零第三方 Swift 包依赖；`SidecarManager` 自动查找 `Helpers/locmockd` 并注入随机 32 字节 `LOCMOCK_TOKEN`，读取 stdout 首行 JSON 完成握手，绑定 `stdin` EOF 防止僵尸进程。
- **交互与防溢出修复**：`MapCanvasView` 改用 `.overlay(alignment: .top / .bottom)` 独立锚定浮层并加 `.clipped()`；`SearchFloatingBar` 下拉列表限制 `maxHeight: 260` + `ScrollView` + 单/双行截断，支持 `MKLocalSearchCompleter` 实时联想、回车多条候选选择与粘贴经纬度识别。

### 2.3 构建与 AI 约束体系
- 升级根目录 `Makefile`，统一代理 `build-go`、`test-go`、`macos`、`dmg`、`install-macos`、`ui-snapshots`、`test-macos`、`clean`；
- 新增 `macos/LocMockApp/scripts/package_macos.sh`（Release 打包 + 内嵌 `locmockd` 校验 + DMG/ZIP/SHA256）与 `verify_ui.sh`（快照/单测/安装至 `/Applications`）；
- 补全 `GEMINI.md`、`AGENTS.md`、`memory_index.md`、`.gemini/settings.json`、`.agents/skills/`（含 `use-modern-go`、`go-concurrency-patterns`、`ios-developer`、`locmock-ui-verify`、`locmock-unit-test`）与 `.cursor/rules/`。

## 3. 验证清单
- `make test-go`（`go vet ./... && go test -race -count=1 ./...`）全绿通过；
- `make ui-snapshots` 与 `make test-macos` 全绿通过，已通过 `read_file` 亲眼审图确认所有状态无截断与溢出；
- 真机 iPhone 14 Pro（iOS 18.7.8）USB 实测 `prepare` → 北京位置下发 → 微抖动保活 → `reset` 全流程通过；
- `make macos` 成功产出 `dist/LocMock.app` 且校验内嵌 `Contents/Helpers/locmockd` 可执行。
