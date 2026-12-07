import SwiftUI
import XCTest
@testable import LocMockApp

@MainActor
final class MainViewSnapshotTests: XCTestCase {
    override class func setUp() {
        super.setUp()
        MainActor.assumeIsolated {
            MacSnapshotRenderer.cleanOutputDirectory()
        }
    }

    func testRenderMainWorkspaceVariants() throws {
        let variants: [(name: String, fixture: UIFixtureKind, size: CGSize, appearance: SnapshotAppearance)] = [
            ("locmock_main_simulating_light.png", .simulating, CGSize(width: 1220, height: 780), .light),
            ("locmock_main_simulating_dark.png", .simulating, CGSize(width: 1220, height: 780), .dark),
            ("locmock_search_expanded_light.png", .searchExpanded, CGSize(width: 1220, height: 780), .light),
            ("locmock_search_expanded_compact.png", .searchExpanded, CGSize(width: 960, height: 620), .light),
            ("locmock_ios173_tunnel_light.png", .ios173NeedsTunnel, CGSize(width: 1220, height: 780), .light),
            ("locmock_session_error_light.png", .sessionError, CGSize(width: 1220, height: 780), .light),
            ("locmock_needs_prepare_light.png", .needsPrepare, CGSize(width: 1220, height: 780), .light),
            ("locmock_longtext_compact.png", .longText, CGSize(width: 960, height: 620), .light),
            ("locmock_empty_light.png", .empty, CGSize(width: 1220, height: 780), .light)
        ]

        for item in variants {
            let config = LaunchConfiguration(
                mode: .uiPreviewMock,
                fixtureKind: item.fixture,
                preferredColorScheme: item.appearance.colorScheme,
                dynamicTypeSize: nil,
                isRunningTests: true
            )
            let store = AppStore(launchConfig: config)
            let url = try MacSnapshotRenderer.render(
                ContentView(store: store),
                named: item.name,
                size: item.size,
                appearance: item.appearance,
                settleInterval: 1.35
            )
            MacSnapshotRenderer.assertValidPNG(at: url)
        }
    }

    func testRenderAfterSimulateClearsPending() async throws {
        let variants: [(name: String, appearance: SnapshotAppearance)] = [
            ("locmock_after_simulate_light.png", .light),
            ("locmock_after_simulate_dark.png", .dark)
        ]

        for item in variants {
            let config = LaunchConfiguration(
                mode: .uiPreviewMock,
                fixtureKind: .simulating,
                preferredColorScheme: item.appearance.colorScheme,
                dynamicTypeSize: nil,
                isRunningTests: true
            )
            let store = AppStore(launchConfig: config)
            await store.simulatePendingLocation()

            XCTAssertNil(store.pendingSelection)
            XCTAssertEqual(store.activeDevice?.currentLocation?.name, MockFixtures.pendingSelectionDefault.name)

            let url = try MacSnapshotRenderer.render(
                ContentView(store: store),
                named: item.name,
                size: CGSize(width: 1220, height: 780),
                appearance: item.appearance,
                settleInterval: 1.35
            )
            MacSnapshotRenderer.assertValidPNG(at: url)
        }
    }

    func testRenderPrivilegedTunnelBannerStates() throws {
        let pendingConfig = LaunchConfiguration(
            mode: .uiPreviewMock,
            fixtureKind: .ios173NeedsTunnel,
            preferredColorScheme: .light,
            dynamicTypeSize: nil,
            isRunningTests: true
        )
        let pendingStore = AppStore(launchConfig: pendingConfig)
        pendingStore.isPrivilegedTunnelRunning = true
        pendingStore.isPrivilegedTunnelDeviceConnected = false

        let pendingURL = try MacSnapshotRenderer.render(
            ContentView(store: pendingStore),
            named: "locmock_ios173_tunnel_connecting_compact.png",
            size: CGSize(width: 960, height: 620),
            appearance: .light,
            settleInterval: 1.35
        )
        MacSnapshotRenderer.assertValidPNG(at: pendingURL)

        let readyStore = AppStore(launchConfig: pendingConfig)
        readyStore.isPrivilegedTunnelRunning = true
        readyStore.isPrivilegedTunnelDeviceConnected = true

        let readyURL = try MacSnapshotRenderer.render(
            ContentView(store: readyStore),
            named: "locmock_ios173_tunnel_connected_light.png",
            size: CGSize(width: 1220, height: 780),
            appearance: .light,
            settleInterval: 1.35
        )
        MacSnapshotRenderer.assertValidPNG(at: readyURL)
    }
}
