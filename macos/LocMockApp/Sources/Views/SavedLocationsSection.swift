import SwiftUI

/// 左侧栏下半部：收藏夹与历史记录分段列表
struct SavedLocationsSection: View {
    @Bindable var store: AppStore

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Picker("列表切换", selection: $store.savedTab) {
                    ForEach(SavedSectionTab.allCases) { tab in
                        Text(tab.title).tag(tab)
                    }
                }
                .labelsHidden()
                .pickerStyle(.segmented)
                .accessibilityIdentifier(UIAccessibilityID.savedTabPicker)

                if store.savedTab == .favorites {
                    Button {
                        store.openSaveFavoriteSheet(editing: nil)
                    } label: {
                        Image(systemName: "star.circle")
                            .font(.system(size: 13))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(store.pendingSelection == nil && store.activeDevice?.currentLocation == nil)
                    .help("收藏当前选点或模拟位置")
                    .accessibilityIdentifier(UIAccessibilityID.saveCurrentPointButton)
                } else {
                    Button {
                        Task { await store.clearHistory() }
                    } label: {
                        Image(systemName: "trash")
                            .font(.system(size: 12))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(store.history.isEmpty)
                    .help("清空历史记录")
                    .accessibilityIdentifier(UIAccessibilityID.clearHistoryButton)
                }
            }

            Group {
                if store.savedTab == .favorites {
                    favoritesList
                } else {
                    historyList
                }
            }
            .accessibilityIdentifier(UIAccessibilityID.savedList)
        }
    }

    @ViewBuilder
    private var favoritesList: some View {
        if store.favorites.isEmpty {
            emptyStateCard(
                icon: "star.slash",
                title: "暂无收藏点位",
                subtitle: "在右侧地图点选位置后点击「收藏」，即可保存常用位置并附带备注。"
            )
        } else {
            VStack(spacing: 8) {
                ForEach(store.favorites) { fav in
                    favoriteRow(fav)
                }
            }
        }
    }

    private func favoriteRow(_ fav: Favorite) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 6) {
                Image(systemName: "star.fill")
                    .font(.caption)
                    .foregroundStyle(.orange)
                    .padding(.top, 2)

                VStack(alignment: .leading, spacing: 3) {
                    Text(fav.name)
                        .font(.system(size: 12.5, weight: .semibold))
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)

                    if !fav.note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                        Text(fav.note)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }

                    Text("MapKit: \(fav.displayCoord.formattedText)")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundStyle(.tertiary)
                }

                Spacer(minLength: 4)
            }

            HStack(spacing: 6) {
                Button {
                    Task { await store.focusFavorite(fav, simulateImmediately: false) }
                } label: {
                    Label("定位", systemImage: "scope")
                        .font(.caption2)
                }
                .buttonStyle(.bordered)
                .controlSize(.mini)

                Button {
                    Task { await store.focusFavorite(fav, simulateImmediately: true) }
                } label: {
                    Label("一键模拟", systemImage: "location.fill")
                        .font(.caption2)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.mini)
                .disabled(store.activeDevice?.ready != true)

                Spacer()

                Button {
                    store.openSaveFavoriteSheet(editing: fav)
                } label: {
                    Image(systemName: "pencil")
                        .font(.caption2)
                }
                .buttonStyle(.borderless)
                .help("编辑备注")

                Button(role: .destructive) {
                    Task { await store.deleteFavorite(fav) }
                } label: {
                    Image(systemName: "trash")
                        .font(.caption2)
                }
                .buttonStyle(.borderless)
                .help("删除收藏")
            }
        }
        .padding(10)
        .background(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.08), lineWidth: 1)
        )
    }

    @ViewBuilder
    private var historyList: some View {
        if store.history.isEmpty {
            emptyStateCard(
                icon: "clock.arrow.circlepath",
                title: "暂无模拟历史",
                subtitle: "每次成功下发定位后会自动记录在此（最多保留最近 100 条）。"
            )
        } else {
            VStack(spacing: 8) {
                ForEach(store.history) { item in
                    historyRow(item)
                }
            }
        }
    }

    private func historyRow(_ item: HistoryItem) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 6) {
                Image(systemName: "clock.fill")
                    .font(.caption)
                    .foregroundStyle(.blue)
                    .padding(.top, 2)

                VStack(alignment: .leading, spacing: 2) {
                    Text(item.name)
                        .font(.system(size: 12.5, weight: .semibold))
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)

                    Text("\(item.deviceName) · \(ISO8601DateParsing.formatRelativeOrTime(item.usedAt))")
                        .font(.caption2)
                        .foregroundStyle(.secondary)

                    Text("WGS-84: \(item.wgs84Coord.formattedText)")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundStyle(.tertiary)
                }

                Spacer(minLength: 4)
            }

            HStack(spacing: 6) {
                Button {
                    Task { await store.focusHistory(item, simulateImmediately: false) }
                } label: {
                    Label("聚焦", systemImage: "scope")
                        .font(.caption2)
                }
                .buttonStyle(.bordered)
                .controlSize(.mini)

                Button {
                    Task { await store.focusHistory(item, simulateImmediately: true) }
                } label: {
                    Label("再次模拟", systemImage: "location.fill")
                        .font(.caption2)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.mini)
                .disabled(store.activeDevice?.ready != true)

                Spacer()
            }
        }
        .padding(10)
        .background(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.08), lineWidth: 1)
        )
    }

    private func emptyStateCard(icon: String, title: String, subtitle: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: icon)
                    .foregroundStyle(.secondary)
                Text(title)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
            }
            Text(subtitle)
                .font(.caption2)
                .foregroundStyle(.tertiary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor).opacity(0.6))
        )
    }
}

/// 新增 / 编辑收藏备注弹窗
struct SaveFavoriteSheet: View {
    @Bindable var store: AppStore
    @Environment(\.dismiss) private var dismiss

    @State private var name: String = ""
    @State private var note: String = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(store.editingFavorite == nil ? "添加到收藏夹" : "编辑收藏备注")
                .font(.headline)

            VStack(alignment: .leading, spacing: 6) {
                Text("位置名称")
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
                TextField("例如：北京 · 天安门广场", text: $name)
                    .textFieldStyle(.roundedBorder)
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("备注说明")
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
                TextField("可选：记录测试场景或门牌参照物", text: $note, axis: .vertical)
                    .lineLimit(2...4)
                    .textFieldStyle(.roundedBorder)
            }

            HStack {
                Spacer()
                Button("取消") {
                    store.editingFavorite = nil
                    dismiss()
                }
                .keyboardShortcut(.cancelAction)

                Button("保存") {
                    Task {
                        await store.saveFavorite(name: name, note: note)
                    }
                }
                .buttonStyle(.borderedProminent)
                .disabled(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 380)
        .onAppear {
            if let editing = store.editingFavorite {
                name = editing.name
                note = editing.note
            } else if let pending = store.pendingSelection {
                name = pending.name
                note = ""
            } else if let current = store.activeDevice?.currentLocation {
                name = current.name
                note = ""
            }
        }
        .accessibilityIdentifier(UIAccessibilityID.favoriteNoteSheet)
    }
}
