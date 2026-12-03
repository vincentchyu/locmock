import AppKit
import SwiftUI

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    var onTerminate: (() -> Void)?

    func applicationWillTerminate(_ notification: Notification) {
        onTerminate?()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        true
    }
}

@main
struct LocMockApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var store: AppStore

    init() {
        let initialStore = AppStore(launchConfig: .current)
        _store = State(initialValue: initialStore)
    }

    var body: some Scene {
        WindowGroup("LocMock 虚拟定位") {
            rootView
                .frame(minWidth: 960, minHeight: 620)
                .onAppear {
                    appDelegate.onTerminate = { [store] in
                        store.shutdown()
                    }
                }
        }
        .defaultSize(width: 1220, height: 780)
        .commands {
            CommandMenu("定位控制") {
                Button("聚焦地点搜索") {
                    store.triggerSearchFocus()
                }
                .keyboardShortcut("k", modifiers: .command)

                Button("模拟此位置") {
                    Task { await store.simulatePendingLocation() }
                }
                .keyboardShortcut(.return, modifiers: .command)
                .disabled(!store.canSimulatePending)

                Button("还原真实定位") {
                    Task { await store.resetSelectedDeviceLocation() }
                }
                .keyboardShortcut("r", modifiers: [.command, .shift])
                .disabled(!store.canResetLocation)

                Divider()

                Button("输入经纬度坐标…") {
                    store.isCoordinateSheetPresented = true
                }
                .keyboardShortcut("l", modifiers: .command)
            }
        }
    }

    @ViewBuilder
    private var rootView: some View {
        #if DEBUG
        let config = store.launchConfig
        ContentView(store: store)
            .preferredColorScheme(config.preferredColorScheme)
            .modifier(OptionalDynamicTypeModifier(size: config.dynamicTypeSize))
        #else
        ContentView(store: store)
        #endif
    }
}

#if DEBUG
private struct OptionalDynamicTypeModifier: ViewModifier {
    let size: DynamicTypeSize?

    func body(content: Content) -> some View {
        if let size {
            content.dynamicTypeSize(size)
        } else {
            content
        }
    }
}
#endif
