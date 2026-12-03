import XCTest
@testable import LocMockApp

final class APIModelsTests: XCTestCase {
    func testDecodeDeviceInfoAndSimulatedLocationWithFractionalSeconds() throws {
        let json = """
        {
          "devices": [
            {
              "udid": "00008140-0011223344556677",
              "name": "Vincent iPhone",
              "productType": "iPhone17,1",
              "modelName": "iPhone 16 Pro",
              "iosVersion": "18.4",
              "batteryLevel": 92,
              "connectionType": "usb",
              "ready": true,
              "simulating": true,
              "sessionState": "active",
              "currentLocation": {
                "name": "北京天安门",
                "displayCoord": {"lat": 39.905502, "lng": 116.397632},
                "wgs84Coord": {"lat": 39.904105, "lng": 116.391390},
                "inputCRS": "mapkit",
                "autoConverted": true,
                "updatedAt": "2026-12-02T06:15:30.123456Z"
              },
              "healthSteps": [
                {
                  "key": "usb_connected",
                  "title": "USB 连接",
                  "status": "passed",
                  "progress": 100,
                  "message": "已连接",
                  "actionHint": ""
                }
              ]
            }
          ]
        }
        """.data(using: .utf8)!

        let resp = try JSONDecoder().decode(DevicesResponse.self, from: json)
        XCTAssertEqual(resp.devices.count, 1)
        let dev = resp.devices[0]
        XCTAssertEqual(dev.udid, "00008140-0011223344556677")
        XCTAssertEqual(dev.modelName, "iPhone 16 Pro")
        XCTAssertTrue(dev.ready)
        XCTAssertTrue(dev.simulating)
        XCTAssertEqual(dev.parsedSessionState, .active)
        XCTAssertNotNil(dev.currentLocation?.updatedDate)
        XCTAssertEqual(dev.healthSteps.first?.parsedStatus, .passed)
    }

    func testDecodeNullCurrentLocationAndFavoritesAndHistory() throws {
        let deviceJSON = """
        {
          "device": {
            "udid": "UDID-2",
            "name": "备机",
            "productType": "iPhone16,1",
            "modelName": "iPhone 15 Pro",
            "iosVersion": "17.4",
            "batteryLevel": 50,
            "connectionType": "usb",
            "ready": false,
            "simulating": false,
            "sessionState": "idle",
            "currentLocation": null,
            "healthSteps": []
          }
        }
        """.data(using: .utf8)!
        let deviceResp = try JSONDecoder().decode(DeviceResponse.self, from: deviceJSON)
        XCTAssertNil(deviceResp.device.currentLocation)
        XCTAssertEqual(deviceResp.device.parsedSessionState, .idle)

        let favJSON = """
        {
          "favorites": [
            {
              "id": "fav-1",
              "name": "陆家嘴",
              "note": "上海打卡",
              "wgs84Coord": {"lat": 31.237705, "lng": 121.497118},
              "displayCoord": {"lat": 31.235812, "lng": 121.501540},
              "createdAt": "2026-12-02T05:00:00Z"
            }
          ]
        }
        """.data(using: .utf8)!
        let favResp = try JSONDecoder().decode(FavoritesResponse.self, from: favJSON)
        XCTAssertEqual(favResp.favorites.first?.id, "fav-1")
        XCTAssertNotNil(favResp.favorites.first?.createdDate)

        let histJSON = """
        {
          "history": [
            {
              "id": "hist-1",
              "name": "Apple Park",
              "deviceUDID": "UDID-2",
              "deviceName": "备机",
              "wgs84Coord": {"lat": 37.334606, "lng": -122.009102},
              "displayCoord": {"lat": 37.334606, "lng": -122.009102},
              "usedAt": "2026-12-02T05:10:00Z"
            }
          ]
        }
        """.data(using: .utf8)!
        let histResp = try JSONDecoder().decode(HistoryResponse.self, from: histJSON)
        XCTAssertEqual(histResp.history.first?.deviceUDID, "UDID-2")
        XCTAssertNotNil(histResp.history.first?.usedDate)
    }

    func testParseSSEEvents() {
        let devicesEvent = SidecarClient.parseSSEEvent(
            name: "devices",
            data: #"{"devices":[]}"#
        )
        XCTAssertEqual(devicesEvent, .devices([]))

        let hbEvent = SidecarClient.parseSSEEvent(name: "heartbeat", data: "{}")
        XCTAssertEqual(hbEvent, .heartbeat)

        let healthEvent = SidecarClient.parseSSEEvent(
            name: "health_progress",
            data: #"{"udid":"u1","step":{"key":"ddi_mounted","title":"DDI","status":"running","progress":60,"message":"挂载中","actionHint":""}}"#
        )
        if case .healthProgress(let udid, let step, _) = healthEvent {
            XCTAssertEqual(udid, "u1")
            XCTAssertEqual(step?.progress, 60)
        } else {
            XCTFail("期望解析为 healthProgress 事件")
        }
    }

    func testCoordinateTextParser() {
        let normal = CoordinateTextParser.parse("39.9042, 116.4074")
        XCTAssertEqual(normal?.coordinate, Coordinate(lat: 39.9042, lng: 116.4074))
        XCTAssertEqual(normal?.swappedLngLat, false)

        let chineseComma = CoordinateTextParser.parse("31.2304，121.4737")
        XCTAssertEqual(chineseComma?.coordinate, Coordinate(lat: 31.2304, lng: 121.4737))

        let swapped = CoordinateTextParser.parse("116.4074, 39.9042")
        XCTAssertEqual(swapped?.coordinate, Coordinate(lat: 39.9042, lng: 116.4074))
        XCTAssertEqual(swapped?.swappedLngLat, true)

        XCTAssertNil(CoordinateTextParser.parse("北京市朝阳区10号2栋"))
        XCTAssertNil(CoordinateTextParser.parse("10 20"))
    }

    func testPreviewCoordConverterChinaVsOverseas() {
        let beijing = PreviewCoordConverter.convertPreview(
            lat: 39.905502,
            lng: 116.397632,
            crs: .mapkit,
            autoConvertCN: true
        )
        XCTAssertTrue(beijing.inChinaMainland)
        XCTAssertTrue(beijing.autoConverted)
        XCTAssertNotEqual(beijing.wgs84.lat, beijing.mapkit.lat)

        let sanFrancisco = PreviewCoordConverter.convertPreview(
            lat: 37.7749,
            lng: -122.4194,
            crs: .mapkit,
            autoConvertCN: true
        )
        XCTAssertFalse(sanFrancisco.inChinaMainland)
        XCTAssertFalse(sanFrancisco.autoConverted)
        XCTAssertEqual(sanFrancisco.wgs84, sanFrancisco.mapkit)
    }
}
