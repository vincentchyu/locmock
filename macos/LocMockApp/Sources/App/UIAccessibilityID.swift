import Foundation
import SwiftUI

/// 全局无障碍标识常量（Debug / Release 共用）
enum UIAccessibilityID {
    // 侧边栏与设备区
    static let sidebarRoot = "sidebar.root"
    static let devicePicker = "sidebar.devicePicker"
    static let deviceRefreshButton = "sidebar.deviceRefreshButton"
    static let deviceStatusBadge = "sidebar.deviceStatusBadge"
    static let healthPanel = "sidebar.healthPanel"
    static func healthStepRow(_ key: String) -> String { "sidebar.healthStep.\(key)" }
    static let prepareDeviceButton = "sidebar.prepareDeviceButton"
    static let authorizeTunnelButton = "sidebar.authorizeTunnelButton"
    static let retryTunnelButton = "sidebar.retryTunnelButton"
    static let stopTunnelButton = "sidebar.stopTunnelButton"
    static let simulationCapsule = "sidebar.simulationCapsule"
    static let savedTabPicker = "sidebar.savedTabPicker"
    static let saveCurrentPointButton = "sidebar.saveCurrentPointButton"
    static let clearHistoryButton = "sidebar.clearHistoryButton"
    static let savedList = "sidebar.savedList"

    // 地图画布与悬浮控制条
    static let mapCanvas = "map.canvas"
    static let mapStylePicker = "map.stylePicker"
    static let autoConvertToggle = "map.autoConvertToggle"
    static let searchBar = "map.searchBar"
    static let searchField = "map.searchField"
    static let searchCoordButton = "map.searchCoordButton"
    static let searchResultsList = "map.searchResultsList"

    // 底部悬浮 HUD
    static let locationHUD = "hud.container"
    static let hudTitle = "hud.title"
    static let hudMapKitCoord = "hud.mapkitCoord"
    static let hudWGS84Coord = "hud.wgs84Coord"
    static let hudSimulateButton = "hud.simulateButton"
    static let hudResetButton = "hud.resetButton"
    static let hudFavoriteButton = "hud.favoriteButton"

    // 弹窗
    static let coordSheet = "sheet.coordInput"
    static let coordSheetConfirm = "sheet.coordInput.confirm"
    static let favoriteNoteSheet = "sheet.favoriteNote"
}

/// 启动模式与 UI 预览配置
struct LaunchConfiguration: Equatable, Sendable {
    enum Mode: Equatable, Sendable {
        /// 连接真实 Sidecar（默认）
        case live
        /// 启动 Sidecar 并传入 --mock
        case sidecarMock
        /// 纯离屏静态 Mock 状态，不启动子进程
        case uiPreviewMock
    }

    let mode: Mode
    let fixtureKind: UIFixtureKind
    let preferredColorScheme: ColorScheme?
    let dynamicTypeSize: DynamicTypeSize?
    let isRunningTests: Bool

    static let current: LaunchConfiguration = parse(
        arguments: ProcessInfo.processInfo.arguments,
        environment: ProcessInfo.processInfo.environment
    )

    static func parse(
        arguments: [String],
        environment: [String: String] = [:]
    ) -> LaunchConfiguration {
        let isRunningTests = environment["XCTestConfigurationFilePath"] != nil
            || NSClassFromString("XCTestCase") != nil

        let mode: Mode
        if arguments.contains("--ui-preview-mock") {
            mode = .uiPreviewMock
        } else if arguments.contains("--mock") {
            mode = .sidecarMock
        } else {
            #if DEBUG
            if arguments.contains("-ui-mock") {
                mode = .uiPreviewMock
            } else {
                mode = .live
            }
            #else
            mode = .live
            #endif
        }

        var fixtureKind: UIFixtureKind = .simulating
        var preferredColorScheme: ColorScheme?
        var dynamicTypeSize: DynamicTypeSize?

        #if DEBUG
        if let raw = argumentValue(after: "-ui-fixture", in: arguments),
           let parsed = UIFixtureKind(rawValue: raw) {
            fixtureKind = parsed
        }
        switch argumentValue(after: "-ui-appearance", in: arguments)?.lowercased() {
        case "light":
            preferredColorScheme = .light
        case "dark":
            preferredColorScheme = .dark
        default:
            preferredColorScheme = nil
        }
        switch argumentValue(after: "-ui-dynamic-type", in: arguments)?.lowercased() {
        case "large":
            dynamicTypeSize = .large
        case "xxlarge":
            dynamicTypeSize = .xxLarge
        case "accessibility3":
            dynamicTypeSize = .accessibility3
        default:
            dynamicTypeSize = nil
        }
        #endif

        return LaunchConfiguration(
            mode: mode,
            fixtureKind: fixtureKind,
            preferredColorScheme: preferredColorScheme,
            dynamicTypeSize: dynamicTypeSize,
            isRunningTests: isRunningTests
        )
    }

    private static func argumentValue(after flag: String, in arguments: [String]) -> String? {
        guard let idx = arguments.firstIndex(of: flag), idx + 1 < arguments.count else {
            return nil
        }
        return arguments[idx + 1]
    }
}

enum UIFixtureKind: String, Sendable {
    case simulating
    case needsPrepare
    case ios173NeedsTunnel
    case empty
    case longText
    case searchExpanded
    case sessionError
}
