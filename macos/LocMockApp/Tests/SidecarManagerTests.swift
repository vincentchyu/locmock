import Foundation
import XCTest
@testable import LocMockApp

final class SidecarManagerTests: XCTestCase {
    func testGenerateRandomHexTokenIs32Bytes64HexChars() {
        let token1 = SidecarManager.generateRandomHexToken(byteCount: 32)
        let token2 = SidecarManager.generateRandomHexToken(byteCount: 32)
        XCTAssertEqual(token1.count, 64)
        XCTAssertNotEqual(token1, token2)
        let hexSet = CharacterSet(charactersIn: "0123456789abcdef")
        XCTAssertTrue(token1.unicodeScalars.allSatisfy { hexSet.contains($0) })
    }

    func testLaunchConfigurationParsing() {
        let previewConfig = LaunchConfiguration.parse(arguments: ["LocMockApp", "--ui-preview-mock"])
        XCTAssertEqual(previewConfig.mode, .uiPreviewMock)

        let mockSidecarConfig = LaunchConfiguration.parse(arguments: ["LocMockApp", "--mock"])
        XCTAssertEqual(mockSidecarConfig.mode, .sidecarMock)

        let liveConfig = LaunchConfiguration.parse(arguments: ["LocMockApp"])
        XCTAssertEqual(liveConfig.mode, .live)
    }

    func testResolveBinaryURLPriorityOrder() throws {
        let tempDir = FileManager.default.temporaryDirectory
            .appendingPathComponent("locmock-test-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: tempDir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: tempDir) }

        let envBin = tempDir.appendingPathComponent("env_locmockd")
        let helpersDir = tempDir.appendingPathComponent("App.app/Contents/Helpers", isDirectory: true)
        let helperBin = helpersDir.appendingPathComponent("locmockd")
        let repoBuildDir = tempDir.appendingPathComponent("repo/build", isDirectory: true)
        let buildBin = repoBuildDir.appendingPathComponent("locmockd")

        try FileManager.default.createDirectory(at: helpersDir, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: repoBuildDir, withIntermediateDirectories: true)

        for bin in [envBin, helperBin, buildBin] {
            try Data("#!/bin/sh\n".utf8).write(to: bin)
            try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: bin.path)
        }

        // 1) LOCMOCKD_PATH 最高优先级
        let res1 = SidecarManager.resolveBinaryURL(
            environment: ["LOCMOCKD_PATH": envBin.path],
            bundleURL: tempDir.appendingPathComponent("App.app"),
            resourceURL: nil,
            currentDirectoryPath: tempDir.appendingPathComponent("repo").path,
            sourceFilePath: tempDir.path
        )
        XCTAssertEqual(res1.url?.standardizedFileURL.path, envBin.standardizedFileURL.path)

        // 2) Bundle Helpers 次优先级
        let res2 = SidecarManager.resolveBinaryURL(
            environment: [:],
            bundleURL: tempDir.appendingPathComponent("App.app"),
            resourceURL: nil,
            currentDirectoryPath: tempDir.appendingPathComponent("repo").path,
            sourceFilePath: tempDir.path
        )
        XCTAssertEqual(res2.url?.standardizedFileURL.path, helperBin.standardizedFileURL.path)

        // 3) 开发期 build/locmockd 兜底
        let res3 = SidecarManager.resolveBinaryURL(
            environment: [:],
            bundleURL: tempDir.appendingPathComponent("EmptyBundle.app"),
            resourceURL: nil,
            currentDirectoryPath: tempDir.appendingPathComponent("repo").path,
            sourceFilePath: tempDir.path
        )
        XCTAssertEqual(res3.url?.standardizedFileURL.path, buildBin.standardizedFileURL.path)
    }

    func testRequiresPrivilegedTunnelVersionRange() {
        func makeDevice(iosVersion: String) -> DeviceInfo {
            DeviceInfo(
                udid: "UDID",
                name: "iPhone",
                productType: "iPhone14,2",
                modelName: "iPhone 13 Pro",
                iosVersion: iosVersion,
                batteryLevel: 80,
                connectionType: "usb",
                ready: false,
                simulating: false,
                sessionState: "idle",
                currentLocation: nil,
                healthSteps: []
            )
        }

        XCTAssertFalse(makeDevice(iosVersion: "16.7.2").requiresPrivilegedTunnel)
        XCTAssertTrue(makeDevice(iosVersion: "17.0").requiresPrivilegedTunnel)
        XCTAssertTrue(makeDevice(iosVersion: "17.3").requiresPrivilegedTunnel)
        XCTAssertTrue(makeDevice(iosVersion: "17.3.1").requiresPrivilegedTunnel)
        XCTAssertFalse(makeDevice(iosVersion: "17.4").requiresPrivilegedTunnel)
        XCTAssertFalse(makeDevice(iosVersion: "18.7.8").requiresPrivilegedTunnel)
    }
}
