import SwiftUI

/// 主应用双栏根视图（NavigationSplitView）
struct ContentView: View {
    @Bindable var store: AppStore

    var body: some View {
        NavigationSplitView {
            SidebarView(store: store)
        } detail: {
            MapCanvasView(store: store)
        }
        .navigationSplitViewStyle(.balanced)
        .sheet(isPresented: $store.isCoordinateSheetPresented) {
            CoordinateInputSheet(store: store)
        }
        .sheet(isPresented: $store.isSaveFavoriteSheetPresented) {
            SaveFavoriteSheet(store: store)
        }
        .alert(
            "操作提示",
            isPresented: Binding(
                get: { store.lastErrorMessage != nil },
                set: { if !$0 { store.lastErrorMessage = nil } }
            )
        ) {
            Button("确定", role: .cancel) {
                store.lastErrorMessage = nil
            }
        } message: {
            Text(store.lastErrorMessage ?? "")
        }
        .task {
            await store.bootstrapIfNeeded()
        }
    }
}
