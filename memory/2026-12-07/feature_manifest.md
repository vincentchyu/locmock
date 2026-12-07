# 特性清单：iOS 17.0–17.3 管理员内核隧道握手退避卡死与前后端状态误报修复

- **日期**：2026-12-07
- **关联问题**：iPhone 13 Pro（iOS 17.3）在开启管理员内核隧道后，左侧已显示「管理员内核隧道运行中 (iOS 17.0–17.3)」，但点击准备仍报错 `iOS 17.0-17.3 does not support userspace tunnel without sudo`；且挂起 `remoted` 时误伤 `mediaremoted`。

## 1. 根因分析
1. 挂起 macOS `remoted` 后，iOS 17.3 USB NCM 端偶发拒绝前 1–2 次 QUIC 隧道握手（`stream 0 canceled by remote with error code 0`），导致 `go-ios` `TunnelManager` 立即进入 30s → 60s 指数退避。
2. `goIOSTunnelManager` 在外部代理已运行但尚未建立设备隧道或 RSD 握手失败时，均回落返回 `ErrIOS170To173UnsupportedUserspaceTunnel`，引发与事实矛盾的弹窗提示。
3. 客户端 `PrivilegedTunnelManager` 仅检查 `/health` 与 `/ready`（`go-ios` 在失败时也会置 `FirstUpdateCompleted=true`），导致设备隧道未建立时左侧提前亮绿灯。
4. `pauseRemoted` / `resumeRemoted` 使用 `pkill ... remoted` 未加 `-x` 精确匹配，连带挂起了 `mediaremoted`。

## 2. 变更清单
- **Go 隧道代理 (`internal/driver/tunnel_agent.go`, `internal/driver/tunnel_agent_test.go`)**
  - 修复 `pauseRemoted` / `resumeRemoted` 使用 `pkill -SIGSTOP/-SIGCONT -x remoted` 精确匹配，挂起后增加 400ms 缓冲等待再首轮建连。
  - 抽象 `managedTunnelAgent`：HTTP 服务先行监听，后台 `wg.Go` 轮询并在无活跃隧道时按短窗口（2s/3s/4s/5s）重建 `TunnelManager` 以清除 `go-ios` 内部私有退避表。
  - 扩展 `GET /health` 返回 `activeTunnelCount`、`activeUdids`、`lastError`；新增 `POST/GET /retry` 主动触发重新握手。
- **Go 驱动与错误分级 (`internal/driver/goios_tunnel.go`, `internal/driver/goios_driver.go`, `internal/driver/goios_tunnel_test.go`, `internal/driver/goios_driver_test.go`)**
  - 新增 `ErrExternalTunnelPending` 与 `ErrExternalTunnelRSDUnavailable` 哨兵错误及 `TranslateError` 中文排障引导。
  - `tryAttachExternalTunnel` 在检测到代理运行但未查到设备隧道时自动调用 `/retry` 并轮询等待；不再将建连中或 RSD 失败误报为未开启管理员隧道。
- **macOS 原生客户端 (`macos/LocMockApp/Sources/Services/PrivilegedTunnelManager.swift`, `macos/LocMockApp/Sources/ViewModels/AppStore.swift`, `macos/LocMockApp/Sources/Views/DeviceHealthSection.swift`, `macos/LocMockApp/Sources/App/UIAccessibilityID.swift`)**
  - 新增 `PrivilegedTunnelStatus` 解析 `/health` 的 `activeUdids`（兼容回退 `/tunnels`），区分「内核隧道握手建连中（橙色，带重试 + 停止）」与「管理员内核隧道已就绪（绿色，带停止）」。
  - 修复 `AppStore.bootstrapIfNeeded()` 在测试/预览模式下重复调用 `applyPreviewFixture` 覆盖预设状态的问题。
  - 补充 `AppStoreTests` 与 `MainViewSnapshotTests` 快照测试用例。

## 3. 验证结果
- `make test-go`（`go vet ./... && go test -race -count=1 ./...`）：全部通过。
- `make test-macos`：全部通过。
- `make ui-snapshots`：已生成 13 张快照，通过 `read_file` 人工审图验证 `locmock_ios173_tunnel_connecting_compact.png`（960×620）与 `locmock_ios173_tunnel_connected_light.png` 无文本截断或溢出。
- `make install-macos`：已构建 Release 版 `/Applications/LocMock.app` 并启动。
