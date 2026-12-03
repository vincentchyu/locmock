import Foundation
import MapKit
import Observation

struct SearchResolvedPlace: Equatable, Sendable {
    let name: String
    let subtitle: String
    let coordinate: Coordinate
}

/// 原生 MapKit 地名联想与经纬度文本自动识别服务
@MainActor
@Observable
final class LocationSearchService: NSObject, MKLocalSearchCompleterDelegate {
    var query: String = "" {
        didSet {
            handleQueryChanged()
        }
    }

    private(set) var completions: [MKLocalSearchCompletion] = []
    private(set) var directResults: [SearchResolvedPlace] = []
    private(set) var parsedCoordinate: ParsedCoordinateResult?
    private(set) var isCompleting: Bool = false
    private(set) var isSearching: Bool = false
    private(set) var searchError: String?

    private let completer: MKLocalSearchCompleter

    override init() {
        self.completer = MKLocalSearchCompleter()
        super.init()
        self.completer.delegate = self
        self.completer.resultTypes = [.address, .pointOfInterest, .query]
    }

    func clear() {
        query = ""
        completions = []
        directResults = []
        parsedCoordinate = nil
        searchError = nil
        isCompleting = false
        isSearching = false
    }

    func applyPreviewResults(query: String, results: [SearchResolvedPlace]) {
        self.query = query
        self.completions = []
        self.parsedCoordinate = nil
        self.searchError = nil
        self.isCompleting = false
        self.isSearching = false
        self.directResults = results
    }

    func resolve(completion: MKLocalSearchCompletion) async -> SearchResolvedPlace? {
        isSearching = true
        searchError = nil
        defer { isSearching = false }

        let request = MKLocalSearch.Request(completion: completion)
        let search = MKLocalSearch(request: request)
        do {
            let response = try await search.start()
            guard let item = response.mapItems.first else {
                searchError = "未找到该地点的精确坐标"
                return nil
            }
            let coord = Coordinate(
                lat: item.placemark.coordinate.latitude,
                lng: item.placemark.coordinate.longitude
            )
            let name = item.name ?? completion.title
            return SearchResolvedPlace(
                name: name,
                subtitle: completion.subtitle,
                coordinate: coord
            )
        } catch {
            searchError = "地点检索失败：\(error.localizedDescription)"
            return nil
        }
    }

    func searchDirectQuery() async -> SearchResolvedPlace? {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }

        if let parsed = CoordinateTextParser.parse(trimmed) {
            return SearchResolvedPlace(
                name: "粘贴坐标 (\(parsed.coordinate.formattedText))",
                subtitle: parsed.swappedLngLat ? "已自动识别为 经度,纬度 并纠序" : "直接识别经纬度",
                coordinate: parsed.coordinate
            )
        }

        isSearching = true
        searchError = nil
        directResults = []
        defer { isSearching = false }

        let request = MKLocalSearch.Request()
        request.naturalLanguageQuery = trimmed
        let search = MKLocalSearch(request: request)
        do {
            let response = try await search.start()
            let items = response.mapItems
            guard !items.isEmpty else {
                searchError = "未检索到“\(trimmed)”相关位置"
                return nil
            }
            let mapped: [SearchResolvedPlace] = items.prefix(6).map { item in
                SearchResolvedPlace(
                    name: item.name ?? trimmed,
                    subtitle: item.placemark.title ?? "",
                    coordinate: Coordinate(
                        lat: item.placemark.coordinate.latitude,
                        lng: item.placemark.coordinate.longitude
                    )
                )
            }
            if mapped.count == 1 {
                return mapped[0]
            }
            // 多条结果时展开结果列表供精准挑选，同时清除未解析的联想列表。
            completions = []
            directResults = mapped
            return nil
        } catch {
            searchError = "搜索失败：\(error.localizedDescription)"
            return nil
        }
    }

    private func handleQueryChanged() {
        searchError = nil
        directResults = []
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)

        guard !trimmed.isEmpty else {
            parsedCoordinate = nil
            completions = []
            isCompleting = false
            return
        }

        parsedCoordinate = CoordinateTextParser.parse(trimmed)
        if parsedCoordinate != nil {
            completions = []
            isCompleting = false
        } else {
            isCompleting = true
            completer.queryFragment = trimmed
        }
    }

    // MARK: - MKLocalSearchCompleterDelegate

    nonisolated func completerDidUpdateResults(_ completer: MKLocalSearchCompleter) {
        Task { @MainActor [weak self] in
            guard let self else { return }
            self.isCompleting = false
            if self.parsedCoordinate == nil,
               !self.query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                self.completions = Array(self.completer.results.prefix(8))
            }
        }
    }

    nonisolated func completer(_ completer: MKLocalSearchCompleter, didFailWithError error: Error) {
        Task { @MainActor [weak self] in
            guard let self else { return }
            self.isCompleting = false
            self.completions = []
            if !self.query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && self.parsedCoordinate == nil {
                self.searchError = "实时联想暂不可用，请按回车直接搜索“\(self.query.trimmingCharacters(in: .whitespacesAndNewlines))”"
            }
        }
    }
}
