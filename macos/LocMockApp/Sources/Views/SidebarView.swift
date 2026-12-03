import SwiftUI

/// 左侧边栏（约 300-320pt）：连接状态、设备与体检、收藏夹与历史记录
struct SidebarView: View {
    @Bindable var store: AppStore

    var body: some View {
        VStack(spacing: 0) {
            sidecarHeaderBar

            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    DeviceHealthSection(store: store)
                    Divider()
                    SavedLocationsSection(store: store)
                }
                .padding(14)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .clipped()
        .background(Color(nsColor: .windowBackgroundColor))
        .navigationSplitViewColumnWidth(min: 290, ideal: 315, max: 360)
        .accessibilityIdentifier(UIAccessibilityID.sidebarRoot)
    }

    private var sidecarHeaderBar: some View {
        HStack(spacing: 8) {
            Image(systemName: store.isSidecarMock ? "ladybug.fill" : "antenna.radiowaves.left.and.right")
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(store.isSidecarMock ? .purple : .accentColor)

            VStack(alignment: .leading, spacing: 1) {
                Text("LocMock 虚拟定位")
                    .font(.system(size: 13, weight: .semibold))
                Text(store.sidecarStatusText)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }

            Spacer()

            if store.isBootingSidecar {
                ProgressView()
                    .controlSize(.small)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
    }
}
