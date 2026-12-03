import AppKit
import SwiftUI
import XCTest
@testable import LocMockApp

@MainActor
enum SnapshotAppearance {
    case light
    case dark

    var nsAppearanceName: NSAppearance.Name {
        switch self {
        case .light: return .aqua
        case .dark: return .darkAqua
        }
    }

    var colorScheme: ColorScheme {
        switch self {
        case .light: return .light
        case .dark: return .dark
        }
    }
}

/// macOS 离屏高保真快照渲染器：基于真实 NSWindow + NSHostingView，兼容 MapKit / Material / 动态色
@MainActor
enum MacSnapshotRenderer {
    static func outputDirectory(callerFilePath: String = #filePath) -> URL {
        if let customPath = ProcessInfo.processInfo.environment["UI_SNAPSHOT_DIR"],
           !customPath.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            let url = URL(fileURLWithPath: customPath, isDirectory: true)
            try? FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
            return url
        }

        // 默认落盘至仓库根目录 .derivedData/ui_snapshots/macos/
        let repoRoot = URL(fileURLWithPath: callerFilePath)
            .deletingLastPathComponent() // Tests
            .deletingLastPathComponent() // LocMockApp
            .deletingLastPathComponent() // macos
            .deletingLastPathComponent() // repo root
        let dir = repoRoot
            .appendingPathComponent(".derivedData", isDirectory: true)
            .appendingPathComponent("ui_snapshots", isDirectory: true)
            .appendingPathComponent("macos", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    static func cleanOutputDirectory(callerFilePath: String = #filePath) {
        let dir = outputDirectory(callerFilePath: callerFilePath)
        let fm = FileManager.default
        if let items = try? fm.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil) {
            for item in items where item.pathExtension.lowercased() == "png" {
                try? fm.removeItem(at: item)
            }
        }
    }

    @discardableResult
    static func render<V: View>(
        _ view: V,
        named filename: String,
        size: CGSize,
        appearance: SnapshotAppearance,
        settleInterval: TimeInterval = 0.55,
        file: StaticString = #filePath,
        line: UInt = #line
    ) throws -> URL {
        let wrapped = view
            .frame(width: size.width, height: size.height)
            .environment(\.colorScheme, appearance.colorScheme)

        let hostingView = NSHostingView(rootView: wrapped)
        hostingView.frame = NSRect(origin: .zero, size: size)
        hostingView.appearance = NSAppearance(named: appearance.nsAppearanceName)

        let window = NSWindow(
            contentRect: NSRect(x: -12000, y: -12000, width: size.width, height: size.height),
            styleMask: [.borderless],
            backing: .buffered,
            defer: false
        )
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: appearance.nsAppearanceName)
        window.backgroundColor = .windowBackgroundColor
        window.isOpaque = true
        window.contentView = hostingView
        window.orderBack(nil)

        hostingView.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(settleInterval))
        hostingView.layoutSubtreeIfNeeded()
        hostingView.displayIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.08))

        let bounds = hostingView.bounds
        guard let bitmap = hostingView.bitmapImageRepForCachingDisplay(in: bounds) else {
            window.close()
            XCTFail("无法创建离屏位图缓存: \(filename)", file: file, line: line)
            throw NSError(domain: "MacSnapshotRenderer", code: 1)
        }
        hostingView.cacheDisplay(in: bounds, to: bitmap)
        window.close()

        guard bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0,
              let pngData = bitmap.representation(using: .png, properties: [:]) else {
            XCTFail("PNG 编码失败: \(filename)", file: file, line: line)
            throw NSError(domain: "MacSnapshotRenderer", code: 2)
        }

        let targetURL = outputDirectory().appendingPathComponent(filename)
        try pngData.write(to: targetURL, options: .atomic)
        print("UI_SNAPSHOT_FILE=\(targetURL.path)")
        return targetURL
    }

    static func assertValidPNG(at url: URL, minBytes: Int = 4096, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(FileManager.default.fileExists(atPath: url.path), "快照文件不存在: \(url.path)", file: file, line: line)
        let data = try? Data(contentsOf: url)
        XCTAssertGreaterThan(data?.count ?? 0, minBytes, "快照文件字节数异常偏小: \(url.path)", file: file, line: line)
    }
}
