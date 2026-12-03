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
}
