import MapKit
import SwiftUI

/// 顶部悬浮毛玻璃搜索栏（支持 MKLocalSearchCompleter 地名联想 + 粘贴经纬度自动识别）
struct SearchFloatingBar: View {
    @Bindable var store: AppStore
    @FocusState private var isFocused: Bool

    var body: some View {
        let searchService = store.searchService

        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass")
                    .font(.system(size: 13, weight: .medium))
                    .foregroundStyle(.secondary)

                TextField(
                    "搜索地点或粘贴经纬度…",
                    text: Binding(
                        get: { searchService.query },
                        set: { searchService.query = $0 }
                    )
                )
                .textFieldStyle(.plain)
                .font(.system(size: 13))
                .focused($isFocused)
                .onSubmit {
                    Task {
                        if let resolved = await searchService.searchDirectQuery() {
                            await store.selectCoordinate(
                                resolved.coordinate,
                                name: resolved.name,
                                crs: .mapkit,
                                moveCameraToSelection: true
                            )
                            searchService.clear()
                            isFocused = false
                        }
                    }
                }
                .accessibilityIdentifier(UIAccessibilityID.searchField)

                if searchService.isSearching {
                    ProgressView()
                        .controlSize(.small)
                }

                if !searchService.query.isEmpty {
                    Button {
                        searchService.clear()
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .help("清空搜索")
                }

                Divider()
                    .frame(height: 16)

                Button {
                    store.isCoordinateSheetPresented = true
                } label: {
                    Label("坐标输入", systemImage: "mappin.and.ellipse")
                        .font(.system(size: 12, weight: .medium))
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .help("手动输入经纬度并选择坐标系 (WGS-84 / GCJ-02 / BD-09)")
                .accessibilityIdentifier(UIAccessibilityID.searchCoordButton)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .strokeBorder(Color.primary.opacity(0.12), lineWidth: 1)
            )
            .shadow(color: Color.black.opacity(0.12), radius: 10, x: 0, y: 4)

            if let parsed = searchService.parsedCoordinate {
                parsedCoordinateDropdown(parsed)
            } else if !searchService.directResults.isEmpty {
                directResultsDropdown(searchService.directResults)
            } else if !searchService.completions.isEmpty {
                completionsDropdown(searchService.completions)
            } else if let err = searchService.searchError {
                searchFeedbackCard(text: err, isError: true)
            } else if !searchService.query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                directSearchActionCard(query: searchService.query.trimmingCharacters(in: .whitespacesAndNewlines))
            }
        }
        .onChange(of: store.focusSearchTrigger) { _, _ in
            isFocused = true
        }
        .accessibilityIdentifier(UIAccessibilityID.searchBar)
    }

    private func parsedCoordinateDropdown(_ parsed: ParsedCoordinateResult) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: "location.viewfinder")
                    .foregroundStyle(.orange)
                Text("已识别经纬度：\(parsed.coordinate.formattedText)")
                    .font(.system(size: 12.5, weight: .semibold))
                    .lineLimit(1)
                if parsed.swappedLngLat {
                    Text("（已自动纠序）")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
            }

            HStack(spacing: 6) {
                ForEach(CoordinateSystem.manualSelectableCases) { crs in
                    Button("按 \(crs.shortBadge) 定位") {
                        Task {
                            await store.selectCoordinate(
                                parsed.coordinate,
                                name: "自定义坐标 (\(crs.shortBadge))",
                                crs: crs,
                                moveCameraToSelection: true
                            )
                            store.searchService.clear()
                            isFocused = false
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.thickMaterial, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(Color.orange.opacity(0.35), lineWidth: 1)
        )
        .shadow(color: Color.black.opacity(0.14), radius: 10, x: 0, y: 4)
    }

    private func directResultsDropdown(_ results: [SearchResolvedPlace]) -> some View {
        dropdownContainer {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(results.enumerated()), id: \.offset) { idx, place in
                    Button {
                        Task {
                            await store.selectCoordinate(
                                place.coordinate,
                                name: place.name,
                                crs: .mapkit,
                                moveCameraToSelection: true
                            )
                            store.searchService.clear()
                            isFocused = false
                        }
                    } label: {
                        resultRowContent(
                            title: place.name,
                            subtitle: place.subtitle.isEmpty ? place.coordinate.formattedText : place.subtitle
                        )
                    }
                    .buttonStyle(.plain)

                    if idx < results.count - 1 {
                        Divider()
                            .padding(.leading, 34)
                    }
                }
            }
        }
        .accessibilityIdentifier(UIAccessibilityID.searchResultsList)
    }

    private func completionsDropdown(_ completions: [MKLocalSearchCompletion]) -> some View {
        dropdownContainer {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(completions.enumerated()), id: \.offset) { idx, item in
                    completionRow(item)
                    if idx < completions.count - 1 {
                        Divider()
                            .padding(.leading, 34)
                    }
                }
            }
        }
        .accessibilityIdentifier(UIAccessibilityID.searchResultsList)
    }

    private func dropdownContainer<Content: View>(@ViewBuilder content: () -> Content) -> some View {
        ScrollView(.vertical, showsIndicators: true) {
            content()
        }
        .frame(maxHeight: 260)
        .background(.thickMaterial, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.12), lineWidth: 1)
        )
        .shadow(color: Color.black.opacity(0.14), radius: 10, x: 0, y: 4)
    }

    private func directSearchActionCard(query: String) -> some View {
        Button {
            Task {
                if let resolved = await store.searchService.searchDirectQuery() {
                    await store.selectCoordinate(
                        resolved.coordinate,
                        name: resolved.name,
                        crs: .mapkit,
                        moveCameraToSelection: true
                    )
                    store.searchService.clear()
                    isFocused = false
                }
            }
        } label: {
            HStack(spacing: 8) {
                Image(systemName: store.searchService.isCompleting ? "hourglass" : "magnifyingglass.circle.fill")
                    .foregroundStyle(Color.accentColor)
                Text(store.searchService.isCompleting ? "正在联想地点… 点击可立即搜索“\(query)”" : "立即搜索“\(query)”")
                    .font(.system(size: 12.5, weight: .medium))
                    .lineLimit(1)
                    .truncationMode(.tail)
                Spacer()
                Text("↵")
                    .font(.caption.monospaced())
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 9)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(.thickMaterial, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .strokeBorder(Color.primary.opacity(0.12), lineWidth: 1)
            )
            .shadow(color: Color.black.opacity(0.12), radius: 8, x: 0, y: 3)
        }
        .buttonStyle(.plain)
    }

    private func searchFeedbackCard(text: String, isError: Bool) -> some View {
        Text(text)
            .font(.caption)
            .foregroundStyle(isError ? Color.red : Color.secondary)
            .lineLimit(2)
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(.thickMaterial, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 10, style: .continuous)
                    .strokeBorder(Color.primary.opacity(0.10), lineWidth: 1)
            )
    }

    private func completionRow(_ item: MKLocalSearchCompletion) -> some View {
        Button {
            Task {
                if let resolved = await store.searchService.resolve(completion: item) {
                    await store.selectCoordinate(
                        resolved.coordinate,
                        name: resolved.name,
                        crs: .mapkit,
                        moveCameraToSelection: true
                    )
                    store.searchService.clear()
                    isFocused = false
                }
            }
        } label: {
            resultRowContent(title: item.title, subtitle: item.subtitle)
        }
        .buttonStyle(.plain)
    }

    private func resultRowContent(title: String, subtitle: String) -> some View {
        HStack(spacing: 8) {
            Image(systemName: "mappin.circle.fill")
                .foregroundStyle(Color.accentColor)
                .font(.system(size: 14))

            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 12.5, weight: .medium))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    .truncationMode(.tail)
                if !subtitle.isEmpty {
                    Text(subtitle)
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                        .truncationMode(.tail)
                }
            }
            Spacer()
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .contentShape(Rectangle())
    }
}
