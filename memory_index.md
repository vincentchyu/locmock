# 记忆索引

## 2026-12-02

- **日期**: 2026-12-02
    - **聚合摘要**: 完成 LocMock（iOS USB 模拟定位软件）首期架构落地、真机 iOS 18.7.8 联调加固与工程规范化体系建设：
        1. **Go 核心底座与 `go-ios` 真实驱动**：落地 `internal/coord`（WGS-84 / GCJ-02 / BD-09 高精度互转）、`internal/store`（原子 JSON 持久化）、`internal/driver`（`go-ios v1.3.2` 兼容 iOS ≤ 16 `simlocation` 与 iOS 17.4+ 免 sudo userspace 隧道 + PDDI 缓存 + Mock 驱动）、`internal/service`（`DeviceManager` 5 步体检 + `LocationController` 唯一调度中枢）、`internal/api`（`127.0.0.1:0` Bearer HTTP+SSE）以及 `cmd/locmockd`、`cmd/locmock`；
        2. **原生 macOS SwiftUI + MapKit 客户端**：落地零第三方依赖 `macos/LocMockApp`（`NavigationSplitView` 双栏布局、MapKit 点击/搜索/多坐标系输入弹窗、双标针区分、实时坐标对比 HUD 与 `SidecarManager` 生命周期托管）；
        3. **真机排查与 3 项保活加固 + 搜索 UI 崩塌修复**：在 iPhone 14 Pro（iOS 18.7.8）实测通过 `locationd` 日志定位并落地 DTX `_notifyOfPublishedCapabilities:` 握手、3s 周期 `1m` 自然微抖动重推刷新、断连失败同步置 `simulating=false` / `sessionState=error`；修复 `MapCanvasView` 与 `SearchFloatingBar` 浮层溢出撑爆窗口问题并补齐多态快照用例；
        4. **工程 Makefile 与 AI 约束体系**：对标 `sonic-lens` 升级根目录 `Makefile`、新增 `package_macos.sh` 与 `verify_ui.sh`、补全 `GEMINI.md`、`AGENTS.md`、`.gemini/settings.json`、`.agents/skills/` 与 `.cursor/rules/`。
    - **特性清单**: [feature_manifest.md](./memory/2026-12-02/feature_manifest.md)
