import XCTest
@testable import LocMockApp

@MainActor
final class AppStoreTests: XCTestCase {
    private func makePreviewStore(fixture: UIFixtureKind) -> AppStore {
        let config = LaunchConfiguration(
            mode: .uiPreviewMock,
            fixtureKind: fixture,
            preferredColorScheme: nil,
            dynamicTypeSize: nil,
            isRunningTests: true
        )
        return AppStore(launchConfig: config)
    }

    func testSimulatePendingLocationClearsPendingSelection() async {
        let store = makePreviewStore(fixture: .simulating)
        let pendingName = MockFixtures.pendingSelectionDefault.name
        XCTAssertNotNil(store.pendingSelection)
        XCTAssertEqual(store.pendingSelection?.name, pendingName)

        await store.simulatePendingLocation()

        XCTAssertNil(store.pendingSelection)
        XCTAssertEqual(store.activeDevice?.simulating, true)
        XCTAssertEqual(store.activeDevice?.currentLocation?.name, pendingName)
        XCTAssertEqual(store.history.first?.name, pendingName)
        XCTAssertNil(store.lastErrorMessage)
    }

    func testFocusFavoriteAndHistorySimulateImmediatelyClearPendingSelection() async throws {
        let store = makePreviewStore(fixture: .simulating)

        let favorite = try XCTUnwrap(MockFixtures.sampleFavorites.last)
        await store.focusFavorite(favorite, simulateImmediately: true)
        XCTAssertNil(store.pendingSelection)
        XCTAssertEqual(store.activeDevice?.simulating, true)
        XCTAssertEqual(store.activeDevice?.currentLocation?.name, favorite.name)

        let historyItem = try XCTUnwrap(MockFixtures.sampleHistory.first)
        await store.focusHistory(historyItem, simulateImmediately: true)
        XCTAssertNil(store.pendingSelection)
        XCTAssertEqual(store.activeDevice?.simulating, true)
        XCTAssertEqual(store.activeDevice?.currentLocation?.name, historyItem.name)
    }

    func testSimulatePendingLocationKeepsPendingWhenDeviceNotReady() async {
        let store = makePreviewStore(fixture: .needsPrepare)
        let expectedPending = store.pendingSelection
        XCTAssertNotNil(expectedPending)

        await store.simulatePendingLocation()

        XCTAssertEqual(store.pendingSelection, expectedPending)
        XCTAssertEqual(store.activeDevice?.simulating, false)
        XCTAssertNotNil(store.lastErrorMessage)
    }

    func testPrivilegedTunnelStatusParsingAndDeviceMatching() throws {
        let healthWithUDIDs = Data("""
        {"status":"ok","pid":123,"pausedRemoted":true,"activeTunnelCount":1,"activeUdids":["UDID-173"],"lastError":""}
        """.utf8)
        let parsed = PrivilegedTunnelManager.parseStatus(healthData: healthWithUDIDs)
        XCTAssertTrue(parsed.isAgentRunning)
        XCTAssertEqual(parsed.activeUDIDs, ["UDID-173"])
        XCTAssertNil(parsed.lastError)
        XCTAssertTrue(parsed.isDeviceConnected(udid: "UDID-173"))
        XCTAssertFalse(parsed.isDeviceConnected(udid: "OTHER-UDID"))

        // 兼容旧版 /health 无 activeUdids 时回退 /tunnels
        let legacyHealth = Data("""
        {"status":"ok","pid":123,"pausedRemoted":true}
        """.utf8)
        let fallbackTunnels = Data("""
        [{"address":"fd00::1","rsdPort":61000,"udid":"UDID-LEGACY"}]
        """.utf8)
        let fallbackParsed = PrivilegedTunnelManager.parseStatus(
            healthData: legacyHealth,
            fallbackTunnelsData: fallbackTunnels
        )
        XCTAssertTrue(fallbackParsed.isAgentRunning)
        XCTAssertTrue(fallbackParsed.isDeviceConnected(udid: "UDID-LEGACY"))

        let pendingHealth = Data("""
        {"status":"ok","pid":123,"pausedRemoted":true,"activeTunnelCount":0,"activeUdids":[],"lastError":"stream 0 canceled"}
        """.utf8)
        let pendingParsed = PrivilegedTunnelManager.parseStatus(healthData: pendingHealth)
        XCTAssertTrue(pendingParsed.isAgentRunning)
        XCTAssertFalse(pendingParsed.isDeviceConnected(udid: "UDID-173"))
        XCTAssertEqual(pendingParsed.lastError, "stream 0 canceled")
    }

    func testAppStoreRetryAndStopLegacy17TunnelInPreviewMock() async {
        let store = makePreviewStore(fixture: .ios173NeedsTunnel)
        XCTAssertFalse(store.isPrivilegedTunnelRunning)
        XCTAssertFalse(store.isPrivilegedTunnelDeviceConnected)

        await store.retryLegacy17Tunnel()
        XCTAssertTrue(store.isPrivilegedTunnelRunning)
        XCTAssertTrue(store.isPrivilegedTunnelDeviceConnected)
        XCTAssertEqual(store.activeDevice?.ready, true)

        await store.stopLegacy17Tunnel()
        XCTAssertFalse(store.isPrivilegedTunnelRunning)
        XCTAssertFalse(store.isPrivilegedTunnelDeviceConnected)
    }
}
