import SwiftUI

/// 左侧栏：设备选择、5步健康体检面板、当前模拟状态胶囊
struct DeviceHealthSection: View {
    @Bindable var store: AppStore

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            deviceSelectorHeader

            if let device = store.activeDevice {
                deviceSummaryCard(device)
                if store.isPrivilegedTunnelRunning {
                    privilegedTunnelBanner(device)
                }
                simulationStatusCapsule(device)
                healthChecklistCard(device)
            } else {
                emptyDeviceCard
            }
        }
    }

    private var deviceSelectorHeader: some View {
        HStack(spacing: 8) {
            Label("目标设备", systemImage: "iphone.gen3")
                .font(.headline)
                .foregroundStyle(.primary)

            Spacer()

            Button {
                Task { await store.refreshDevices() }
            } label: {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 12, weight: .medium))
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
            .help("刷新设备连接列表")
            .accessibilityIdentifier(UIAccessibilityID.deviceRefreshButton)
        }
    }

    @ViewBuilder
    private func deviceSummaryCard(_ device: DeviceInfo) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            if store.devices.count > 1 {
                Picker("选择设备", selection: Binding(
                    get: { store.selectedDeviceUDID ?? device.udid },
                    set: { store.selectedDeviceUDID = $0 }
                )) {
                    ForEach(store.devices) { item in
                        Text(item.name).tag(item.udid)
                    }
                }
                .labelsHidden()
                .pickerStyle(.menu)
                .accessibilityIdentifier(UIAccessibilityID.devicePicker)
            }

            HStack(alignment: .top, spacing: 10) {
                ZStack {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .fill(Color.accentColor.opacity(0.14))
                        .frame(width: 38, height: 38)
                    Image(systemName: "iphone")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(Color.accentColor)
                }

                VStack(alignment: .leading, spacing: 3) {
                    Text(device.name)
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)

                    Text(device.displayModelAndOS)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)

                    HStack(spacing: 8) {
                        Label("\(device.batteryLevel)%", systemImage: batteryIcon(for: device.batteryLevel))
                            .font(.caption2)
                            .foregroundStyle(.secondary)

                        Label(device.connectionType.uppercased(), systemImage: "cable.connector")
                            .font(.caption2)
                            .foregroundStyle(.secondary)

                        Spacer(minLength: 4)

                        statusPill(
                            text: device.ready ? "通道就绪" : "待准备",
                            color: device.ready ? .green : .orange
                        )
                        .accessibilityIdentifier(UIAccessibilityID.deviceStatusBadge)
                    }
                    .padding(.top, 2)
                }
            }
        }
        .padding(12)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.08), lineWidth: 1)
        )
    }

    private func simulationStatusCapsule(_ device: DeviceInfo) -> some View {
        let state = device.parsedSessionState
        let isHighlighted = device.simulating || state == .reconnecting || state == .error
        let tintColor: Color = switch state {
        case .active: .blue
        case .reconnecting: .orange
        case .error: .red
        case .idle: .secondary
        }

        return HStack(spacing: 8) {
            Circle()
                .fill(tintColor)
                .frame(width: 8, height: 8)

            Text(state.displayText)
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(isHighlighted ? tintColor : .secondary)
                .fixedSize(horizontal: true, vertical: false)
                .layoutPriority(1)

            Spacer(minLength: 4)

            if let loc = device.currentLocation {
                Text(loc.name)
                    .font(.caption2)
                    .foregroundStyle(state == .error ? tintColor.opacity(0.85) : .secondary)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(
            Capsule(style: .continuous)
                .fill(tintColor.opacity(isHighlighted ? 0.14 : 0.08))
        )
        .overlay(
            Capsule(style: .continuous)
                .strokeBorder(tintColor.opacity(isHighlighted ? 0.35 : 0.25), lineWidth: 1)
        )
        .accessibilityIdentifier(UIAccessibilityID.simulationCapsule)
    }

    private func healthChecklistCard(_ device: DeviceInfo) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("5 步设备健康体检")
                    .font(.subheadline.weight(.semibold))
                Spacer()
                let passedCount = device.healthSteps.filter { $0.parsedStatus == .passed }.count
                Text("\(passedCount)/\(max(device.healthSteps.count, 5))")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
            }

            VStack(alignment: .leading, spacing: 9) {
                ForEach(device.healthSteps) { step in
                    healthStepRow(step)
                        .accessibilityIdentifier(UIAccessibilityID.healthStepRow(step.key))
                }
            }

            if device.requiresPrivilegedTunnel && !device.ready && !store.isPrivilegedTunnelRunning {
                Button {
                    Task { await store.authorizeAndStartLegacy17Tunnel() }
                } label: {
                    HStack(spacing: 6) {
                        if store.isStartingPrivilegedTunnel {
                            ProgressView()
                                .controlSize(.small)
                            Text("正在授权开启内核隧道…")
                        } else {
                            Image(systemName: "lock.shield.fill")
                            Text("授权开启 iOS 17.0–17.3 隧道")
                        }
                    }
                    .font(.system(size: 12.5, weight: .semibold))
                    .foregroundStyle(.white)
                    .padding(.vertical, 8)
                    .frame(maxWidth: .infinity)
                    .background(
                        RoundedRectangle(cornerRadius: 8, style: .continuous)
                            .fill(store.isStartingPrivilegedTunnel ? Color.gray : Color.orange)
                    )
                }
                .buttonStyle(.plain)
                .disabled(store.isStartingPrivilegedTunnel || store.isPreparingDevice)
                .accessibilityIdentifier(UIAccessibilityID.authorizeTunnelButton)
            }

            Button {
                Task { await store.prepareSelectedDevice() }
            } label: {
                HStack(spacing: 6) {
                    if store.isPreparingDevice {
                        ProgressView()
                            .controlSize(.small)
                        Text("正在执行设备准备…")
                    } else {
                        Image(systemName: device.ready ? "checkmark.shield.fill" : "wrench.and.screwdriver.fill")
                        Text(device.ready ? "重新体检设备" : "一键准备设备")
                    }
                }
                .font(.system(size: 12.5, weight: .semibold))
                .foregroundStyle(.white)
                .padding(.vertical, 7)
                .frame(maxWidth: .infinity)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(store.isPreparingDevice ? Color.gray : (device.ready ? Color.green : Color.accentColor))
                )
            }
            .buttonStyle(.plain)
            .disabled(store.isPreparingDevice || store.isStartingPrivilegedTunnel)
            .accessibilityIdentifier(UIAccessibilityID.prepareDeviceButton)
        }
        .padding(12)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.08), lineWidth: 1)
        )
        .accessibilityIdentifier(UIAccessibilityID.healthPanel)
    }

    private func healthStepRow(_ step: HealthStep) -> some View {
        let status = step.parsedStatus
        return VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .center, spacing: 8) {
                stepIcon(for: status)
                    .frame(width: 16, height: 16)

                Text(step.displayTitle)
                    .font(.system(size: 12, weight: .medium))
                    .foregroundStyle(.primary)

                Spacer(minLength: 4)

                Text(stepStatusLabel(step))
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(stepStatusColor(status))
            }

            if status == .running || (step.progress > 0 && step.progress < 100) {
                ProgressView(value: Double(min(max(step.progress, 0), 100)), total: 100)
                    .progressViewStyle(.linear)
                    .tint(stepStatusColor(status))
            }

            if !step.message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                Text(step.message)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if !step.actionHint.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                HStack(alignment: .top, spacing: 6) {
                    Image(systemName: "lightbulb.fill")
                        .font(.caption2)
                        .foregroundStyle(.orange)
                        .padding(.top, 1)
                    Text(step.actionHint)
                        .font(.caption2)
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    RoundedRectangle(cornerRadius: 8, style: .continuous)
                        .fill(Color.orange.opacity(0.12))
                )
            }
        }
    }

    private func privilegedTunnelBanner(_ device: DeviceInfo) -> some View {
        let isConnected = store.isPrivilegedTunnelDeviceConnected || device.ready
        let accentColor: Color = isConnected ? .green : .orange
        let iconName = isConnected ? "shield.checkered" : "antenna.radiowaves.left.and.right"
        let title = isConnected
            ? "管理员内核隧道已就绪 (iOS 17.0–17.3)"
            : "内核隧道握手建连中 (iOS 17.0–17.3)"

        return HStack(spacing: 6) {
            Image(systemName: iconName)
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(accentColor)

            Text(title)
                .font(.caption.weight(.medium))
                .foregroundStyle(.primary)
                .lineLimit(1)
                .minimumScaleFactor(0.85)

            Spacer(minLength: 4)

            if !isConnected {
                Button("重试") {
                    Task { await store.retryLegacy17Tunnel() }
                }
                .buttonStyle(.bordered)
                .controlSize(.mini)
                .disabled(store.isPreparingDevice || store.isStartingPrivilegedTunnel)
                .accessibilityIdentifier(UIAccessibilityID.retryTunnelButton)
            }

            Button("停止") {
                Task { await store.stopLegacy17Tunnel() }
            }
            .buttonStyle(.bordered)
            .controlSize(.mini)
            .accessibilityIdentifier(UIAccessibilityID.stopTunnelButton)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .fill(accentColor.opacity(0.10))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .strokeBorder(accentColor.opacity(0.28), lineWidth: 1)
        )
    }

    private var emptyDeviceCard: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: "cable.connector.slash")
                    .font(.title3)
                    .foregroundStyle(.secondary)
                Text("未检测到 iOS 设备")
                    .font(.subheadline.weight(.semibold))
            }
            Text("请使用 USB 数据线将 iPhone 连接至本机，并在手机端点击「信任此电脑」，然后点击右上角刷新。")
                .font(.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(Color(nsColor: .controlBackgroundColor))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.08), lineWidth: 1)
        )
    }

    @ViewBuilder
    private func stepIcon(for status: HealthStepStatus) -> some View {
        switch status {
        case .passed:
            Image(systemName: "checkmark.circle.fill")
                .foregroundStyle(.green)
                .font(.system(size: 13))
        case .running:
            ProgressView()
                .controlSize(.mini)
        case .failed:
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(.red)
                .font(.system(size: 13))
        case .pending:
            Image(systemName: "circle.dotted")
                .foregroundStyle(.secondary)
                .font(.system(size: 13))
        }
    }

    private func stepStatusLabel(_ step: HealthStep) -> String {
        switch step.parsedStatus {
        case .passed: return "通过"
        case .running: return "\(step.progress)%"
        case .failed: return "未通过"
        case .pending: return "等待中"
        }
    }

    private func stepStatusColor(_ status: HealthStepStatus) -> Color {
        switch status {
        case .passed: return .green
        case .running: return .blue
        case .failed: return .red
        case .pending: return .secondary
        }
    }

    private func statusPill(text: String, color: Color) -> some View {
        Text(text)
            .font(.system(size: 10, weight: .semibold))
            .foregroundStyle(color)
            .padding(.horizontal, 7)
            .padding(.vertical, 2)
            .background(Capsule().fill(color.opacity(0.14)))
    }

    private func batteryIcon(for level: Int) -> String {
        switch level {
        case 76...100: return "battery.100"
        case 51...75: return "battery.75"
        case 26...50: return "battery.50"
        case 1...25: return "battery.25"
        default: return "battery.0"
        }
    }
}
