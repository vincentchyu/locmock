import Foundation

enum PrivilegedTunnelError: LocalizedError, Sendable {
    case binaryNotFound(searchedPaths: [String])
    case userCanceled
    case launchFailed(String)
    case timedOut

    var errorDescription: String? {
        switch self {
        case .binaryNotFound(let paths):
            return "未找到内置 locmock 工具，无法启动 iOS 17.0–17.3 隧道。\n已检查路径：\n\(paths.joined(separator: "\n"))"
        case .userCanceled:
            return "已取消系统管理员授权"
        case .launchFailed(let detail):
            return "启动 iOS 17.0–17.3 内核隧道失败：\(detail)"
        case .timedOut:
            return "管理员隧道进程未能在预期时间内就绪，请查看 /tmp/locmock-tunnel.log 或确认设备已解锁。"
        }
    }
}

struct PrivilegedTunnelStatus: Sendable, Equatable {
    let isAgentRunning: Bool
    let activeUDIDs: [String]
    let lastError: String?

    static let stopped = PrivilegedTunnelStatus(
        isAgentRunning: false,
        activeUDIDs: [],
        lastError: nil
    )

    func isDeviceConnected(udid: String?) -> Bool {
        let trimmed = udid?.trimmingCharacters(in: .whitespacesAndNewlines)
        if let trimmed, !trimmed.isEmpty {
            return activeUDIDs.contains(trimmed)
        }
        return !activeUDIDs.isEmpty
    }
}

private struct TunnelAgentHealthPayload: Decodable {
    let status: String?
    let activeUdids: [String]?
    let lastError: String?
}

private struct TunnelAgentEntryPayload: Decodable {
    let udid: String?
}

/// 管理面向 iOS 17.0–17.3 设备的管理员内核级隧道代理（通过系统授权弹窗拉起 `locmock tunnel`）
@MainActor
final class PrivilegedTunnelManager {
    private let agentPort: Int
    private let session: URLSession
    private(set) var launchedByApp: Bool = false

    init(agentPort: Int = 60105) {
        self.agentPort = agentPort
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 0.8
        cfg.timeoutIntervalForResource = 1.5
        self.session = URLSession(configuration: cfg)
    }

    /// 按优先级定位内置 `locmock` 二进制路径
    static func resolveLocMockBinaryURL(
        environment: [String: String] = ProcessInfo.processInfo.environment,
        bundle: Bundle = .main,
        currentDirectoryPath: String = FileManager.default.currentDirectoryPath
    ) -> (url: URL?, searched: [String]) {
        var candidates: [URL] = []
        let fm = FileManager.default

        if let envPath = environment["LOCMOCK_PATH"]?.trimmingCharacters(in: .whitespacesAndNewlines),
           !envPath.isEmpty {
            candidates.append(URL(fileURLWithPath: envPath))
        }

        let helpersURL = bundle.bundleURL
            .appendingPathComponent("Contents", isDirectory: true)
            .appendingPathComponent("Helpers", isDirectory: true)
            .appendingPathComponent("locmock")
        candidates.append(helpersURL)

        if let resURL = bundle.resourceURL?.appendingPathComponent("locmock") {
            candidates.append(resURL)
        }

        var cursor = URL(fileURLWithPath: currentDirectoryPath, isDirectory: true)
        for _ in 0..<8 {
            candidates.append(
                cursor.appendingPathComponent("build", isDirectory: true)
                    .appendingPathComponent("locmock")
            )
            let parent = cursor.deletingLastPathComponent()
            if parent.path == cursor.path { break }
            cursor = parent
        }

        var sourceCursor = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        for _ in 0..<6 {
            candidates.append(
                sourceCursor.appendingPathComponent("build", isDirectory: true)
                    .appendingPathComponent("locmock")
            )
            let parent = sourceCursor.deletingLastPathComponent()
            if parent.path == sourceCursor.path { break }
            sourceCursor = parent
        }

        var seen = Set<String>()
        var searchedPaths: [String] = []
        for candidate in candidates {
            let stdPath = candidate.standardizedFileURL.path
            guard seen.insert(stdPath).inserted else { continue }
            searchedPaths.append(stdPath)
            if fm.isExecutableFile(atPath: stdPath) {
                return (URL(fileURLWithPath: stdPath), searchedPaths)
            }
        }
        return (nil, searchedPaths)
    }

    static func parseStatus(healthData: Data, fallbackTunnelsData: Data? = nil) -> PrivilegedTunnelStatus {
        let health = try? JSONDecoder().decode(TunnelAgentHealthPayload.self, from: healthData)
        let trimmedErr = health?.lastError?.trimmingCharacters(in: .whitespacesAndNewlines)
        let normalizedErr = (trimmedErr?.isEmpty == false) ? trimmedErr : nil

        if let udids = health?.activeUdids {
            return PrivilegedTunnelStatus(
                isAgentRunning: true,
                activeUDIDs: udids.filter { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty },
                lastError: normalizedErr
            )
        }

        if let fallbackTunnelsData,
           let entries = try? JSONDecoder().decode([TunnelAgentEntryPayload].self, from: fallbackTunnelsData) {
            let udids = entries.compactMap { entry -> String? in
                let trimmed = entry.udid?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                return trimmed.isEmpty ? nil : trimmed
            }
            return PrivilegedTunnelStatus(
                isAgentRunning: true,
                activeUDIDs: udids,
                lastError: normalizedErr
            )
        }

        return PrivilegedTunnelStatus(
            isAgentRunning: true,
            activeUDIDs: [],
            lastError: normalizedErr
        )
    }

    func fetchStatus(for udid: String? = nil) async -> PrivilegedTunnelStatus {
        guard let healthURL = URL(string: "http://127.0.0.1:\(agentPort)/health") else {
            return .stopped
        }
        var healthReq = URLRequest(url: healthURL)
        healthReq.httpMethod = "GET"

        let healthData: Data
        do {
            let (data, resp) = try await session.data(for: healthReq)
            guard (resp as? HTTPURLResponse)?.statusCode == 200 else {
                return .stopped
            }
            healthData = data
        } catch {
            return .stopped
        }

        let health = try? JSONDecoder().decode(TunnelAgentHealthPayload.self, from: healthData)
        var fallbackData: Data?
        if health?.activeUdids == nil,
           let tunnelsURL = URL(string: "http://127.0.0.1:\(agentPort)/tunnels") {
            var tunnelsReq = URLRequest(url: tunnelsURL)
            tunnelsReq.httpMethod = "GET"
            if let (data, resp) = try? await session.data(for: tunnelsReq),
               (resp as? HTTPURLResponse)?.statusCode == 200 {
                fallbackData = data
            }
        }
        return Self.parseStatus(healthData: healthData, fallbackTunnelsData: fallbackData)
    }

    func isAgentRunning() async -> Bool {
        await queryEndpointOK("/health")
    }

    func isAgentReady() async -> Bool {
        await queryEndpointOK("/ready")
    }

    func triggerRetry(udid: String? = nil) async {
        var components = URLComponents(string: "http://127.0.0.1:\(agentPort)/retry")
        if let trimmed = udid?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty {
            components?.queryItems = [URLQueryItem(name: "udid", value: trimmed)]
        }
        guard let url = components?.url else { return }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        _ = try? await session.data(for: req)
    }

    func startPrivilegedTunnel(udid: String?) async throws {
        let initialStatus = await fetchStatus(for: udid)
        if initialStatus.isDeviceConnected(udid: udid) {
            return
        }
        if initialStatus.isAgentRunning {
            await triggerRetry(udid: udid)
        } else {
            let resolved = Self.resolveLocMockBinaryURL()
            guard let binaryURL = resolved.url else {
                throw PrivilegedTunnelError.binaryNotFound(searchedPaths: resolved.searched)
            }

            let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
                ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Application Support", isDirectory: true)
            let pairDir = appSupport
                .appendingPathComponent("LocMock", isDirectory: true)
                .appendingPathComponent("tunnel-pairs", isDirectory: true)
            try? FileManager.default.createDirectory(
                at: pairDir.appendingPathComponent("peers", isDirectory: true),
                withIntermediateDirectories: true
            )

            var args: [String] = [
                binaryURL.path,
                "tunnel",
                "--port", "\(agentPort)",
                "--pair-dir", pairDir.path,
                "--parent-pid", "\(ProcessInfo.processInfo.processIdentifier)",
                "--pause-remoted"
            ]
            if let udid = udid?.trimmingCharacters(in: .whitespacesAndNewlines), !udid.isEmpty {
                args.append(contentsOf: ["--udid", udid])
            }

            let escapedCommand = args.map(Self.shellSingleQuote).joined(separator: " ")
            let backgroundCmd = "\(escapedCommand) >/tmp/locmock-tunnel.log 2>&1 </dev/null &"
            let appleScriptSource = "do shell script \"\(Self.appleScriptEscape(backgroundCmd))\" with administrator privileges"

            let result = try await runOSAScript(source: appleScriptSource)
            if result.terminationStatus != 0 {
                let lower = result.stderr.lowercased()
                if lower.contains("user canceled") || lower.contains("-128") || result.stderr.contains("用户已取消") {
                    throw PrivilegedTunnelError.userCanceled
                }
                let detail = result.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
                throw PrivilegedTunnelError.launchFailed(detail.isEmpty ? "osascript 退出码 \(result.terminationStatus)" : detail)
            }

            launchedByApp = true
        }

        // 轮询等待设备完成 QUIC 隧道握手（最多约 20 秒），中途若长期未连上则触发主动重试
        var triggeredMidwayRetry = false
        for attempt in 0..<40 {
            let status = await fetchStatus(for: udid)
            if status.isDeviceConnected(udid: udid) {
                return
            }
            if attempt == 12 && status.isAgentRunning && !triggeredMidwayRetry {
                triggeredMidwayRetry = true
                await triggerRetry(udid: udid)
            }
            try? await Task.sleep(for: .milliseconds(500))
        }

        let finalStatus = await fetchStatus(for: udid)
        if finalStatus.isAgentRunning {
            return
        }
        throw PrivilegedTunnelError.timedOut
    }

    func stopPrivilegedTunnel() async {
        guard let url = URL(string: "http://127.0.0.1:\(agentPort)/shutdown") else { return }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        _ = try? await session.data(for: req)
        launchedByApp = false
    }

    func stopPrivilegedTunnelSynchronouslyOnExit() {
        guard launchedByApp,
              let url = URL(string: "http://127.0.0.1:\(agentPort)/shutdown") else {
            return
        }
        let sem = DispatchSemaphore(value: 0)
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.timeoutInterval = 1.0
        session.dataTask(with: req) { _, _, _ in
            sem.signal()
        }.resume()
        _ = sem.wait(timeout: .now() + 1.2)
        launchedByApp = false
    }

    private func queryEndpointOK(_ path: String) async -> Bool {
        guard let url = URL(string: "http://127.0.0.1:\(agentPort)\(path)") else { return false }
        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        do {
            let (_, resp) = try await session.data(for: req)
            return (resp as? HTTPURLResponse)?.statusCode == 200
        } catch {
            return false
        }
    }

    private func runOSAScript(source: String) async throws -> (terminationStatus: Int32, stderr: String) {
        try await Task.detached(priority: .userInitiated) {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
            process.arguments = ["-e", source]

            let errPipe = Pipe()
            process.standardOutput = Pipe()
            process.standardError = errPipe

            try process.run()
            process.waitUntilExit()

            let errData = errPipe.fileHandleForReading.readDataToEndOfFile()
            let errText = String(data: errData, encoding: .utf8) ?? ""
            return (process.terminationStatus, errText)
        }.value
    }

    private static func shellSingleQuote(_ value: String) -> String {
        let escaped = value.replacingOccurrences(of: "'", with: "'\"'\"'")
        return "'\(escaped)'"
    }

    private static func appleScriptEscape(_ value: String) -> String {
        value
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
    }
}
