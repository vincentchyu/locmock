import Foundation

enum SidecarClientError: LocalizedError, Sendable {
    case invalidURL(String)
    case httpError(statusCode: Int, code: String, message: String)
    case decodingFailed(String)
    case transportError(String)

    var errorDescription: String? {
        switch self {
        case .invalidURL(let path):
            return "无效的服务端请求地址：\(path)"
        case .httpError(let status, _, let message):
            return "请求失败（HTTP \(status)）：\(message)"
        case .decodingFailed(let detail):
            return "数据解析失败：\(detail)"
        case .transportError(let detail):
            return "连接 locmockd 服务失败：\(detail)"
        }
    }
}

/// 负责与 Go Sidecar HTTP REST 与 SSE 通信（零第三方依赖）
final class SidecarClient: Sendable {
    let baseURL: URL
    let token: String
    private let session: URLSession

    init(port: Int, token: String, session: URLSession = .shared) {
        self.baseURL = URL(string: "http://127.0.0.1:\(port)")!
        self.token = token
        self.session = session
    }

    init(baseURL: URL, token: String, session: URLSession = .shared) {
        self.baseURL = baseURL
        self.token = token
        self.session = session
    }

    // MARK: - REST Endpoints

    func health() async throws -> HealthResponse {
        try await send(method: "GET", path: "/api/v1/health")
    }

    func listDevices() async throws -> [DeviceInfo] {
        let resp: DevicesResponse = try await send(method: "GET", path: "/api/v1/devices")
        return resp.devices
    }

    func prepareDevice(udid: String) async throws -> DeviceInfo {
        let encodedUDID = udid.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? udid
        let resp: DeviceResponse = try await send(method: "POST", path: "/api/v1/devices/\(encodedUDID)/prepare")
        return resp.device
    }

    func setLocation(udid: String, request: SetLocationRequest) async throws -> SetLocationResponse {
        let encodedUDID = udid.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? udid
        return try await send(method: "PUT", path: "/api/v1/devices/\(encodedUDID)/location", body: request)
    }

    func resetLocation(udid: String) async throws -> DeviceInfo {
        let encodedUDID = udid.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? udid
        let resp: DeviceResponse = try await send(method: "DELETE", path: "/api/v1/devices/\(encodedUDID)/location")
        return resp.device
    }

    func convertCoord(_ request: CoordConvertRequest) async throws -> CoordConvertResponse {
        try await send(method: "POST", path: "/api/v1/coord/convert", body: request)
    }

    func listFavorites() async throws -> [Favorite] {
        let resp: FavoritesResponse = try await send(method: "GET", path: "/api/v1/favorites")
        return resp.favorites
    }

    func createFavorite(_ request: CreateFavoriteRequest) async throws -> Favorite {
        let resp: FavoriteResponse = try await send(method: "POST", path: "/api/v1/favorites", body: request)
        return resp.favorite
    }

    func deleteFavorite(id: String) async throws -> Bool {
        let encodedID = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        let resp: DeleteResponse = try await send(method: "DELETE", path: "/api/v1/favorites/\(encodedID)")
        return resp.deleted
    }

    func listHistory() async throws -> [HistoryItem] {
        let resp: HistoryResponse = try await send(method: "GET", path: "/api/v1/history")
        return resp.history
    }

    func clearHistory() async throws -> Bool {
        let resp: ClearHistoryResponse = try await send(method: "DELETE", path: "/api/v1/history")
        return resp.cleared
    }

    // MARK: - SSE Stream

    func streamEvents() -> AsyncThrowingStream<SidecarSSEEvent, Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    guard var components = URLComponents(
                        url: baseURL.appendingPathComponent("api/v1/events"),
                        resolvingAgainstBaseURL: false
                    ) else {
                        throw SidecarClientError.invalidURL("/api/v1/events")
                    }
                    components.queryItems = [URLQueryItem(name: "token", value: token)]
                    guard let url = components.url else {
                        throw SidecarClientError.invalidURL("/api/v1/events")
                    }

                    var request = URLRequest(url: url)
                    request.httpMethod = "GET"
                    request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
                    request.setValue("text/event-stream", forHTTPHeaderField: "Accept")
                    request.timeoutInterval = TimeInterval(Int.max)

                    let (bytes, response) = try await session.bytes(for: request)
                    if let httpResp = response as? HTTPURLResponse, !(200...299).contains(httpResp.statusCode) {
                        throw SidecarClientError.httpError(
                            statusCode: httpResp.statusCode,
                            code: "sse_failed",
                            message: "SSE 事件流连接被拒绝（状态码 \(httpResp.statusCode)）"
                        )
                    }

                    var currentEvent = ""
                    var dataLines: [String] = []

                    for try await line in bytes.lines {
                        if Task.isCancelled { break }

                        let trimmed = line.replacingOccurrences(of: "\r", with: "")
                        if trimmed.isEmpty {
                            if !dataLines.isEmpty || !currentEvent.isEmpty {
                                let payload = dataLines.joined(separator: "\n")
                                if let event = Self.parseSSEEvent(name: currentEvent, data: payload) {
                                    continuation.yield(event)
                                }
                                currentEvent = ""
                                dataLines.removeAll(keepingCapacity: true)
                            }
                            continue
                        }

                        if trimmed.hasPrefix(":") {
                            continue
                        } else if trimmed.hasPrefix("event:") {
                            currentEvent = String(trimmed.dropFirst(6)).trimmingCharacters(in: .whitespaces)
                        } else if trimmed.hasPrefix("data:") {
                            let val = String(trimmed.dropFirst(5)).trimmingCharacters(in: .whitespaces)
                            dataLines.append(val)
                        }
                    }

                    continuation.finish()
                } catch {
                    if !Task.isCancelled {
                        continuation.finish(throwing: error)
                    } else {
                        continuation.finish()
                    }
                }
            }

            continuation.onTermination = { _ in
                task.cancel()
            }
        }
    }

    static func parseSSEEvent(name: String, data: String) -> SidecarSSEEvent? {
        let eventName = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let jsonData = data.data(using: .utf8) ?? Data()
        let decoder = JSONDecoder()

        switch eventName {
        case "heartbeat":
            return .heartbeat
        case "devices":
            if let envelope = try? decoder.decode(DevicesResponse.self, from: jsonData) {
                return .devices(envelope.devices)
            }
            if let direct = try? decoder.decode([DeviceInfo].self, from: jsonData) {
                return .devices(direct)
            }
            return nil
        case "device_updated":
            if let envelope = try? decoder.decode(DeviceResponse.self, from: jsonData) {
                return .deviceUpdated(envelope.device)
            }
            if let direct = try? decoder.decode(DeviceInfo.self, from: jsonData) {
                return .deviceUpdated(direct)
            }
            return nil
        case "health_progress":
            if let envelope = try? decoder.decode(HealthProgressEnvelope.self, from: jsonData) {
                return .healthProgress(udid: envelope.udid, step: envelope.step, device: envelope.device)
            }
            if let device = try? decoder.decode(DeviceInfo.self, from: jsonData) {
                return .healthProgress(udid: device.udid, step: nil, device: device)
            }
            return nil
        default:
            return nil
        }
    }

    // MARK: - Private HTTP Core

    private func send<Response: Decodable>(method: String, path: String) async throws -> Response {
        try await sendRequest(method: method, path: path, bodyData: nil)
    }

    private func send<Body: Encodable, Response: Decodable>(
        method: String,
        path: String,
        body: Body
    ) async throws -> Response {
        let data = try JSONEncoder().encode(body)
        return try await sendRequest(method: method, path: path, bodyData: data)
    }

    private func sendRequest<Response: Decodable>(
        method: String,
        path: String,
        bodyData: Data?
    ) async throws -> Response {
        let cleanPath = path.hasPrefix("/") ? String(path.dropFirst()) : path
        guard let url = URL(string: cleanPath, relativeTo: baseURL) else {
            throw SidecarClientError.invalidURL(path)
        }

        var request = URLRequest(url: url)
        request.httpMethod = method
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let bodyData {
            request.httpBody = bodyData
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }

        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            throw SidecarClientError.transportError(error.localizedDescription)
        }

        guard let httpResp = response as? HTTPURLResponse else {
            throw SidecarClientError.transportError("非 HTTP 响应")
        }

        if !(200...299).contains(httpResp.statusCode) {
            if let apiErr = try? JSONDecoder().decode(APIErrorEnvelope.self, from: data) {
                throw SidecarClientError.httpError(
                    statusCode: httpResp.statusCode,
                    code: apiErr.error.code,
                    message: apiErr.error.message
                )
            }
            let rawText = String(data: data, encoding: .utf8) ?? "未知错误"
            throw SidecarClientError.httpError(
                statusCode: httpResp.statusCode,
                code: "http_\(httpResp.statusCode)",
                message: rawText
            )
        }

        do {
            return try JSONDecoder().decode(Response.self, from: data)
        } catch {
            throw SidecarClientError.decodingFailed(error.localizedDescription)
        }
    }
}
