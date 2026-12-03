import CoreLocation
import Foundation

// MARK: - 基础地理与坐标系模型

struct Coordinate: Codable, Equatable, Hashable, Sendable {
    var lat: Double
    var lng: Double

    var clLocationCoordinate: CLLocationCoordinate2D {
        CLLocationCoordinate2D(latitude: lat, longitude: lng)
    }

    var formattedText: String {
        String(format: "%.6f, %.6f", lat, lng)
    }
}

enum CoordinateSystem: String, CaseIterable, Codable, Identifiable, Sendable {
    case wgs84 = "wgs84"
    case gcj02 = "gcj02"
    case bd09 = "bd09"
    case mapkit = "mapkit"

    var id: String { rawValue }

    var displayName: String {
        switch self {
        case .wgs84: return "WGS-84（国际标准 / GPS）"
        case .gcj02: return "GCJ-02（国测局 / 高德腾讯）"
        case .bd09: return "BD-09（百度地图）"
        case .mapkit: return "MapKit 视图坐标"
        }
    }

    var shortBadge: String {
        switch self {
        case .wgs84: return "WGS-84"
        case .gcj02: return "GCJ-02"
        case .bd09: return "BD-09"
        case .mapkit: return "MapKit"
        }
    }

    static var manualSelectableCases: [CoordinateSystem] {
        [.wgs84, .gcj02, .bd09]
    }
}

// MARK: - 设备健康检查与模拟状态模型

enum HealthStepStatus: String, Codable, Sendable {
    case pending
    case running
    case passed
    case failed
}

struct HealthStep: Codable, Equatable, Identifiable, Sendable {
    let key: String
    let title: String
    let status: String
    let progress: Int
    let message: String
    let actionHint: String

    var id: String { key }

    var parsedStatus: HealthStepStatus {
        HealthStepStatus(rawValue: status) ?? .pending
    }

    var displayTitle: String {
        if !title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return title
        }
        switch key {
        case "usb_connected": return "USB 物理连接"
        case "paired_trusted": return "设备配对与信任"
        case "developer_mode": return "开发者模式"
        case "ddi_mounted": return "开发者镜像 (DDI)"
        case "tunnel_ready": return "定位通道就绪"
        default: return key
        }
    }
}

struct SimulatedLocation: Codable, Equatable, Sendable {
    let name: String
    let displayCoord: Coordinate
    let wgs84Coord: Coordinate
    let inputCRS: String
    let autoConverted: Bool
    let updatedAt: String

    var updatedDate: Date? {
        ISO8601DateParsing.parse(updatedAt)
    }
}

enum SessionState: String, Codable, Sendable {
    case idle
    case active
    case reconnecting
    case error

    var displayText: String {
        switch self {
        case .idle: return "未模拟（真实定位）"
        case .active: return "模拟中 · 会话保活"
        case .reconnecting: return "通道重连中…"
        case .error: return "会话已断开 · 模拟已停止"
        }
    }
}

struct DeviceInfo: Codable, Equatable, Identifiable, Sendable {
    let udid: String
    let name: String
    let productType: String
    let modelName: String
    let iosVersion: String
    let batteryLevel: Int
    let connectionType: String
    let ready: Bool
    let simulating: Bool
    let sessionState: String
    let currentLocation: SimulatedLocation?
    let healthSteps: [HealthStep]

    var id: String { udid }

    var parsedSessionState: SessionState {
        SessionState(rawValue: sessionState) ?? (simulating ? .active : .idle)
    }

    var displayModelAndOS: String {
        let model = modelName.isEmpty ? productType : modelName
        if iosVersion.isEmpty {
            return model
        }
        return "\(model) · iOS \(iosVersion)"
    }

    /// 判断当前设备是否处于必须借助管理员内核隧道的 iOS 17.0–17.3 区间
    var requiresPrivilegedTunnel: Bool {
        let parts = iosVersion
            .split(separator: ".")
            .compactMap { Int($0) }
        guard let major = parts.first else { return false }
        let minor = parts.count > 1 ? parts[1] : 0
        return major == 17 && minor < 4
    }
}

// MARK: - 收藏夹与历史记录模型

struct Favorite: Codable, Equatable, Identifiable, Sendable {
    let id: String
    let name: String
    let note: String
    let wgs84Coord: Coordinate
    let displayCoord: Coordinate
    let createdAt: String

    var createdDate: Date? {
        ISO8601DateParsing.parse(createdAt)
    }
}

struct HistoryItem: Codable, Equatable, Identifiable, Sendable {
    let id: String
    let name: String
    let deviceUDID: String
    let deviceName: String
    let wgs84Coord: Coordinate
    let displayCoord: Coordinate
    let usedAt: String

    var usedDate: Date? {
        ISO8601DateParsing.parse(usedAt)
    }
}

// MARK: - HTTP 请求 / 响应信封

struct SidecarHandshake: Codable, Equatable, Sendable {
    let port: Int
    let pid: Int
    let token: String
    let mock: Bool
}

struct HealthResponse: Codable, Equatable, Sendable {
    let status: String
    let version: String
    let mock: Bool
}

struct DevicesResponse: Codable, Equatable, Sendable {
    let devices: [DeviceInfo]
}

struct DeviceResponse: Codable, Equatable, Sendable {
    let device: DeviceInfo
}

struct SetLocationRequest: Codable, Equatable, Sendable {
    let lat: Double
    let lng: Double
    let crs: String
    let name: String
    let autoConvertCN: Bool
}

struct SetLocationResponse: Codable, Equatable, Sendable {
    let device: DeviceInfo
    let location: SimulatedLocation
}

struct CoordConvertRequest: Codable, Equatable, Sendable {
    let lat: Double
    let lng: Double
    let crs: String
    let autoConvertCN: Bool
}

struct CoordConvertResponse: Codable, Equatable, Sendable {
    let wgs84: Coordinate
    let mapkit: Coordinate
    let gcj02: Coordinate
    let inChinaMainland: Bool
    let autoConverted: Bool
}

struct FavoritesResponse: Codable, Equatable, Sendable {
    let favorites: [Favorite]
}

struct CreateFavoriteRequest: Codable, Equatable, Sendable {
    let name: String
    let note: String
    let lat: Double
    let lng: Double
    let crs: String
    let autoConvertCN: Bool
}

struct FavoriteResponse: Codable, Equatable, Sendable {
    let favorite: Favorite
}

struct DeleteResponse: Codable, Equatable, Sendable {
    let deleted: Bool
}

struct HistoryResponse: Codable, Equatable, Sendable {
    let history: [HistoryItem]
}

struct ClearHistoryResponse: Codable, Equatable, Sendable {
    let cleared: Bool
}

struct APIErrorBody: Codable, Equatable, Sendable {
    let code: String
    let message: String
}

struct APIErrorEnvelope: Codable, Equatable, Sendable {
    let error: APIErrorBody
}

// MARK: - SSE 事件模型

enum SidecarSSEEvent: Equatable, Sendable {
    case devices([DeviceInfo])
    case deviceUpdated(DeviceInfo)
    case healthProgress(udid: String?, step: HealthStep?, device: DeviceInfo?)
    case heartbeat
}

struct HealthProgressEnvelope: Codable, Equatable, Sendable {
    let udid: String?
    let step: HealthStep?
    let device: DeviceInfo?
}

// MARK: - 日期与经纬度文本解析工具

enum ISO8601DateParsing {
    static func parse(_ string: String) -> Date? {
        let withFractional = ISO8601DateFormatter()
        withFractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let date = withFractional.date(from: string) {
            return date
        }
        let standard = ISO8601DateFormatter()
        standard.formatOptions = [.withInternetDateTime]
        return standard.date(from: string)
    }

    static func formatRelativeOrTime(_ string: String) -> String {
        guard let date = parse(string) else { return string }
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "zh_CN")
        formatter.dateFormat = "MM-dd HH:mm"
        return formatter.string(from: date)
    }
}

struct ParsedCoordinateResult: Equatable, Sendable {
    let coordinate: Coordinate
    let swappedLngLat: Bool
}

enum CoordinateTextParser {
    /// 自动识别常见经纬度粘贴格式（如 "39.9042, 116.4074"、"116.4074, 39.9042"、"39.9042 116.4074"）
    static func parse(_ raw: String) -> ParsedCoordinateResult? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }

        // 提取合法浮点数（支持正负号与小数点），避免把带门牌号的地名误判为坐标
        let pattern = #"[-+]?\d{1,3}(?:\.\d+)?"#
        guard let regex = try? NSRegularExpression(pattern: pattern) else { return nil }

        // 必须主要是由数字、分隔符和可选的 lat/lng 标签组成，避免普通地址（如 "朝阳区10号2栋"）误触发
        let cleanedForCheck = trimmed
            .replacingOccurrences(of: #"(?i)\b(lat|latitude|lng|lon|longitude)\b"#, with: "", options: .regularExpression)
            .replacingOccurrences(of: "纬度", with: "")
            .replacingOccurrences(of: "经度", with: "")
            .trimmingCharacters(in: .whitespacesAndNewlines)

        let allowedCharset = CharacterSet(charactersIn: "0123456789.,，;；:：()（）+- \t°NnSsEeWw")
        guard cleanedForCheck.unicodeScalars.allSatisfy({ allowedCharset.contains($0) }) else {
            return nil
        }

        let nsRange = NSRange(trimmed.startIndex..<trimmed.endIndex, in: trimmed)
        let matches = regex.matches(in: trimmed, range: nsRange)
        guard matches.count == 2 else { return nil }

        let nums: [Double] = matches.compactMap { match in
            guard let range = Range(match.range, in: trimmed) else { return nil }
            return Double(trimmed[range])
        }
        guard nums.count == 2 else { return nil }

        let first = nums[0]
        let second = nums[1]

        // 若包含小数点至少之一，防止把普通纯整数如 "10 20" 误识别为坐标；除非明确带了 lat/lng 标签
        let hasDecimal = trimmed.contains(".")
        let hasCoordKeyword = trimmed.localizedCaseInsensitiveContains("lat")
            || trimmed.localizedCaseInsensitiveContains("lng")
            || trimmed.localizedCaseInsensitiveContains("lon")
            || trimmed.contains("纬度")
            || trimmed.contains("经度")
        guard hasDecimal || hasCoordKeyword else { return nil }

        // 常规 lat, lng
        if abs(first) <= 90, abs(second) <= 180 {
            // 若在中国常用经度在前格式被明确写出（例如 116.4, 39.9），first 会 > 90，这里落入下面分支；
            // 若都在 <= 90 且合法，默认按 (lat, lng)
            return ParsedCoordinateResult(coordinate: Coordinate(lat: first, lng: second), swappedLngLat: false)
        }

        // 若首个绝对值在 (90, 180] 且第二个绝对值 <= 90，自动纠正为 (second, first)
        if abs(first) > 90, abs(first) <= 180, abs(second) <= 90 {
            return ParsedCoordinateResult(coordinate: Coordinate(lat: second, lng: first), swappedLngLat: true)
        }

        return nil
    }
}

// MARK: - 离线预览坐标近似计算（仅用于 --ui-preview-mock 无 Sidecar 时的视觉预览）

enum PreviewCoordConverter {
    private static let pi = Double.pi
    private static let a = 6378245.0
    private static let ee = 0.00669342162296594323

    static func isInChinaMainland(lat: Double, lng: Double) -> Bool {
        lng >= 72.004 && lng <= 137.8347 && lat >= 0.8293 && lat <= 55.8271
    }

    static func convertPreview(lat: Double, lng: Double, crs: CoordinateSystem, autoConvertCN: Bool) -> CoordConvertResponse {
        let input = Coordinate(lat: lat, lng: lng)
        let inCN = isInChinaMainland(lat: lat, lng: lng)

        if !inCN {
            return CoordConvertResponse(
                wgs84: input,
                mapkit: input,
                gcj02: input,
                inChinaMainland: false,
                autoConverted: false
            )
        }

        switch crs {
        case .wgs84:
            let gcj = wgs84ToGCJ02(lat: lat, lng: lng)
            return CoordConvertResponse(
                wgs84: input,
                mapkit: autoConvertCN ? gcj : input,
                gcj02: gcj,
                inChinaMainland: true,
                autoConverted: false
            )
        case .gcj02, .mapkit:
            let wgs = autoConvertCN ? gcj02ToWGS84(lat: lat, lng: lng) : input
            return CoordConvertResponse(
                wgs84: wgs,
                mapkit: input,
                gcj02: input,
                inChinaMainland: true,
                autoConverted: autoConvertCN
            )
        case .bd09:
            let gcj = bd09ToGCJ02(lat: lat, lng: lng)
            let wgs = autoConvertCN ? gcj02ToWGS84(lat: gcj.lat, lng: gcj.lng) : gcj
            return CoordConvertResponse(
                wgs84: wgs,
                mapkit: gcj,
                gcj02: gcj,
                inChinaMainland: true,
                autoConverted: autoConvertCN
            )
        }
    }

    private static func wgs84ToGCJ02(lat: Double, lng: Double) -> Coordinate {
        let d = delta(lat: lat, lng: lng)
        return Coordinate(lat: lat + d.lat, lng: lng + d.lng)
    }

    private static func gcj02ToWGS84(lat: Double, lng: Double) -> Coordinate {
        var wgsLat = lat
        var wgsLng = lng
        for _ in 0..<8 {
            let gcj = wgs84ToGCJ02(lat: wgsLat, lng: wgsLng)
            wgsLat += lat - gcj.lat
            wgsLng += lng - gcj.lng
        }
        return Coordinate(lat: wgsLat, lng: wgsLng)
    }

    private static func bd09ToGCJ02(lat: Double, lng: Double) -> Coordinate {
        let xPi = pi * 3000.0 / 180.0
        let x = lng - 0.0065
        let y = lat - 0.006
        let z = sqrt(x * x + y * y) - 0.00002 * sin(y * xPi)
        let theta = atan2(y, x) - 0.000003 * cos(x * xPi)
        return Coordinate(lat: z * sin(theta), lng: z * cos(theta))
    }

    private static func delta(lat: Double, lng: Double) -> Coordinate {
        var dLat = transformLat(x: lng - 105.0, y: lat - 35.0)
        var dLng = transformLng(x: lng - 105.0, y: lat - 35.0)
        let radLat = lat / 180.0 * pi
        var magic = sin(radLat)
        magic = 1 - ee * magic * magic
        let sqrtMagic = sqrt(magic)
        dLat = (dLat * 180.0) / ((a * (1 - ee)) / (magic * sqrtMagic) * pi)
        dLng = (dLng * 180.0) / (a / sqrtMagic * cos(radLat) * pi)
        return Coordinate(lat: dLat, lng: dLng)
    }

    private static func transformLat(x: Double, y: Double) -> Double {
        var ret = -100.0 + 2.0 * x + 3.0 * y + 0.2 * y * y + 0.1 * x * y + 0.2 * sqrt(abs(x))
        ret += (20.0 * sin(6.0 * x * pi) + 20.0 * sin(2.0 * x * pi)) * 2.0 / 3.0
        ret += (20.0 * sin(y * pi) + 40.0 * sin(y / 3.0 * pi)) * 2.0 / 3.0
        ret += (160.0 * sin(y / 12.0 * pi) + 320.0 * sin(y * pi / 30.0)) * 2.0 / 3.0
        return ret
    }

    private static func transformLng(x: Double, y: Double) -> Double {
        var ret = 300.0 + x + 2.0 * y + 0.1 * x * x + 0.1 * x * y + 0.1 * sqrt(abs(x))
        ret += (20.0 * sin(6.0 * x * pi) + 20.0 * sin(2.0 * x * pi)) * 2.0 / 3.0
        ret += (20.0 * sin(x * pi) + 40.0 * sin(x / 3.0 * pi)) * 2.0 / 3.0
        ret += (150.0 * sin(x / 12.0 * pi) + 300.0 * sin(x / 30.0 * pi)) * 2.0 / 3.0
        return ret
    }
}

// MARK: - 前端交互视图状态模型

struct PendingLocationSelection: Equatable, Sendable {
    var name: String
    var displayCoord: Coordinate
    var wgs84Coord: Coordinate
    var inputCRS: CoordinateSystem
    var inChinaMainland: Bool
    var autoConverted: Bool
}

enum MapStyleOption: String, CaseIterable, Identifiable, Sendable {
    case standard
    case hybrid
    case satellite

    var id: String { rawValue }

    var title: String {
        switch self {
        case .standard: return "标准"
        case .hybrid: return "混合"
        case .satellite: return "卫星"
        }
    }
}

enum SavedSectionTab: String, CaseIterable, Identifiable, Sendable {
    case favorites
    case history

    var id: String { rawValue }

    var title: String {
        switch self {
        case .favorites: return "收藏夹"
        case .history: return "历史记录"
        }
    }
}

