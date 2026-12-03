import MapKit
import SwiftUI

/// 右侧全屏 MapKit 画布：点击选点、双标针（蓝脉冲模拟位置 + 橙待确认选点）、样式切换、纠偏开关、悬浮搜索栏与 HUD
struct MapCanvasView: View {
    @Bindable var store: AppStore

    var body: some View {
        mapContent
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .overlay(alignment: .top) {
                topOverlayControls
                    .padding(.horizontal, 16)
                    .padding(.top, 16)
            }
            .overlay(alignment: .bottom) {
                bottomOverlayHUD
                    .padding(.horizontal, 16)
                    .padding(.bottom, 16)
            }
            .clipped()
            .accessibilityIdentifier(UIAccessibilityID.mapCanvas)
    }

    private var mapContent: some View {
        MapReader { proxy in
            Map(position: $store.cameraPosition) {
                // 1. 蓝色脉冲定位圈与标针：当前设备正在模拟的位置
                if let device = store.activeDevice,
                   device.simulating,
                   let current = device.currentLocation {
                    MapCircle(center: current.displayCoord.clLocationCoordinate, radius: 120)
                        .foregroundStyle(Color.blue.opacity(0.16))
                        .stroke(Color.blue.opacity(0.65), lineWidth: 2)

                    MapCircle(center: current.displayCoord.clLocationCoordinate, radius: 24)
                        .foregroundStyle(Color.blue.opacity(0.9))
                        .stroke(Color.white, lineWidth: 2)

                    Marker("模拟中 · \(current.name)", systemImage: "iphone.radiowaves.left.and.right", coordinate: current.displayCoord.clLocationCoordinate)
                        .tint(.blue)
                }

                // 2. 橙色标针与高亮环：待确认选点
                if let pending = store.pendingSelection {
                    MapCircle(center: pending.displayCoord.clLocationCoordinate, radius: 55)
                        .foregroundStyle(Color.orange.opacity(0.22))
                        .stroke(Color.orange, lineWidth: 2)

                    Marker("待确认 · \(pending.name)", systemImage: "mappin", coordinate: pending.displayCoord.clLocationCoordinate)
                        .tint(.orange)
                }
            }
            .mapStyle(resolvedMapStyle)
            .mapControls {
                MapCompass()
                MapScaleView()
                MapZoomStepper()
            }
            .onTapGesture(coordinateSpace: .local) { screenPoint in
                guard let coord = proxy.convert(screenPoint, from: .local) else { return }
                let picked = Coordinate(lat: coord.latitude, lng: coord.longitude)
                Task {
                    await store.selectCoordinate(
                        picked,
                        name: "地图自选位置 (\(String(format: "%.4f, %.4f", picked.lat, picked.lng)))",
                        crs: .mapkit,
                        moveCameraToSelection: false
                    )
                }
            }
        }
    }

    private var topOverlayControls: some View {
        HStack(alignment: .top, spacing: 12) {
            SearchFloatingBar(store: store)
                .frame(maxWidth: 460)

            Spacer(minLength: 8)

            VStack(alignment: .trailing, spacing: 8) {
                Picker("地图样式", selection: $store.mapStyle) {
                    ForEach(MapStyleOption.allCases) { option in
                        Text(option.title).tag(option)
                    }
                }
                .labelsHidden()
                .pickerStyle(.segmented)
                .frame(width: 186)
                .padding(6)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(Color.primary.opacity(0.12), lineWidth: 1)
                )
                .shadow(color: Color.black.opacity(0.10), radius: 8, x: 0, y: 3)
                .accessibilityIdentifier(UIAccessibilityID.mapStylePicker)

                Toggle(isOn: Binding(
                    get: { store.autoConvertCN },
                    set: { newValue in
                        Task { await store.setAutoConvertCN(newValue) }
                    }
                )) {
                    HStack(spacing: 5) {
                        Circle()
                            .fill(store.autoConvertCN ? Color.green : Color.secondary.opacity(0.4))
                            .frame(width: 7, height: 7)
                        Text("中国区自动纠偏")
                            .font(.system(size: 11.5, weight: .medium))
                    }
                }
                .toggleStyle(.switch)
                .controlSize(.small)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(Color.primary.opacity(0.12), lineWidth: 1)
                )
                .shadow(color: Color.black.opacity(0.10), radius: 8, x: 0, y: 3)
                .help("开启后，在中国大陆范围内自动在 MapKit (GCJ-02) 与 iPhone GPS (WGS-84) 之间高精度换算")
                .accessibilityIdentifier(UIAccessibilityID.autoConvertToggle)
            }
        }
    }

    private var bottomOverlayHUD: some View {
        VStack(spacing: 8) {
            if let toast = store.toastMessage {
                Text(toast)
                    .font(.system(size: 12, weight: .medium))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 7)
                    .background(Capsule().fill(Color.black.opacity(0.78)))
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }

            LocationHUDView(store: store)
        }
        .animation(.easeInOut(duration: 0.2), value: store.toastMessage)
    }

    private var resolvedMapStyle: MapStyle {
        switch store.mapStyle {
        case .standard:
            return .standard(elevation: .realistic)
        case .hybrid:
            return .hybrid(elevation: .realistic)
        case .satellite:
            return .imagery(elevation: .realistic)
        }
    }
}
