import Foundation
import Security

enum SidecarError: LocalizedError, Sendable {
    case binaryNotFound(searchedPaths: [String])
    case launchFailed(String)
    case handshakeTimeout(stderrTail: String)
    case invalidHandshake(String)
    case processExitedEarly(code: Int32, stderrTail: String)

    var errorDescription: String? {
        switch self {
        case .binaryNotFound(let paths):
            return "未找到 locmockd 伴生核心程序。已尝试路径：\n" + paths.joined(separator: "\n")
        case .launchFailed(let msg):
            return "启动 locmockd 失败：\(msg)"
        case .handshakeTimeout(let stderrTail):
            let tail = stderrTail.isEmpty ? "无日志输出" : stderrTail
            return "等待 locmockd 就绪握手超时。\n日志：\(tail)"
        case .invalidHandshake(let raw):
            return "locmockd 握手响应格式无效：\(raw)"
        case .processExitedEarly(let code, let stderrTail):
            let tail = stderrTail.isEmpty ? "无详细日志" : stderrTail
            return "locmockd 启动后意外退出（退出码 \(code)）。\n日志：\(tail)"
        }
    }
}

/// 负责查找、启动、注入随机 Token 与生命周期清理 locmockd 子进程
@MainActor
final class SidecarManager {
    private var process: Process?
    private var stdinPipe: Pipe?
    private var stdoutReadHandle: FileHandle?
    private var stderrReadHandle: FileHandle?
    private var stderrBuffer = Data()
    private(set) var handshake: SidecarHandshake?

    var isRunning: Bool {
        process?.isRunning ?? false
    }

    /// 按约定优先级查找 locmockd 可执行文件路径：
    /// 1) LOCMOCKD_PATH 环境变量
    /// 2) Bundle.main Contents/Helpers/locmockd 或 resourcePath/locmockd
    /// 3) 开发期相对仓库路径 build/locmockd
    nonisolated static func resolveBinaryURL(
        environment: [String: String] = ProcessInfo.processInfo.environment,
        bundleURL: URL = Bundle.main.bundleURL,
        resourceURL: URL? = Bundle.main.resourceURL,
        currentDirectoryPath: String = FileManager.default.currentDirectoryPath,
        sourceFilePath: String = #filePath
    ) -> (url: URL?, searchedPaths: [String]) {
        let fm = FileManager.default
        var searched: [String] = []

        // 1) 环境变量 LOCMOCKD_PATH
        if let envPath = environment["LOCMOCKD_PATH"]?.trimmingCharacters(in: .whitespacesAndNewlines),
           !envPath.isEmpty {
            searched.append(envPath)
            if fm.isExecutableFile(atPath: envPath) {
                return (URL(fileURLWithPath: envPath), searched)
            }
        }

        // 2) Bundle Helpers 或 Resources
        let bundleHelpers = bundleURL
            .appendingPathComponent("Contents", isDirectory: true)
            .appendingPathComponent("Helpers", isDirectory: true)
            .appendingPathComponent("locmockd")
        searched.append(bundleHelpers.path)
        if fm.isExecutableFile(atPath: bundleHelpers.path) {
            return (bundleHelpers, searched)
        }

        if let resourceURL {
            let resourceBin = resourceURL.appendingPathComponent("locmockd")
            searched.append(resourceBin.path)
            if fm.isExecutableFile(atPath: resourceBin.path) {
                return (resourceBin, searched)
            }
        }

        // 3) 开发期相对仓库路径 build/locmockd
        var candidateRoots: [URL] = []
        candidateRoots.append(URL(fileURLWithPath: currentDirectoryPath, isDirectory: true))

        // 从 Bundle 路径向上回溯最多 6 层
        var cursor = bundleURL.deletingLastPathComponent()
        for _ in 0..<6 {
            candidateRoots.append(cursor)
            let parent = cursor.deletingLastPathComponent()
            if parent.path == cursor.path { break }
            cursor = parent
        }

        // 从源码路径向上推导仓库根目录（Sources/Services/SidecarManager.swift -> repo root）
        let repoFromSource = URL(fileURLWithPath: sourceFilePath)
            .deletingLastPathComponent() // Services
            .deletingLastPathComponent() // Sources
            .deletingLastPathComponent() // LocMockApp
            .deletingLastPathComponent() // macos
            .deletingLastPathComponent() // repo root
        candidateRoots.append(repoFromSource)

        var seen = Set<String>()
        for root in candidateRoots {
            let candidate = root.appendingPathComponent("build/locmockd").standardizedFileURL
            guard !seen.contains(candidate.path) else { continue }
            seen.insert(candidate.path)
            searched.append(candidate.path)
            if fm.isExecutableFile(atPath: candidate.path) {
                return (candidate, searched)
            }
        }

        return (nil, searched)
    }

    nonisolated static func generateRandomHexToken(byteCount: Int = 32) -> String {
        var bytes = [UInt8](repeating: 0, count: byteCount)
        let status = SecRandomCopyBytes(kSecRandomDefault, byteCount, &bytes)
        if status != errSecSuccess {
            for idx in bytes.indices {
                bytes[idx] = UInt8.random(in: 0...255)
            }
        }
        return bytes.map { String(format: "%02x", $0) }.joined()
    }

    func start(useMockMode: Bool) async throws -> SidecarHandshake {
        stop()

        let resolution = Self.resolveBinaryURL()
        guard let binaryURL = resolution.url else {
            throw SidecarError.binaryNotFound(searchedPaths: resolution.searchedPaths)
        }

        let token = Self.generateRandomHexToken(byteCount: 32)
        let proc = Process()
        proc.executableURL = binaryURL
        proc.arguments = useMockMode ? ["--mock"] : []

        var env = ProcessInfo.processInfo.environment
        env["LOCMOCK_TOKEN"] = token
        proc.environment = env

        let stdinPipe = Pipe()
        let stdoutPipe = Pipe()
        let stderrPipe = Pipe()
        proc.standardInput = stdinPipe
        proc.standardOutput = stdoutPipe
        proc.standardError = stderrPipe

        stderrBuffer.removeAll(keepingCapacity: false)

        let stdoutHandle = stdoutPipe.fileHandleForReading
        let stderrHandle = stderrPipe.fileHandleForReading

        stderrHandle.readabilityHandler = { [weak self] handle in
            let chunk = handle.availableData
            guard !chunk.isEmpty else {
                handle.readabilityHandler = nil
                return
            }
            Task { @MainActor [weak self] in
                self?.appendStderr(chunk)
            }
        }

        do {
            try proc.run()
        } catch {
            stderrHandle.readabilityHandler = nil
            throw SidecarError.launchFailed(error.localizedDescription)
        }

        self.process = proc
        self.stdinPipe = stdinPipe
        self.stdoutReadHandle = stdoutHandle
        self.stderrReadHandle = stderrHandle

        let line = try await readFirstStdoutLine(from: stdoutHandle, process: proc, timeoutSeconds: 8.0)

        // 持续消费 stdout 后续可能输出，防止管道缓冲满堵塞进程
        stdoutHandle.readabilityHandler = { handle in
            let data = handle.availableData
            if data.isEmpty {
                handle.readabilityHandler = nil
            }
        }

        guard let lineData = line.data(using: .utf8) else {
            stop()
            throw SidecarError.invalidHandshake(line)
        }

        do {
            let decoded = try JSONDecoder().decode(SidecarHandshake.self, from: lineData)
            self.handshake = decoded
            return decoded
        } catch {
            stop()
            throw SidecarError.invalidHandshake("\(line) (\(error.localizedDescription))")
        }
    }

    func stop() {
        stdoutReadHandle?.readabilityHandler = nil
        stderrReadHandle?.readabilityHandler = nil
        stdoutReadHandle = nil
        stderrReadHandle = nil

        if let stdinPipe {
            try? stdinPipe.fileHandleForWriting.close()
        }
        stdinPipe = nil

        if let proc = process {
            if proc.isRunning {
                proc.terminate()
            }
        }
        process = nil
        handshake = nil
    }

    private func appendStderr(_ chunk: Data) {
        stderrBuffer.append(chunk)
        let maxBytes = 8192
        if stderrBuffer.count > maxBytes {
            stderrBuffer = stderrBuffer.suffix(maxBytes)
        }
    }

    private func stderrTailString() -> String {
        String(data: stderrBuffer, encoding: .utf8)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    private func readFirstStdoutLine(
        from handle: FileHandle,
        process: Process,
        timeoutSeconds: TimeInterval
    ) async throws -> String {
        let stream = AsyncStream<Result<String, Error>> { continuation in
            final class State: @unchecked Sendable {
                var buffer = Data()
                var finished = false
            }
            let state = State()
            let lock = NSLock()

            handle.readabilityHandler = { fileHandle in
                let chunk = fileHandle.availableData
                lock.lock()
                defer { lock.unlock() }
                if state.finished { return }

                if chunk.isEmpty {
                    state.finished = true
                    fileHandle.readabilityHandler = nil
                    if !state.buffer.isEmpty,
                       let text = String(data: state.buffer, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines),
                       !text.isEmpty {
                        continuation.yield(.success(text))
                    } else {
                        continuation.yield(.failure(NSError(domain: "SidecarEOF", code: -1)))
                    }
                    continuation.finish()
                    return
                }

                state.buffer.append(chunk)
                if let newlineIndex = state.buffer.firstIndex(of: UInt8(ascii: "\n")) {
                    let lineData = state.buffer.prefix(upTo: newlineIndex)
                    state.finished = true
                    fileHandle.readabilityHandler = nil
                    let text = String(data: lineData, encoding: .utf8)?
                        .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                    continuation.yield(.success(text))
                    continuation.finish()
                }
            }
        }

        let deadline = Date().addingTimeInterval(timeoutSeconds)
        for await item in stream {
            switch item {
            case .success(let line):
                if !line.isEmpty {
                    return line
                }
            case .failure:
                break
            }
            if !process.isRunning {
                // 等待短时间确保 stderr 刷出
                try? await Task.sleep(for: .milliseconds(80))
                throw SidecarError.processExitedEarly(code: process.terminationStatus, stderrTail: stderrTailString())
            }
            if Date() >= deadline {
                throw SidecarError.handshakeTimeout(stderrTail: stderrTailString())
            }
        }

        if !process.isRunning {
            try? await Task.sleep(for: .milliseconds(80))
            throw SidecarError.processExitedEarly(code: process.terminationStatus, stderrTail: stderrTailString())
        }
        throw SidecarError.handshakeTimeout(stderrTail: stderrTailString())
    }
}
