import Foundation
import MapKit
import Observation
import SwiftUI

@MainActor
@Observable
final class AppStore {
    // MARK: - 配置与依赖

    let launchConfig: LaunchConfiguration
    let sidecarManager = SidecarManager()
    let tunnelManager = PrivilegedTunnelManager()
    let searchService = LocationSearchService()
    private(set) var client: SidecarClient?
    private var sseTask: Task<Void, Never>?
    private var toastTask: Task<Void, Never>?
    private var isBootstrapped = false

    // MARK: - 设备与定位状态

    var devices: [DeviceInfo] = []
    var selectedDeviceUDID: String?
    var favorites: [Favorite] = []
    var history: [HistoryItem] = []

    var savedTab: SavedSectionTab = .favorites
    var mapStyle: MapStyleOption = .standard
    var autoConvertCN: Bool = true

    var pendingSelection: PendingLocationSelection?
    var cameraPosition: MapCameraPosition = .region(
        MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: 39.905502, longitude: 116.397632),
            span: MKCoordinateSpan(latitudeDelta: 0.045, longitudeDelta: 0.045)
        )
    )

    // MARK: - UI 交互状态

    var focusSearchTrigger: Int = 0
    var isCoordinateSheetPresented: Bool = false
    var isSaveFavoriteSheetPresented: Bool = false
    var editingFavorite: Favorite?

    var isBootingSidecar: Bool = false
    var isPreparingDevice: Bool = false
    var isUpdatingLocation: Bool = false
    var isPrivilegedTunnelRunning: Bool = false
    var isPrivilegedTunnelDeviceConnected: Bool = false
    var privilegedTunnelLastError: String?
    var isStartingPrivilegedTunnel: Bool = false
    var isSidecarMock: Bool = false
    var sidecarStatusText: String = "未连接"
    var sidecarVersion: String = "0.1.0"
    var lastErrorMessage: String?
    var toastMessage: String?

    init(launchConfig: LaunchConfiguration = .current) {
        self.launchConfig = launchConfig
        if launchConfig.mode == .uiPreviewMock || launchConfig.isRunningTests {
            applyPreviewFixture(launchConfig.fixtureKind)
        }
    }

    var activeDevice: DeviceInfo? {
        if let selectedDeviceUDID,
           let matched = devices.first(where: { $0.udid == selectedDeviceUDID }) {
            return matched
        }
        return devices.first
    }

    var canSimulatePending: Bool {
        guard let device = activeDevice, pendingSelection != nil else { return false }
        return device.ready && !isUpdatingLocation && !isPreparingDevice
    }

    var canResetLocation: Bool {
        guard let device = activeDevice else { return false }
        return device.simulating && !isUpdatingLocation
    }

    // MARK: - 生命周期

    func bootstrapIfNeeded() async {
        guard !isBootstrapped else { return }
        isBootstrapped = true

        if launchConfig.mode == .uiPreviewMock || launchConfig.isRunningTests {
            return
        }

        await startLiveSidecar()
    }

    func shutdown() {
        sseTask?.cancel()
        sseTask = nil
        toastTask?.cancel()
        toastTask = nil
        tunnelManager.stopPrivilegedTunnelSynchronouslyOnExit()
        sidecarManager.stop()
    }

    func startLiveSidecar() async {
        isBootingSidecar = true
        lastErrorMessage = nil
        sidecarStatusText = launchConfig.mode == .sidecarMock ? "正在启动 Mock 核心…" : "正在启动定位核心…"
        defer { isBootingSidecar = false }

        do {
            let handshake = try await sidecarManager.start(useMockMode: launchConfig.mode == .sidecarMock)
            let client = SidecarClient(port: handshake.port, token: handshake.token)
            self.client = client
            self.isSidecarMock = handshake.mock
            self.sidecarStatusText = handshake.mock ? "Mock 调试服务 · 端口 \(handshake.port)" : "核心已连接 · 端口 \(handshake.port)"

            async let healthInfo = client.health()
            async let initialDevices = client.listDevices()
            async let initialFavorites = client.listFavorites()
            async let initialHistory = client.listHistory()

            let (health, devs, favs, hist) = try await (healthInfo, initialDevices, initialFavorites, initialHistory)
            self.sidecarVersion = health.version
            self.isSidecarMock = health.mock
            self.devices = devs
            if self.selectedDeviceUDID == nil {
                self.selectedDeviceUDID = devs.first?.udid
            }
            self.favorites = favs
            self.history = hist

            if let loc = activeDevice?.currentLocation {
                moveCamera(to: loc.displayCoord, spanDelta: 0.03)
            }

            await refreshPrivilegedTunnelStatus()
            startEventStream(client: client)
        } catch {
            sidecarStatusText = "核心启动失败"
            lastErrorMessage = error.localizedDescription
        }
    }

    private func startEventStream(client: SidecarClient) {
        sseTask?.cancel()
        sseTask = Task { [weak self] in
            while !Task.isCancelled {
                do {
                    for try await event in client.streamEvents() {
                        if Task.isCancelled { break }
                        self?.handleSSEEvent(event)
                    }
                } catch {
                    if Task.isCancelled { break }
                }
                try? await Task.sleep(for: .seconds(1.5))
            }
        }
    }

    private func handleSSEEvent(_ event: SidecarSSEEvent) {
        switch event {
        case .devices(let updatedDevices):
            self.devices = updatedDevices
            if let current = selectedDeviceUDID,
               !updatedDevices.contains(where: { $0.udid == current }) {
                selectedDeviceUDID = updatedDevices.first?.udid
            } else if selectedDeviceUDID == nil {
                selectedDeviceUDID = updatedDevices.first?.udid
            }
        case .deviceUpdated(let device):
            upsertDevice(device)
        case .healthProgress(let udid, let step, let device):
            if let device {
                upsertDevice(device)
            } else if let udid, let step {
                updateHealthStep(udid: udid, step: step)
            }
        case .heartbeat:
            break
        }
    }

    private func upsertDevice(_ device: DeviceInfo) {
        if let idx = devices.firstIndex(where: { $0.udid == device.udid }) {
            devices[idx] = device
        } else {
            devices.append(device)
        }
        if selectedDeviceUDID == nil {
            selectedDeviceUDID = device.udid
        }
    }

    private func updateHealthStep(udid: String, step: HealthStep) {
        guard let idx = devices.firstIndex(where: { $0.udid == udid }) else { return }
        let dev = devices[idx]
        var steps = dev.healthSteps
        if let sIdx = steps.firstIndex(where: { $0.key == step.key }) {
            steps[sIdx] = step
        } else {
            steps.append(step)
        }
        devices[idx] = DeviceInfo(
            udid: dev.udid,
            name: dev.name,
            productType: dev.productType,
            modelName: dev.modelName,
            iosVersion: dev.iosVersion,
            batteryLevel: dev.batteryLevel,
            connectionType: dev.connectionType,
            ready: dev.ready,
            simulating: dev.simulating,
            sessionState: dev.sessionState,
            currentLocation: dev.currentLocation,
            healthSteps: steps
        )
    }

    // MARK: - 设备控制操作

    func refreshDevices() async {
        if launchConfig.mode == .uiPreviewMock {
            showToast("预览模式下已刷新静态设备列表")
            return
        }
        guard let client else {
            await startLiveSidecar()
            return
        }
        do {
            let latest = try await client.listDevices()
            devices = latest
            if selectedDeviceUDID == nil || !latest.contains(where: { $0.udid == selectedDeviceUDID }) {
                selectedDeviceUDID = latest.first?.udid
            }
            await refreshPrivilegedTunnelStatus()
            showToast("已刷新设备列表（\(latest.count) 台）")
        } catch {
            lastErrorMessage = error.localizedDescription
        }
    }

    func prepareSelectedDevice() async {
        guard let device = activeDevice else { return }
        isPreparingDevice = true
        lastErrorMessage = nil
        defer { isPreparingDevice = false }

        if launchConfig.mode == .uiPreviewMock {
            let readyDevice = DeviceInfo(
                udid: device.udid,
                name: device.name,
                productType: device.productType,
                modelName: device.modelName,
                iosVersion: device.iosVersion,
                batteryLevel: device.batteryLevel,
                connectionType: device.connectionType,
                ready: true,
                simulating: device.simulating,
                sessionState: device.simulating ? "active" : "idle",
                currentLocation: device.currentLocation,
                healthSteps: MockFixtures.defaultHealthStepsReady
            )
            upsertDevice(readyDevice)
            showToast("设备环境已全部就绪")
            return
        }

        guard let client else { return }
        do {
            let updated = try await client.prepareDevice(udid: device.udid)
            upsertDevice(updated)
            await refreshPrivilegedTunnelStatus()
            if updated.ready {
                showToast("设备体检与通道准备完成")
            } else {
                showToast("部分体检项仍需手动处理，请查看左侧引导")
            }
        } catch {
            let latestDevices = (try? await client.listDevices()) ?? []
            if !latestDevices.isEmpty {
                devices = latestDevices
            }
            await refreshPrivilegedTunnelStatus()
            if device.requiresPrivilegedTunnel && !isPrivilegedTunnelRunning {
                showToast("iOS \(device.iosVersion) 需先点击「授权开启 iOS 17.0–17.3 隧道」")
            } else {
                lastErrorMessage = error.localizedDescription
            }
        }
    }

    func refreshPrivilegedTunnelStatus() async {
        guard launchConfig.mode != .uiPreviewMock else { return }
        let status = await tunnelManager.fetchStatus(for: activeDevice?.udid)
        isPrivilegedTunnelRunning = status.isAgentRunning
        isPrivilegedTunnelDeviceConnected = status.isDeviceConnected(udid: activeDevice?.udid)
        privilegedTunnelLastError = status.lastError
    }

    func authorizeAndStartLegacy17Tunnel() async {
        guard !isStartingPrivilegedTunnel else { return }
        isStartingPrivilegedTunnel = true
        lastErrorMessage = nil
        defer { isStartingPrivilegedTunnel = false }

        if launchConfig.mode == .uiPreviewMock {
            isPrivilegedTunnelRunning = true
            isPrivilegedTunnelDeviceConnected = true
            privilegedTunnelLastError = nil
            await prepareSelectedDevice()
            return
        }

        do {
            try await tunnelManager.startPrivilegedTunnel(udid: activeDevice?.udid)
            await refreshPrivilegedTunnelStatus()
            if isPrivilegedTunnelDeviceConnected {
                showToast("内核隧道已授权启动，正在完成设备准备…")
            } else {
                showToast("内核隧道代理已启动，正在等待设备完成握手…")
            }
            await prepareSelectedDevice()
        } catch PrivilegedTunnelError.userCanceled {
            showToast("已取消系统管理员授权")
        } catch {
            await refreshPrivilegedTunnelStatus()
            lastErrorMessage = error.localizedDescription
        }
    }

    func retryLegacy17Tunnel() async {
        if launchConfig.mode == .uiPreviewMock {
            isPrivilegedTunnelRunning = true
            isPrivilegedTunnelDeviceConnected = true
            privilegedTunnelLastError = nil
            await prepareSelectedDevice()
            return
        }
        await tunnelManager.triggerRetry(udid: activeDevice?.udid)
        showToast("正在重新握手建立内核隧道…")
        await prepareSelectedDevice()
    }

    func stopLegacy17Tunnel() async {
        if launchConfig.mode == .uiPreviewMock {
            isPrivilegedTunnelRunning = false
            isPrivilegedTunnelDeviceConnected = false
            privilegedTunnelLastError = nil
            showToast("已关闭管理员内核隧道")
            return
        }
        await tunnelManager.stopPrivilegedTunnel()
        isPrivilegedTunnelRunning = false
        isPrivilegedTunnelDeviceConnected = false
        privilegedTunnelLastError = nil
        await refreshDevices()
        showToast("已停止内核隧道并恢复系统服务")
    }

    // MARK: - 选点、坐标转换与定位模拟

    func selectCoordinate(
        _ coord: Coordinate,
        name: String,
        crs: CoordinateSystem,
        moveCameraToSelection: Bool
    ) async {
        let converted: CoordConvertResponse
        if let client, launchConfig.mode != .uiPreviewMock {
            do {
                converted = try await client.convertCoord(
                    CoordConvertRequest(
                        lat: coord.lat,
                        lng: coord.lng,
                        crs: crs.rawValue,
                        autoConvertCN: autoConvertCN
                    )
                )
            } catch {
                lastErrorMessage = error.localizedDescription
                converted = PreviewCoordConverter.convertPreview(
                    lat: coord.lat,
                    lng: coord.lng,
                    crs: crs,
                    autoConvertCN: autoConvertCN
                )
            }
        } else {
            converted = PreviewCoordConverter.convertPreview(
                lat: coord.lat,
                lng: coord.lng,
                crs: crs,
                autoConvertCN: autoConvertCN
            )
        }

        pendingSelection = PendingLocationSelection(
            name: name,
            displayCoord: converted.mapkit,
            wgs84Coord: converted.wgs84,
            inputCRS: crs,
            inChinaMainland: converted.inChinaMainland,
            autoConverted: converted.autoConverted
        )

        if moveCameraToSelection {
            moveCamera(to: converted.mapkit, spanDelta: 0.025)
        }
    }

    func setAutoConvertCN(_ enabled: Bool) async {
        autoConvertCN = enabled
        guard let current = pendingSelection else { return }
        let inputCoord = current.inputCRS == .wgs84 ? current.wgs84Coord : current.displayCoord
        await selectCoordinate(inputCoord, name: current.name, crs: current.inputCRS, moveCameraToSelection: false)
    }

    func simulatePendingLocation() async {
        guard let device = activeDevice else {
            lastErrorMessage = "当前没有可用设备，请先连接 iOS 设备或使用 Mock 模式。"
            return
        }
        guard device.ready else {
            lastErrorMessage = "设备环境尚未就绪，请先点击左侧「一键准备设备」完成 5 步检查。"
            return
        }
        guard let pending = pendingSelection else { return }

        isUpdatingLocation = true
        lastErrorMessage = nil
        defer { isUpdatingLocation = false }

        if launchConfig.mode == .uiPreviewMock {
            let simulated = SimulatedLocation(
                name: pending.name,
                displayCoord: pending.displayCoord,
                wgs84Coord: pending.wgs84Coord,
                inputCRS: pending.inputCRS.rawValue,
                autoConverted: pending.autoConverted,
                updatedAt: ISO8601DateFormatter().string(from: Date())
            )
            let updated = DeviceInfo(
                udid: device.udid,
                name: device.name,
                productType: device.productType,
                modelName: device.modelName,
                iosVersion: device.iosVersion,
                batteryLevel: device.batteryLevel,
                connectionType: device.connectionType,
                ready: device.ready,
                simulating: true,
                sessionState: "active",
                currentLocation: simulated,
                healthSteps: device.healthSteps
            )
            upsertDevice(updated)
            if pendingSelection == pending {
                pendingSelection = nil
            }
            let newHistory = HistoryItem(
                id: UUID().uuidString,
                name: pending.name,
                deviceUDID: device.udid,
                deviceName: device.name,
                wgs84Coord: pending.wgs84Coord,
                displayCoord: pending.displayCoord,
                usedAt: simulated.updatedAt
            )
            history.insert(newHistory, at: 0)
            showToast("已开始模拟：\(pending.name)")
            return
        }

        guard let client else { return }
        do {
            // 直接按待模拟选点的 displayCoord/mapkit 或 wgs84Coord 传递，确保与用户看到的最终结果一致
            let req = SetLocationRequest(
                lat: pending.inputCRS == .wgs84 ? pending.wgs84Coord.lat : pending.displayCoord.lat,
                lng: pending.inputCRS == .wgs84 ? pending.wgs84Coord.lng : pending.displayCoord.lng,
                crs: pending.inputCRS == .wgs84 ? CoordinateSystem.wgs84.rawValue : CoordinateSystem.mapkit.rawValue,
                name: pending.name,
                autoConvertCN: autoConvertCN
            )
            let resp = try await client.setLocation(udid: device.udid, request: req)
            upsertDevice(resp.device)
            if pendingSelection == pending {
                pendingSelection = nil
            }
            if let latestHist = try? await client.listHistory() {
                history = latestHist
            }
            showToast("已模拟位置：\(resp.location.name)")
        } catch {
            lastErrorMessage = error.localizedDescription
        }
    }

    func resetSelectedDeviceLocation() async {
        guard let device = activeDevice, device.simulating else { return }
        isUpdatingLocation = true
        lastErrorMessage = nil
        defer { isUpdatingLocation = false }

        if launchConfig.mode == .uiPreviewMock {
            let updated = DeviceInfo(
                udid: device.udid,
                name: device.name,
                productType: device.productType,
                modelName: device.modelName,
                iosVersion: device.iosVersion,
                batteryLevel: device.batteryLevel,
                connectionType: device.connectionType,
                ready: device.ready,
                simulating: false,
                sessionState: "idle",
                currentLocation: nil,
                healthSteps: device.healthSteps
            )
            upsertDevice(updated)
            showToast("已还原真实 GPS 定位")
            return
        }

        guard let client else { return }
        do {
            let updated = try await client.resetLocation(udid: device.udid)
            upsertDevice(updated)
            showToast("已还原设备真实定位")
        } catch {
            lastErrorMessage = error.localizedDescription
        }
    }

    // MARK: - 收藏夹与历史记录

    func focusFavorite(_ fav: Favorite, simulateImmediately: Bool) async {
        await selectCoordinate(
            fav.displayCoord,
            name: fav.name,
            crs: .mapkit,
            moveCameraToSelection: true
        )
        if simulateImmediately {
            await simulatePendingLocation()
        }
    }

    func focusHistory(_ item: HistoryItem, simulateImmediately: Bool) async {
        await selectCoordinate(
            item.displayCoord,
            name: item.name,
            crs: .mapkit,
            moveCameraToSelection: true
        )
        if simulateImmediately {
            await simulatePendingLocation()
        }
    }

    func openSaveFavoriteSheet(editing: Favorite? = nil) {
        editingFavorite = editing
        isSaveFavoriteSheetPresented = true
    }

    func saveFavorite(name: String, note: String) async {
        let trimmedName = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedName.isEmpty else { return }

        if let editing = editingFavorite {
            if launchConfig.mode == .uiPreviewMock {
                if let idx = favorites.firstIndex(where: { $0.id == editing.id }) {
                    favorites[idx] = Favorite(
                        id: editing.id,
                        name: trimmedName,
                        note: note,
                        wgs84Coord: editing.wgs84Coord,
                        displayCoord: editing.displayCoord,
                        createdAt: editing.createdAt
                    )
                }
                editingFavorite = nil
                isSaveFavoriteSheetPresented = false
                showToast("已更新收藏备注")
                return
            }

            guard let client else { return }
            do {
                let created = try await client.createFavorite(
                    CreateFavoriteRequest(
                        name: trimmedName,
                        note: note,
                        lat: editing.wgs84Coord.lat,
                        lng: editing.wgs84Coord.lng,
                        crs: CoordinateSystem.wgs84.rawValue,
                        autoConvertCN: autoConvertCN
                    )
                )
                _ = try? await client.deleteFavorite(id: editing.id)
                favorites.removeAll { $0.id == editing.id }
                favorites.insert(created, at: 0)
                editingFavorite = nil
                isSaveFavoriteSheetPresented = false
                showToast("已更新收藏：\(created.name)")
            } catch {
                lastErrorMessage = error.localizedDescription
            }
            return
        }

        // 新增收藏：优先取待确认选点，否则取当前模拟位置
        let targetName = trimmedName
        let coord: Coordinate
        let crs: CoordinateSystem
        if let pending = pendingSelection {
            coord = pending.displayCoord
            crs = .mapkit
        } else if let current = activeDevice?.currentLocation {
            coord = current.displayCoord
            crs = .mapkit
        } else {
            lastErrorMessage = "请先在地图点击或搜索选择一个位置，再保存到收藏夹。"
            return
        }

        if launchConfig.mode == .uiPreviewMock {
            let converted = PreviewCoordConverter.convertPreview(
                lat: coord.lat,
                lng: coord.lng,
                crs: crs,
                autoConvertCN: autoConvertCN
            )
            let newFav = Favorite(
                id: UUID().uuidString,
                name: targetName,
                note: note,
                wgs84Coord: converted.wgs84,
                displayCoord: converted.mapkit,
                createdAt: ISO8601DateFormatter().string(from: Date())
            )
            favorites.insert(newFav, at: 0)
            isSaveFavoriteSheetPresented = false
            savedTab = .favorites
            showToast("已收藏：\(targetName)")
            return
        }

        guard let client else { return }
        do {
            let created = try await client.createFavorite(
                CreateFavoriteRequest(
                    name: targetName,
                    note: note,
                    lat: coord.lat,
                    lng: coord.lng,
                    crs: crs.rawValue,
                    autoConvertCN: autoConvertCN
                )
            )
            favorites.insert(created, at: 0)
            isSaveFavoriteSheetPresented = false
            savedTab = .favorites
            showToast("已收藏：\(created.name)")
        } catch {
            lastErrorMessage = error.localizedDescription
        }
    }

    func deleteFavorite(_ fav: Favorite) async {
        if launchConfig.mode == .uiPreviewMock {
            favorites.removeAll { $0.id == fav.id }
            showToast("已删除收藏：\(fav.name)")
            return
        }
        guard let client else { return }
        do {
            _ = try await client.deleteFavorite(id: fav.id)
            favorites.removeAll { $0.id == fav.id }
            showToast("已删除收藏：\(fav.name)")
        } catch {
            lastErrorMessage = error.localizedDescription
        }
    }

    func clearHistory() async {
        if launchConfig.mode == .uiPreviewMock {
            history.removeAll()
            showToast("已清空历史记录")
            return
        }
        guard let client else { return }
        do {
            _ = try await client.clearHistory()
            history.removeAll()
            showToast("已清空历史记录")
        } catch {
            lastErrorMessage = error.localizedDescription
        }
    }

    // MARK: - 地图视角与辅助

    func moveCamera(to coord: Coordinate, spanDelta: Double = 0.03) {
        cameraPosition = .region(
            MKCoordinateRegion(
                center: coord.clLocationCoordinate,
                span: MKCoordinateSpan(latitudeDelta: spanDelta, longitudeDelta: spanDelta)
            )
        )
    }

    func triggerSearchFocus() {
        focusSearchTrigger += 1
    }

    func showToast(_ text: String) {
        toastTask?.cancel()
        toastMessage = text
        toastTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(2.8))
            if !Task.isCancelled {
                self?.toastMessage = nil
            }
        }
    }

    // MARK: - 静态预览夹具（用于 --ui-preview-mock 与快照测试）

    func applyPreviewFixture(_ kind: UIFixtureKind) {
        isSidecarMock = true
        sidecarStatusText = "UI 离线预览模式"
        lastErrorMessage = nil

        switch kind {
        case .simulating:
            devices = [MockFixtures.simulatingDevice, MockFixtures.standbyDevice]
            selectedDeviceUDID = MockFixtures.simulatingDevice.udid
            favorites = MockFixtures.sampleFavorites
            history = MockFixtures.sampleHistory
            pendingSelection = MockFixtures.pendingSelectionDefault
            if let loc = MockFixtures.simulatingDevice.currentLocation {
                moveCamera(to: loc.displayCoord, spanDelta: 0.04)
            }

        case .needsPrepare:
            devices = [MockFixtures.standbyDevice, MockFixtures.simulatingDevice]
            selectedDeviceUDID = MockFixtures.standbyDevice.udid
            favorites = MockFixtures.sampleFavorites
            history = MockFixtures.sampleHistory
            pendingSelection = MockFixtures.pendingSelectionDefault
            moveCamera(to: MockFixtures.pendingSelectionDefault.displayCoord, spanDelta: 0.04)

        case .ios173NeedsTunnel:
            isPrivilegedTunnelRunning = false
            isPrivilegedTunnelDeviceConnected = false
            privilegedTunnelLastError = nil
            devices = [MockFixtures.ios173DeviceNeedsTunnel, MockFixtures.simulatingDevice]
            selectedDeviceUDID = MockFixtures.ios173DeviceNeedsTunnel.udid
            favorites = MockFixtures.sampleFavorites
            history = MockFixtures.sampleHistory
            pendingSelection = MockFixtures.pendingSelectionDefault
            moveCamera(to: MockFixtures.pendingSelectionDefault.displayCoord, spanDelta: 0.04)

        case .empty:
            devices = []
            selectedDeviceUDID = nil
            favorites = []
            history = []
            pendingSelection = nil

        case .longText:
            devices = [MockFixtures.longTextDevice]
            selectedDeviceUDID = MockFixtures.longTextDevice.udid
            favorites = [
                Favorite(
                    id: "fav-long",
                    name: "北京市朝阳区建国门外大街甲1号国贸大厦A座东门主入口长期测试用超长名称基准点",
                    note: "这是一段用来验证侧边栏与卡片在极限超长文本下是否能够优雅换行且不发生溢出或截断破图的备注说明文本。",
                    wgs84Coord: Coordinate(lat: 39.908212, lng: 116.452420),
                    displayCoord: Coordinate(lat: 39.909604, lng: 116.458643),
                    createdAt: "2026-12-02T06:00:00Z"
                )
            ]
            history = MockFixtures.sampleHistory
            pendingSelection = PendingLocationSelection(
                name: "北京市朝阳区建国门外大街甲1号国贸大厦A座东门主入口待确认选点超长名称验证",
                displayCoord: Coordinate(lat: 39.909604, lng: 116.458643),
                wgs84Coord: Coordinate(lat: 39.908212, lng: 116.452420),
                inputCRS: .mapkit,
                inChinaMainland: true,
                autoConverted: true
            )
            moveCamera(to: Coordinate(lat: 39.909604, lng: 116.458643), spanDelta: 0.04)

        case .searchExpanded:
            devices = [MockFixtures.simulatingDevice]
            selectedDeviceUDID = MockFixtures.simulatingDevice.udid
            favorites = MockFixtures.sampleFavorites
            history = MockFixtures.sampleHistory
            pendingSelection = MockFixtures.pendingSelectionDefault
            searchService.applyPreviewResults(query: "北京", results: MockFixtures.sampleSearchResults)
            if let loc = MockFixtures.simulatingDevice.currentLocation {
                moveCamera(to: loc.displayCoord, spanDelta: 0.04)
            }

        case .sessionError:
            devices = [MockFixtures.sessionErrorDevice]
            selectedDeviceUDID = MockFixtures.sessionErrorDevice.udid
            favorites = MockFixtures.sampleFavorites
            history = MockFixtures.sampleHistory
            pendingSelection = PendingLocationSelection(
                name: "北京 · 故宫博物院",
                displayCoord: Coordinate(lat: 39.916345, lng: 116.397155),
                wgs84Coord: Coordinate(lat: 39.914948, lng: 116.390913),
                inputCRS: .mapkit,
                inChinaMainland: true,
                autoConverted: true
            )
            moveCamera(to: Coordinate(lat: 39.916345, lng: 116.397155), spanDelta: 0.03)
        }
    }
}
