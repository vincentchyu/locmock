# 📍 LocMock Quick Memory

LocMock（iOS USB 模拟定位软件）核心架构蓝图、领域规则、开发规范与防坑记忆。AI Agent 在进行代码变更前必须阅读并遵循。

---

## 0. 长期记忆与抽象母规则

### 0.1 记忆管理协议 (Memory Protocol)
- **历史索引**：[memory_index.md](./memory_index.md) 是全仓库开发的特性历史索引。
- **更新守则**：重大特性开发、架构重构或核心逻辑修复后，必须执行：
  1. 在 `memory/YYYY-MM-DD/` 下创建详细的 `feature_manifest.md` 特性清单；
  2. 将清单挂载到 `memory_index.md` 顶部；
  3. 同步更新本 `GEMINI.md` 核心业务契约与防坑记忆。

### 0.2 四大约束母规则
1. **唯一调度中枢与全链路复用**：无论来自 macOS App Sidecar HTTP/SSE API 还是 `locmock` CLI，所有设备准备、坐标下发、会话保活、收藏夹与历史记录操作必须统一通过 `service.OpenController` 调用唯一的 `LocationController` 与 `DeviceManager`，严禁多入口各写一套逻辑。
2. **坐标系结构化事实优先**：iPhone 底层 `CoreLocation` 仅接收 **WGS-84**；Apple MapKit 在中国大陆返回 **GCJ-02**。所有输入必须携带显式 `crs`（`wgs84` / `gcj02` / `bd09` / `mapkit`）进入 `internal/coord`，由 `NormalizeToWGS84` 与 `ProjectForMapKit` 统一转换，严禁在其他层手写硬编码偏移。
3. **持久会话保活 + SSE 推送 + 查询对账**：iOS 17+ 一旦断开 DVT 通道会立即回退真实 GPS。必须以长连接保活协程（每 3s 附加约 `1m` 自然微抖动刷新）+ `SSE /api/v1/events` 推送为主链，以 `GET /api/v1/devices` 为状态对账通道；重连失败必须同步将 `simulating` 置为 `false`、`sessionState` 置为 `error`。
4. **生成物与缓存目录化**：编译二进制放 `build/`，Release 分发包放 `dist/`，Xcode 编译与 UI 快照放 `.derivedData/`，用户持久化数据（`favorites.json`、`history.json`、`ddi-cache/`）放 `~/.locmock/` 或 `--data-dir`。

---

## 1. 项目架构蓝图与模块索引

### 1.1 核心模块职责
- **`cmd/locmockd/`**：macOS App 托管的本地 Sidecar 守护进程。仅监听 `127.0.0.1:0`，强制 `LOCMOCK_TOKEN` Bearer 鉴权，向 `stdout` 输出**唯一一行**握手 JSON，所有运行日志走 `stderr`，监听 `stdin` EOF 自动优雅关闭。
- **`cmd/locmock/`**：独立 CLI 工具（`devices` / `prepare` / `set` / `reset`），复用同一 `service.OpenController`。
- **`internal/model/`**：领域模型与跨端 REST/SSE `camelCase` JSON 契约唯一真源。
- **`internal/coord/`**：纯净地理数学原语（WGS-84 / GCJ-02 / BD-09 双向转换、牛顿迭代反解误差 `< 0.5m`、中国大陆范围判断、Haversine 距离）。
- **`internal/driver/`**：`DeviceDriver` 与 `LocationSession` 统一抽象；含 `go-ios` 真实驱动（`goios_driver.go`、`goios_ddi.go`、`goios_tunnel.go`）与无真机 `MockDriver`（`mock_driver.go`）。
- **`internal/service/`**：`DeviceManager`（5 步体检与事件广播）、`LocationController`（唯一位置调度中枢、设备独占锁、微抖动保活与重连）、`EventBroker` 与 `bootstrap.go`。
- **`internal/store/`**：原子写入 JSON 持久化（`favorites.json`、`history.json` 上限 100 条、`ddi-cache/`）。
- **`internal/api/`**：标准库 `http.ServeMux` 路由、Bearer Token 鉴权中间件（SSE 支持 Header 与 `?token=`）。
- **`macos/LocMockApp/`**：零第三方依赖的原生 SwiftUI + MapKit macOS 客户端（`macOS 14.0+`、Swift 6 严格并发零告警），由 `project.yml` + `xcodegen` 驱动。

### 1.2 模块调用拓扑
```text
LocMockApp (SwiftUI + MapKit) ──[HTTP + SSE / 127.0.0.1:0 + Bearer]──> cmd/locmockd ──┐
                                                                                        ├──> service.LocationController ──> coord / store / driver (go-ios | mock)
CLI (cmd/locmock) ──────────────────────────────────────────────────────────────────────┘
```

---

## 2. 开发规范与防坑红线

### 2.1 Go 后端编码与环境红线
- **Toolchain & 沙盒**：本机 Go 1.27.1 由 `asdf` 管理（`/Users/vincent/.asdf/installs/golang/1.27.1/go/bin/go`）。在沙盒环境下直接调用会报 `Operation not permitted`，执行任何 `go` / `make` / `xcodebuild` 命令需穿透沙盒（`BypassSandbox: true`）。
- **Modern Go 1.27**：严格遵循项目技能 [`.agents/skills/use-modern-go/`](./.agents/skills/use-modern-go/SKILL.md)，优先使用 `slices`、`maps`、`cmp.Or`、`min`/`max`、`for range N`、`log/slog` 及 `http.ServeMux` 方法路径路由。
- **中文注释与日志**：所有注释与 `slog` 日志必须使用中文；导出类型与函数必须说明原因。
- **`locmockd` stdout 红线**：`locmockd` 的 `stdout` 在整个生命周期只能打印**唯一一行握手 JSON**，严禁任何库或调试语句向 `stdout` 写日志（`goios_driver.go` 的 `init()` 已显式将 `ios.SetLogger` 重定向至 `os.Stderr`）。
- **错误处理**：严禁忽略关键错误，统一使用 `fmt.Errorf("...: %w", err)` 保留错误链；底层错误须经 `driver.TranslateError` 映射为中文排障提示（`actionHint`）。
- **测试边界**：默认 `make test-go`（`go vet ./... && go test -race -count=1 ./...`）必须零真机、零外部网络秒级通过（使用 `MockDriver` 与 `fakeIOSBackend`）。

### 2.2 iOS USB 协议与真机防坑记忆
- **USB 通道识别前提**：macOS 必须先通过支持**数据传输**的 USB 线直连手机并点「信任此电脑」，确保 `/var/run/usbmuxd` 返回 `ConnectionType=USB` 设备。若 `xcrun devicectl` 显示 `transportType: localNetwork` 而 `usbmuxd` 为空，多为仅充电线或未完成 USB 数据握手。
- **多版本协议路由**：
  - `iOS ≤ 16`：静态 DDI + `simlocation` 服务。
  - `iOS 17.0–17.3`：不支持免 sudo 用户态隧道。项目已内置 `locmock tunnel`（`internal/driver/tunnel_agent.go`，开启内核 `utun` 隧道并自动通过 `pkill -x remoted` 精确挂起/退出恢复 `remoted`，避免误伤 `mediaremoted`）及 macOS App 一键管理员密码授权按钮（`PrivilegedTunnelManager`），授权后全自动复用 `127.0.0.1:60105` 隧道通道。若挂起 `remoted` 后首次 QUIC 握手被手机取消，代理会自动短窗口重建 `TunnelManager` 清零 `go-ios` 长退避，且支持 `POST /retry` 主动重试。
  - `iOS 17.4+ / 18+`：通过 `tunnel.ConnectUserSpaceTunnelLockdown` 建立免 `sudo` 用户态隧道（需手动补全 `tun.UserspaceTUN = true` 与 `UserspaceTUNPort`），走 `com.apple.instruments.dtservicehub` -> `LocationSimulation`。
- **DTX 握手与保活**：建立 `dtservicehub` 会话后必须先发送 `_notifyOfPublishedCapabilities:`；`LocationController` 默认每 3s 附加 `±1m` 微抖动重推坐标，防止微信等混合定位 App 在静态单点下不触发回调。
- **微信等 App Wi-Fi 干扰**：实测 iOS 18.7.8 上 Apple 地图直接跟随 DVT 模拟坐标，但微信在室内可能被周围 Wi-Fi BSSID 融合定位拉回；关闭手机 Wi-Fi 仅用蜂窝网络重开微信即可稳定显示模拟位置。

### 2.3 macOS 客户端规范 (SwiftUI + MapKit)
- **工程管理**：由 `macos/LocMockApp/project.yml` 唯一管理，任何新增/删除文件或配置调整必须修改 `project.yml` 并执行 `xcodegen generate`，严禁手改 `.xcodeproj`。
- **统一构建与自检 (`Makefile`)**：根目录 [`Makefile`](./Makefile) 统一代理调度 Go 编译/测试与 macOS 打包自检（`make help` 查看全部指令；`make macos`、`make dmg`、`make install-macos`、`make ui-snapshots`、`make test-macos`）。
- **浮动控件防溢出铁律**：右侧 `MapCanvasView` 顶/底悬浮控件必须使用 `.overlay(alignment: .top / .bottom)` 独立锚定并配合 `.clipped()`；下拉搜索结果必须放入 `ScrollView` 且限制 `.frame(maxHeight: 260)` 与 `.lineLimit`，严禁在无界 `ZStack` 内直接堆叠动态高度列表导致撑爆 `NavigationSplitView` 顶穿窗口标题栏。
- **UI 自动化与视觉验收**：修改任意 SwiftUI 视图或布局后，必须加载并遵循 [`.agents/skills/locmock-ui-verify/SKILL.md`](./.agents/skills/locmock-ui-verify/SKILL.md)，运行 `make ui-snapshots` 并调用 `read_file` **亲眼审图**核查 `.derivedData/ui_snapshots/macos/*.png` 后才可宣称完成。

---

## 3. 核心契约与命令速查

### 3.1 Sidecar HTTP / SSE 接口表（`127.0.0.1:0`，`Authorization: Bearer <token>`）
| 方法与路径 | 用途 | 关键字段（`camelCase`） |
| :--- | :--- | :--- |
| `GET /api/v1/health` | Sidecar 探针 | `status`, `version`, `mock` |
| `GET /api/v1/events` | SSE 实时事件流（支持 `?token=`） | `devices`, `device_updated`, `health_progress`, `heartbeat` |
| `GET /api/v1/devices` | 获取设备列表与 5 步体检状态 | `devices: [DeviceInfo]` |
| `POST /api/v1/devices/{udid}/prepare` | 一键准备（配对/开发者模式/DDI/隧道） | `device: DeviceInfo` |
| `PUT /api/v1/devices/{udid}/location` | 下发模拟定位并开启会话保活 | Req: `lat, lng, crs, name, autoConvertCN` |
| `DELETE /api/v1/devices/{udid}/location` | 停止模拟并恢复真实 GPS | `device: DeviceInfo` |
| `POST /api/v1/coord/convert` | 坐标互转与纠偏测算 | `wgs84, mapkit, gcj02, inChinaMainland` |
| `GET/POST/DELETE /api/v1/favorites` | 收藏夹 CRUD | `favorites.json` |
| `GET/DELETE /api/v1/history` | 历史记录查询/清空（上限 100 条） | `history.json` |

### 3.2 `Makefile` 常用命令
```bash
make help           # 查看完整构建、调试与打包命令菜单
make test-go        # 运行 go vet 与 go test -race -count=1 ./...
make build-go       # 编译 build/locmockd 与 build/locmock
make ui-snapshots   # 生成 macOS SwiftUI 离屏多态快照至 .derivedData/ui_snapshots/macos/
make macos          # 编译打包 Release 版 dist/LocMock.app（自动内嵌 locmockd）
make dmg            # 生成 DMG + ZIP + SHA-256 校验包至 dist/
make install-macos  # 编译并覆盖安装至 /Applications/LocMock.app 且启动
```
