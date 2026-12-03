import SwiftUI

/// 手动输入经纬度并选择坐标系（WGS-84 / GCJ-02 / BD-09）弹窗
struct CoordinateInputSheet: View {
    @Bindable var store: AppStore
    @Environment(\.dismiss) private var dismiss

    @State private var nameText: String = ""
    @State private var latText: String = ""
    @State private var lngText: String = ""
    @State private var selectedCRS: CoordinateSystem = .wgs84
    @State private var validationError: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 8) {
                Image(systemName: "globe.asia.australia.fill")
                    .font(.title3)
                    .foregroundStyle(Color.accentColor)
                Text("精确坐标定位")
                    .font(.headline)
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("输入坐标系")
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
                Picker("输入坐标系", selection: $selectedCRS) {
                    ForEach(CoordinateSystem.manualSelectableCases) { crs in
                        Text(crs.displayName).tag(crs)
                    }
                }
                .labelsHidden()
                .pickerStyle(.menu)
            }

            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 6) {
                    Text("纬度 (Latitude)")
                        .font(.caption.weight(.medium))
                        .foregroundStyle(.secondary)
                    TextField("例如 39.904200", text: $latText)
                        .textFieldStyle(.roundedBorder)
                        .onChange(of: latText) { _, newValue in
                            if let parsed = CoordinateTextParser.parse(newValue) {
                                latText = String(format: "%.6f", parsed.coordinate.lat)
                                lngText = String(format: "%.6f", parsed.coordinate.lng)
                            }
                        }
                }

                VStack(alignment: .leading, spacing: 6) {
                    Text("经度 (Longitude)")
                        .font(.caption.weight(.medium))
                        .foregroundStyle(.secondary)
                    TextField("例如 116.407400", text: $lngText)
                        .textFieldStyle(.roundedBorder)
                }
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("地点名称（可选）")
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
                TextField("例如：自定义测试坐标点", text: $nameText)
                    .textFieldStyle(.roundedBorder)
            }

            Text(crsExplanation)
                .font(.caption2)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(Color.primary.opacity(0.05))
                )

            if let validationError {
                Text(validationError)
                    .font(.caption)
                    .foregroundStyle(.red)
            }

            HStack {
                Spacer()
                Button("取消") {
                    dismiss()
                }
                .keyboardShortcut(.cancelAction)

                Button("定位到此处") {
                    submit()
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .accessibilityIdentifier(UIAccessibilityID.coordSheetConfirm)
            }
        }
        .padding(20)
        .frame(width: 440)
        .onAppear {
            if let pending = store.pendingSelection {
                latText = String(format: "%.6f", pending.wgs84Coord.lat)
                lngText = String(format: "%.6f", pending.wgs84Coord.lng)
                nameText = pending.name
            } else if let device = store.activeDevice, device.simulating, let current = device.currentLocation {
                latText = String(format: "%.6f", current.wgs84Coord.lat)
                lngText = String(format: "%.6f", current.wgs84Coord.lng)
                nameText = current.name
            } else {
                latText = "39.904105"
                lngText = "116.391390"
            }
        }
        .accessibilityIdentifier(UIAccessibilityID.coordSheet)
    }

    private var crsExplanation: String {
        switch selectedCRS {
        case .wgs84:
            return "WGS-84 为 iOS 底层 GPS 硬件直通坐标系。若目标位于中国大陆且开启了「中国区自动纠偏」，地图将按 GCJ-02 偏移展示以对齐国内底图，实际下发手机仍保持精准 WGS-84。"
        case .gcj02:
            return "GCJ-02 适用于高德、腾讯或苹果国内地图拾取的坐标。系统将自动高精度反算为 WGS-84 后下发至 iPhone。"
        case .bd09:
            return "BD-09 适用于百度地图坐标拾取器复制的经纬度。系统会先转至 GCJ-02 再反解为 WGS-84 下发设备。"
        case .mapkit:
            return "直接使用当前 MapKit 地图视图坐标系。"
        }
    }

    private func submit() {
        validationError = nil
        let latStr = latText.trimmingCharacters(in: .whitespacesAndNewlines)
        let lngStr = lngText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let lat = Double(latStr), let lng = Double(lngStr) else {
            validationError = "请输入合法的十进制经纬度数字（也支持在纬度框直接粘贴 \"lat, lng\"）。"
            return
        }
        guard (-90.0...90.0).contains(lat), (-180.0...180.0).contains(lng) else {
            validationError = "经纬度超出合法范围：纬度需在 [-90, 90]，经度需在 [-180, 180]。"
            return
        }

        let displayName = nameText.trimmingCharacters(in: .whitespacesAndNewlines)
        let finalName = displayName.isEmpty ? "手动坐标 (\(selectedCRS.shortBadge))" : displayName

        Task {
            await store.selectCoordinate(
                Coordinate(lat: lat, lng: lng),
                name: finalName,
                crs: selectedCRS,
                moveCameraToSelection: true
            )
            dismiss()
        }
    }
}
