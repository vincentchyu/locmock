import SwiftUI

/// 底部悬浮 HUD：展示当前选点/模拟点详情、MapKit 与实际下发 WGS-84 坐标、模拟与还原操作
struct LocationHUDView: View {
    @Bindable var store: AppStore

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let pending = store.pendingSelection {
                pendingContent(pending)
            } else if let device = store.activeDevice, device.simulating, let current = device.currentLocation {
                activeSimulatedContent(current)
            } else {
                emptyHintContent
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .frame(maxWidth: 660)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.14), lineWidth: 1)
        )
        .shadow(color: Color.black.opacity(0.16), radius: 14, x: 0, y: 6)
        .accessibilityIdentifier(UIAccessibilityID.locationHUD)
    }

    private func pendingContent(_ pending: PendingLocationSelection) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .center, spacing: 8) {
                Circle()
                    .fill(Color.orange)
                    .frame(width: 9, height: 9)

                Text("待确认选点")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.orange)

                Text(pending.name)
                    .font(.system(size: 13.5, weight: .semibold))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .accessibilityIdentifier(UIAccessibilityID.hudTitle)

                Spacer(minLength: 6)

                conversionBadge(
                    inChina: pending.inChinaMainland,
                    autoConverted: pending.autoConverted
                )
            }

            HStack(spacing: 14) {
                coordinatePill(
                    label: "MapKit 视图坐标",
                    coord: pending.displayCoord,
                    tint: .secondary
                )
                .accessibilityIdentifier(UIAccessibilityID.hudMapKitCoord)

                coordinatePill(
                    label: "下发 WGS-84 坐标",
                    coord: pending.wgs84Coord,
                    tint: .blue
                )
                .accessibilityIdentifier(UIAccessibilityID.hudWGS84Coord)

                Spacer(minLength: 4)
            }

            HStack(spacing: 8) {
                Button {
                    store.openSaveFavoriteSheet(editing: nil)
                } label: {
                    Label("收藏", systemImage: "star")
                }
                .buttonStyle(.bordered)
                .controlSize(.regular)
                .accessibilityIdentifier(UIAccessibilityID.hudFavoriteButton)

                Spacer()

                if store.activeDevice?.simulating == true {
                    Button {
                        Task { await store.resetSelectedDeviceLocation() }
                    } label: {
                        Label("还原真实定位 (⌘⇧R)", systemImage: "location.slash")
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.regular)
                    .disabled(store.isUpdatingLocation)
                    .accessibilityIdentifier(UIAccessibilityID.hudResetButton)
                }

                Button {
                    Task { await store.simulatePendingLocation() }
                } label: {
                    HStack(spacing: 6) {
                        if store.isUpdatingLocation {
                            ProgressView()
                                .controlSize(.small)
                        } else {
                            Image(systemName: "location.fill")
                        }
                        Text("模拟此位置 (⌘↩)")
                    }
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(store.canSimulatePending ? Color.white : Color.secondary)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 7)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(store.canSimulatePending ? Color.accentColor : Color.primary.opacity(0.08))
                    )
                }
                .buttonStyle(.plain)
                .disabled(!store.canSimulatePending)
                .help(store.activeDevice?.ready == true ? "下发虚拟定位到所选设备" : "请先在左侧栏完成设备一键准备")
                .accessibilityIdentifier(UIAccessibilityID.hudSimulateButton)
            }
        }
    }

    private func activeSimulatedContent(_ current: SimulatedLocation) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .center, spacing: 8) {
                Circle()
                    .fill(Color.blue)
                    .frame(width: 9, height: 9)

                Text("当前模拟中")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.blue)

                Text(current.name)
                    .font(.system(size: 13.5, weight: .semibold))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .accessibilityIdentifier(UIAccessibilityID.hudTitle)

                Spacer(minLength: 6)

                conversionBadge(
                    inChina: PreviewCoordConverter.isInChinaMainland(
                        lat: current.displayCoord.lat,
                        lng: current.displayCoord.lng
                    ),
                    autoConverted: current.autoConverted
                )
            }

            HStack(spacing: 14) {
                coordinatePill(
                    label: "MapKit 视图坐标",
                    coord: current.displayCoord,
                    tint: .secondary
                )
                .accessibilityIdentifier(UIAccessibilityID.hudMapKitCoord)

                coordinatePill(
                    label: "下发 WGS-84 坐标",
                    coord: current.wgs84Coord,
                    tint: .blue
                )
                .accessibilityIdentifier(UIAccessibilityID.hudWGS84Coord)

                Spacer(minLength: 4)
            }

            HStack(spacing: 8) {
                Button {
                    store.openSaveFavoriteSheet(editing: nil)
                } label: {
                    Label("收藏当前位置", systemImage: "star")
                }
                .buttonStyle(.bordered)
                .accessibilityIdentifier(UIAccessibilityID.hudFavoriteButton)

                Spacer()

                Button(role: .destructive) {
                    Task { await store.resetSelectedDeviceLocation() }
                } label: {
                    Label("还原真实定位 (⌘⇧R)", systemImage: "location.slash.fill")
                }
                .buttonStyle(.borderedProminent)
                .tint(.red)
                .disabled(!store.canResetLocation)
                .accessibilityIdentifier(UIAccessibilityID.hudResetButton)
            }
        }
    }

    private var emptyHintContent: some View {
        HStack(spacing: 10) {
            Image(systemName: "hand.tap.fill")
                .font(.title3)
                .foregroundStyle(Color.accentColor)

            VStack(alignment: .leading, spacing: 2) {
                Text("在地图上任意点击即可选择定位点")
                    .font(.system(size: 13, weight: .semibold))
                Text("也支持按 ⌘K 聚焦顶部搜索栏输入地名或直接粘贴经纬度。")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Spacer()
        }
    }

    private func coordinatePill(label: String, coord: Coordinate, tint: Color) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label)
                .font(.system(size: 10, weight: .medium))
                .foregroundStyle(.secondary)
            Text(coord.formattedText)
                .font(.system(size: 11.5, weight: .semibold, design: .monospaced))
                .foregroundStyle(tint == .secondary ? .primary : tint)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .fill(Color.primary.opacity(0.06))
        )
    }

    private func conversionBadge(inChina: Bool, autoConverted: Bool) -> some View {
        let text: String
        let color: Color
        if autoConverted {
            text = "GCJ-02 → WGS-84 已纠偏"
            color = .green
        } else if inChina {
            text = "未开启纠偏 (直通)"
            color = .orange
        } else {
            text = "海外 WGS-84 直通"
            color = .secondary
        }

        return Text(text)
            .font(.system(size: 10.5, weight: .semibold))
            .foregroundStyle(color)
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(Capsule().fill(color.opacity(0.14)))
    }
}
