<div align="center">

<img src="macos/LocMockApp/Resources/Assets.xcassets/AppIcon.appiconset/icon_256x256.png" width="128" height="128" alt="LocMock App Icon" />

# LocMock

**免越狱 iOS USB 虚拟定位桌面应用与命令行工具集（原生 macOS SwiftUI + 纯 Go `go-ios` 核心驱动）**

*Jailbreak-free iOS USB location simulation app & CLI suite built with native macOS SwiftUI and a pure Go `go-ios` core.*

![macOS](https://img.shields.io/badge/macOS-14.0%2B-0A84FF?style=flat-square&logo=apple)
![Swift](https://img.shields.io/badge/Swift-6.0-F05138?style=flat-square&logo=swift)
![Go](https://img.shields.io/badge/Go-1.27%20(module%20locmock)-00ADD8?style=flat-square&logo=go)
![iOS](https://img.shields.io/badge/iOS-16%20%E2%80%93%2018%2B-34C759?style=flat-square)

[简体中文](#简体中文) · [English](#english)

</div>

---

## 简体中文

### 简介

**LocMock** 是一款专为 macOS 设计的开源 iOS USB 模拟定位软件，由零第三方依赖的 **SwiftUI + MapKit 原生桌面客户端**（`LocMockApp`）与纯 Go 编写的 **本地守护进程与 CLI 驱动**（`locmockd` / `locmock`）组成。

无需越狱、无需安装 Xcode 完整工程、无需在手机端安装第三方 App，只需通过 USB 数据线将 iPhone 连接至 Mac，即可在地图上自由选点、搜地点或粘贴经纬度，实时高精度模拟设备定位。

---

### 核心特性

- **原生态桌面体验**：基于 SwiftUI 与 Apple MapKit 构建（支持标准 / 混合 / 卫星图层、快捷搜索地点、坐标直接输入、收藏夹与历史记录持久化）。
- **中国区坐标系精准自动纠偏**：内置 `WGS-84`、`GCJ-02`（火星坐标 / Apple 中国区 MapKit 坐标）与 `BD-09` 双向高精度转换引擎（牛顿迭代反解误差 `< 0.5m`），地图所见即所得，自动向 iPhone `CoreLocation` 下发标准 `WGS-84` 坐标。
- **5 步设备健康体检与自动准备**：可视化诊断并自动完成「USB 连接检测 → 设备配对与信任 → 开发者模式检查 → 开发者磁盘镜像（DDI）自动下载与挂载 → 安全隧道与 DVT 定位服务」。
- **长连接会话保活与自然微抖动**：针对 iOS 17+ 断开 DVT 通道立即失效的机制，内置每 `3s` 附加约 `±1m` 正交微抖动的保活心跳，防止定位回调停滞，并通过 `SSE` 实时向客户端推送状态。
- **全版本 iOS 协议自适配**：从 `iOS ≤ 16`、`iOS 17.0–17.3` 到 `iOS 17.4+ / 18+` 自动路由对应 DDI 与通信隧道，其中 `17.0–17.3` 内置一键图形化管理员授权隧道代理，退出自动恢复系统进程。
- **双模式架构与零真机 Mock 测试**：桌面客户端与 CLI 共用唯一的 `LocationController` 调度中枢，支持 `--mock` 虚拟设备模式离线开发与自动化验收。

---

### iOS 版本支持矩阵

| iOS 版本区间 | 底层通信协议与隧道方式 | 是否需要管理员权限 (`sudo`) | 说明 |
| :--- | :--- | :--- | :--- |
| **iOS ≤ 16** | 静态 Developer Disk Image + `simlocation` | **不需要** | 自动下载缓存对应版本 DDI 并挂载 |
| **iOS 17.0 – 17.3** | 内核 `utun` 隧道代理 (`locmock tunnel`) + `dtservicehub` | **需要** | macOS App 内支持一键弹窗授权；退出时自动 `SIGCONT` 恢复 `remoted` |
| **iOS 17.4+ / 18+** | 免 sudo 用户态隧道 (`CoreDeviceProxy`) + `dtservicehub` | **不需要** | 自动下载 Personalized DDI 并建立用户态安全隧道，开箱即用 |

---

### 系统架构与仓库目录

```text
LocMockApp (SwiftUI + MapKit) ──[127.0.0.1:0 HTTP + SSE + Bearer]──> cmd/locmockd ──┐
                                                                                     ├──> service.LocationController ──> coord / store / driver (go-ios | mock)
CLI 工具 (cmd/locmock) ──────────────────────────────────────────────────────────────┘
```

| 目录 / 文件 | 职责说明 |
| :--- | :--- |
| [cmd/locmockd/](cmd/locmockd/) | macOS App 托管的本地 Sidecar HTTP/SSE 守护进程（仅监听 `127.0.0.1:0`，`stdout` 输出单行握手 JSON） |
| [cmd/locmock/](cmd/locmock/) | 独立 CLI 命令行工具（`devices` / `prepare` / `set` / `reset` / `tunnel`） |
| [internal/coord/](internal/coord/) | 纯净地理坐标系数学库（WGS-84 / GCJ-02 / BD-09 互转、中国大陆围栏判定、Haversine 测距） |
| [internal/driver/](internal/driver/) | `go-ios` 真机驱动（DDI 挂载、用户态/内核隧道、DTX `LocationSimulation`）与 `MockDriver` |
| [internal/service/](internal/service/) | `DeviceManager`（5 步体检）与 `LocationController`（唯一调度中枢、会话保活、断连重连） |
| [internal/store/](internal/store/) | 原子写 JSON 持久化（`~/.locmock/` 下的 `favorites.json`、`history.json`、`ddi-cache/`） |
| [internal/api/](internal/api/) | 标准库 `http.ServeMux` REST 接口与 SSE 事件流 |
| [internal/model/](internal/model/) | 跨端领域模型与 `camelCase` JSON 契约 |
| [macos/LocMockApp/](macos/LocMockApp/) | 原生 SwiftUI + MapKit macOS 客户端工程（由 `project.yml` + `xcodegen` 驱动） |
| [Makefile](Makefile) | 统一构建、真机调试、UI 快照自检与 Release 打包脚本 |
| [GEMINI.md](GEMINI.md) | 架构设计约束、领域规范与开发者防坑手册 |

---

### 环境要求与快速开始

#### Homebrew 安装（推荐）

```bash
# 安装 macOS 桌面客户端（自动附带内置 locmock CLI）
brew install --cask vincentchyu/tap/locmock

# 或仅安装命令行工具 CLI
brew install vincentchyu/tap/locmock
```

> **首次打开提示**：应用使用本地自签名（Ad-hoc）。如首次启动被 macOS 安全机制拦截（或在 macOS Sequoia「隐私与安全性」中一直滞留「仍要打开」），请在终端清除隔离属性后重开「系统设置」：
> ```bash
> xattr -dr com.apple.quarantine /Applications/LocMock.app "$(brew --prefix)/Caskroom/locmock"
> ```

#### 环境要求（源码编译）
- **系统**：macOS 14.0 (Sonoma) 或更高版本
- **工具链**（源码编译需安装）：
  - Go `1.24+`（当前模块声明为 `go 1.27.1`，Module Path：`github.com/vincentchyu/locmock`）
  - Xcode `16.0+` 与 Command Line Tools
  - [XcodeGen](https://github.com/yonaskolb/XcodeGen)（`brew install xcodegen`）

#### 编译并安装桌面客户端

```bash
# 1. 编译 Release 版 LocMock.app 并直接安装至 /Applications/ 立即启动
make install-macos

# 或者仅构建打包产物至 dist/
make macos        # 生成 dist/LocMock.app（内嵌 locmockd 与 locmock）
make dmg          # 生成 DMG 安装镜像、ZIP 压缩包与 SHA-256 校验文件
```

#### 使用虚拟设备预览（无需连接 iPhone）

```bash
# 编译并启动带内置 Mock 设备的后端守护进程
make run-mock
```

---

### CLI 命令行用法

运行 `make build-go` 后，可执行文件将生成至 `build/locmock`：

```bash
# 1. 列出通过 USB 连接的 iOS 设备（支持 --json 输出）
./build/locmock devices
./build/locmock --json devices

# 2. 对目标设备执行 5 步检查与 DDI / 隧道准备（单设备连接时可省略 --udid）
./build/locmock prepare [--udid <UDID>]

# 3. 下发模拟定位并持续保活（默认按中国区 MapKit GCJ-02 自动纠偏为 WGS-84）
./build/locmock set --lat 39.915017 --lng 116.444587 --crs mapkit --name "北京" --hold

# 若输入坐标本身已是标准 WGS-84，可显式指定 --crs wgs84
./build/locmock set --lat 51.507351 --lng -0.127758 --crs wgs84 --name "London" --hold

# 4. 停止模拟并恢复手机真实 GPS
./build/locmock reset [--udid <UDID>]

# 5. （仅 iOS 17.0–17.3 需要）在终端手动启动管理员内核隧道代理
make tunnel
# 等价于: sudo ./build/locmock tunnel
```

---

### 常见问题与排障提示

1. **手机已插线但软件中显示“未检测到 iOS 设备”？**
   - 请确认使用的是支持**数据传输**的 USB 数据线（部分快充线仅供电无数据通道），并在手机解锁状态下点击**「信任此电脑」**。
   - 可在终端运行 `make devices` 确认设备是否已通过 USB 识别。
2. **模拟成功且苹果自带地图已跳转，但微信等 App 仍显示真实位置？**
   - iOS 微信等应用在室内环境下会融合周围 Wi-Fi BSSID 热点进行辅助定位，从而短暂拉回真实坐标。
   - **解决方法**：关闭 iPhone 的 **Wi-Fi**（仅保留蜂窝移动网络）并重新打开目标 App，即可稳定显示模拟位置。
3. **运行 iOS 17.0–17.3 内核隧道时，电脑上同时开着代理软件（TUN 模式）会冲突吗？**
   - LocMock 的内核隧道只会新建独立的空闲 `utunX` 网卡并绑定局部 IPv6 `/64` 路由，**不会修改默认路由、DNS 或系统代理，也不会影响代理软件自身上网**。
   - 仅需注意：若代理软件开启了 **IPv6 TUN** 并接管了私有网段，请在代理软件的 TUN 绕过/排除网段（如 `route-exclude-address`）中放行 `fc00::/7`、`fe80::/10` 与 `127.0.0.0/8`。
   - **iOS 17.4+ / 18+ 设备**走纯用户态协议栈，不创建内核 `utun`，与任何代理软件完全零交集。

---

### 开发、测试与 UI 快照验证

```bash
make help           # 查看完整构建、调试与测试指令菜单
make test-go        # 运行 go vet 与 go test -race -count=1 ./...（零真机秒级通过）
make test-macos     # 编译并运行 LocMockAppTests（模型、Sidecar 客户端与快照测试）
make ui-snapshots   # 生成 macOS SwiftUI 离屏多态快照至 .derivedData/ui_snapshots/macos/
make clean          # 清理 build/、dist/、.derivedData/ 等构建缓存
```

---

### 免责声明

本项目仅供 **iOS 应用定位功能开发调试、自动化测试及个人学习研究** 使用。请严格遵守所在地区法律法规及各平台服务条款，切勿将本工具用于任何欺诈、作弊或侵犯他人权益的用途。

---

## English

### Overview

**LocMock** is an open-source, jailbreak-free iOS USB location simulation application for macOS. It pairs a zero-dependency **native SwiftUI + MapKit desktop app** (`LocMockApp`) with a **pure Go core engine & CLI** (`locmockd` / `locmock`) powered by [`go-ios`](https://github.com/danielpaulus/go-ios).

Simply plug your iPhone into your Mac via USB—no jailbreak, no Xcode project deployment on device, and no third-party iOS companion app required. Pick any point on the map, search places, or paste coordinates to simulate GPS locations accurately in real time.

---

### Key Features

- **Native macOS Experience**: Built cleanly with SwiftUI and Apple MapKit (Standard / Hybrid / Satellite map styles, place search, direct coordinate input, favorites, and persistent location history).
- **Accurate China Coordinate Conversion**: Built-in `WGS-84`, `GCJ-02`, and `BD-09` coordinate transformer (Newton-Raphson inverse solver with `< 0.5m` precision). Automatically converts Mainland China Apple MapKit (`GCJ-02`) coordinates into standard `WGS-84` before injecting into iOS `CoreLocation`.
- **5-Step Device Health Check & Auto-Provisioning**: Visualizes and automates `USB Connection → Pairing & Trust → Developer Mode → Developer Disk Image (DDI) → Secure Tunnel & DVT Location Service`.
- **Persistent Session Keep-Alive with Micro-Jitter**: Automatically refreshes the DVT simulation channel every `3s` with an orthogonal `±1m` micro-jitter to prevent iOS 17+ location callbacks from stalling, while streaming live state updates over `SSE`.
- **Adaptive iOS Protocol Routing**: Seamlessly adapts across `iOS ≤ 16`, `iOS 17.0–17.3` (built-in one-click privileged `utun` tunnel agent with automatic `remoted` restore on exit), and `iOS 17.4+ / 18+` (rootless userspace tunnel).
- **Unified Controller & Offline Mock Mode**: Both `LocMockApp` and the `locmock` CLI share the same `LocationController` dispatcher, with built-in `--mock` support for hardware-free development and CI testing.

---

### iOS Version Compatibility Matrix

| iOS Version | Transport & Simulation Protocol | Admin Privileges (`sudo`) | Notes |
| :--- | :--- | :--- | :--- |
| **iOS ≤ 16** | Static DDI + `simlocation` | **Not required** | Automatically downloads, caches, and mounts the matching DDI |
| **iOS 17.0 – 17.3** | Kernel `utun` tunnel agent (`locmock tunnel`) + `dtservicehub` | **Required** | One-click GUI authorization inside `LocMockApp`; automatically restores `remoted` via `SIGCONT` on exit |
| **iOS 17.4+ / 18+** | Rootless userspace tunnel (`CoreDeviceProxy`) + `dtservicehub` | **Not required** | Automatically mounts Personalized DDI and establishes a userspace tunnel out of the box |

---

### Architecture & Repository Layout

```text
LocMockApp (SwiftUI + MapKit) ──[127.0.0.1:0 HTTP + SSE + Bearer]──> cmd/locmockd ──┐
                                                                                     ├──> service.LocationController ──> coord / store / driver (go-ios | mock)
CLI (cmd/locmock) ───────────────────────────────────────────────────────────────────┘
```

| Path | Responsibility |
| :--- | :--- |
| [cmd/locmockd/](cmd/locmockd/) | Local sidecar HTTP/SSE daemon managed by `LocMockApp` (binds `127.0.0.1:0`, prints single-line handshake JSON to `stdout`) |
| [cmd/locmock/](cmd/locmock/) | Standalone CLI tool (`devices`, `prepare`, `set`, `reset`, `tunnel`) |
| [internal/coord/](internal/coord/) | Pure geodesic math (`WGS-84` / `GCJ-02` / `BD-09` conversion, Mainland China bounds, Haversine distance) |
| [internal/driver/](internal/driver/) | `go-ios` hardware driver (DDI mounter, userspace/kernel tunnels, DTX `LocationSimulation`) & `MockDriver` |
| [internal/service/](internal/service/) | `DeviceManager` (5-step diagnostics) and `LocationController` (single control hub, keep-alive, reconnect) |
| [internal/store/](internal/store/) | Atomic JSON persistence (`favorites.json`, `history.json`, and `ddi-cache/` under `~/.locmock/`) |
| [internal/api/](internal/api/) | Standard-library `http.ServeMux` REST endpoints and SSE event broker |
| [internal/model/](internal/model/) | Shared domain models and `camelCase` JSON contracts |
| [macos/LocMockApp/](macos/LocMockApp/) | Native SwiftUI + MapKit macOS client managed via `project.yml` + `xcodegen` |
| [Makefile](Makefile) | Unified build, device CLI, UI snapshot, and Release packaging orchestration |
| [GEMINI.md](GEMINI.md) | Architectural guidelines, coordinate contracts, and engineering notes |

---

### Requirements & Quick Start

#### Install via Homebrew (Recommended)

```bash
# Install the macOS desktop app (includes bundled locmock CLI)
brew install --cask vincentchyu/tap/locmock

# Or install the standalone CLI only
brew install vincentchyu/tap/locmock
```

> **First Launch Note (Gatekeeper)**: Since the app is ad-hoc signed, if macOS blocks opening it (or "Open Anyway" stays stuck in System Settings on macOS Sequoia), clear the quarantine attributes and reopen System Settings:
> ```bash
> xattr -dr com.apple.quarantine /Applications/LocMock.app "$(brew --prefix)/Caskroom/locmock"
> ```

#### Requirements (Build from Source)
- **OS**: macOS 14.0 (Sonoma) or later
- **Build Toolchain**:
  - Go `1.24+` (module `github.com/vincentchyu/locmock` targets `go 1.27.1`)
  - Xcode `16.0+` & Command Line Tools
  - [XcodeGen](https://github.com/yonaskolb/XcodeGen) (`brew install xcodegen`)

#### Build & Install the macOS App

```bash
# 1. Build Release LocMock.app, install to /Applications/, and launch
make install-macos

# Or build distributable artifacts into dist/
make macos        # Produces dist/LocMock.app (embeds locmockd and locmock)
make dmg          # Produces .dmg, .zip, and SHA-256 checksums.txt
```

#### Try with Built-in Mock Devices (No Physical iPhone Required)

```bash
# Build and launch locmockd with a simulated virtual iPhone
make run-mock
```

---

### CLI Usage

After running `make build-go`, the CLI binary is available at `build/locmock`:

```bash
# 1. List USB-connected iOS devices (supports --json)
./build/locmock devices
./build/locmock --json devices

# 2. Run 5-step device check & mount DDI / tunnel (--udid optional when only 1 device is connected)
./build/locmock prepare [--udid <UDID>]

# 3. Simulate location and hold keep-alive session (auto-converts Mainland China MapKit GCJ-02 to WGS-84)
./build/locmock set --lat 39.915017 --lng 116.444587 --crs mapkit --name "Beijing" --hold

# Specify --crs wgs84 if your input coordinates are already standard WGS-84
./build/locmock set --lat 51.507351 --lng -0.127758 --crs wgs84 --name "London" --hold

# 4. Stop simulation and restore real device GPS
./build/locmock reset [--udid <UDID>]

# 5. (iOS 17.0–17.3 only) Manually start the privileged kernel tunnel agent from terminal
make tunnel
# Equivalent to: sudo ./build/locmock tunnel
```

---

### Troubleshooting & Tips

1. **iPhone is plugged in via USB, but LocMock shows no devices?**
   - Ensure you are using a **data-capable** USB cable (charge-only cables will not expose `usbmuxd`), unlock your iPhone, and tap **"Trust This Computer"**.
   - Run `make devices` to verify USB enumeration.
2. **Apple Maps updates to the simulated location, but apps like WeChat still show the real indoor location?**
   - Certain apps blend nearby **Wi-Fi BSSID** signals indoors, overriding raw GPS coordinates briefly.
   - **Solution**: Turn off **Wi-Fi** on the iPhone (keep cellular data enabled) and reopen the app.
3. **Does the iOS 17.0–17.3 kernel tunnel interfere with proxy software running in TUN mode?**
   - No. LocMock creates a separate, unused `utunX` interface with only a scoped IPv6 `/64` link route—it never touches default routes, DNS, or system proxy settings.
   - If your proxy's **IPv6 TUN** mode hijacks private ranges, exclude `fc00::/7`, `fe80::/10`, and `127.0.0.0/8` in your proxy TUN `route-exclude-address` list.
   - **iOS 17.4+ / 18+ devices** use a pure userspace tunnel and never create a kernel `utun` interface at all.

---

### Development & Testing

```bash
make help           # Show all available build, test, and packaging targets
make test-go        # Run go vet and go test -race -count=1 ./... (no physical device needed)
make test-macos     # Build and run LocMockAppTests (models, Sidecar client, and snapshots)
make ui-snapshots   # Render headless SwiftUI snapshots into .derivedData/ui_snapshots/macos/
make clean          # Remove build/, dist/, and .derivedData/ artifacts
```

---

### Disclaimer

LocMock is intended strictly for **iOS location feature development, automated QA testing, and personal educational research**. Please comply with all applicable local laws and platform terms of service. Do not use this software for fraud, cheating, or any unauthorized activities.
