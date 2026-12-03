import Foundation

/// UI 预览与快照测试静态夹具（用于 --ui-preview-mock 与离屏快照测试）
enum MockFixtures {
    static let defaultHealthStepsReady: [HealthStep] = [
        HealthStep(
            key: "usb_connected",
            title: "USB 物理连接",
            status: "passed",
            progress: 100,
            message: "已通过 USB-C 连接本机",
            actionHint: ""
        ),
        HealthStep(
            key: "paired_trusted",
            title: "设备配对与信任",
            status: "passed",
            progress: 100,
            message: "已完成主机信任配对",
            actionHint: ""
        ),
        HealthStep(
            key: "developer_mode",
            title: "开发者模式",
            status: "passed",
            progress: 100,
            message: "设备已启用开发者模式",
            actionHint: ""
        ),
        HealthStep(
            key: "ddi_mounted",
            title: "开发者镜像 (DDI)",
            status: "passed",
            progress: 100,
            message: "已自动缓存并挂载 Personalized DDI",
            actionHint: ""
        ),
        HealthStep(
            key: "tunnel_ready",
            title: "定位通道就绪",
            status: "passed",
            progress: 100,
            message: "DVT 用户态隧道连接正常",
            actionHint: ""
        )
    ]

    static let healthStepsNeedsPrepare: [HealthStep] = [
        HealthStep(
            key: "usb_connected",
            title: "USB 物理连接",
            status: "passed",
            progress: 100,
            message: "已识别 USB 设备",
            actionHint: ""
        ),
        HealthStep(
            key: "paired_trusted",
            title: "设备配对与信任",
            status: "passed",
            progress: 100,
            message: "已信任当前 Mac",
            actionHint: ""
        ),
        HealthStep(
            key: "developer_mode",
            title: "开发者模式",
            status: "failed",
            progress: 40,
            message: "设备尚未开启开发者模式",
            actionHint: "请在 iPhone「设置 → 隐私与安全性 → 开发者模式」中开启并重启后重试。"
        ),
        HealthStep(
            key: "ddi_mounted",
            title: "开发者镜像 (DDI)",
            status: "pending",
            progress: 0,
            message: "等待前置检查完成",
            actionHint: ""
        ),
        HealthStep(
            key: "tunnel_ready",
            title: "定位通道就绪",
            status: "pending",
            progress: 0,
            message: "等待建立定位隧道",
            actionHint: ""
        )
    ]

    static let simulatingDevice = DeviceInfo(
        udid: "MOCK-IPHONE-16-PRO-0001",
        name: "Vincent 的 iPhone 16 Pro",
        productType: "iPhone17,1",
        modelName: "iPhone 16 Pro",
        iosVersion: "18.4",
        batteryLevel: 88,
        connectionType: "usb",
        ready: true,
        simulating: true,
        sessionState: "active",
        currentLocation: SimulatedLocation(
            name: "北京 · 天安门广场",
            displayCoord: Coordinate(lat: 39.905502, lng: 116.397632),
            wgs84Coord: Coordinate(lat: 39.904105, lng: 116.391390),
            inputCRS: "mapkit",
            autoConverted: true,
            updatedAt: "2026-12-02T06:15:00Z"
        ),
        healthSteps: defaultHealthStepsReady
    )

    static let ios173DeviceNeedsTunnel = DeviceInfo(
        udid: "00008110-0004156934F0401E",
        name: "Frederica",
        productType: "iPhone14,2",
        modelName: "iPhone 13 Pro",
        iosVersion: "17.3",
        batteryLevel: 56,
        connectionType: "usb",
        ready: false,
        simulating: false,
        sessionState: "idle",
        currentLocation: nil,
        healthSteps: [
            HealthStep(
                key: "usb_connected",
                title: "USB 连接检测",
                status: "passed",
                progress: 100,
                message: "已通过 USB 连接设备",
                actionHint: ""
            ),
            HealthStep(
                key: "paired_trusted",
                title: "设备配对与信任",
                status: "passed",
                progress: 100,
                message: "设备配对记录与信任状态有效",
                actionHint: ""
            ),
            HealthStep(
                key: "developer_mode",
                title: "开发者模式",
                status: "passed",
                progress: 100,
                message: "iOS 17.3 开发者模式已开启",
                actionHint: ""
            ),
            HealthStep(
                key: "ddi_mounted",
                title: "开发者磁盘镜像",
                status: "passed",
                progress: 100,
                message: "Personalized DDI 镜像已挂载并校验",
                actionHint: ""
            ),
            HealthStep(
                key: "tunnel_ready",
                title: "安全隧道与定位服务",
                status: "failed",
                progress: 0,
                message: "当前设备为 iOS 17.0–17.3，需要开启管理员内核隧道",
                actionHint: "iOS 17.0–17.3 需开启管理员内核隧道。请点击下方「授权开启 iOS 17.0–17.3 隧道」输入系统密码即可支持。"
            )
        ]
    )

    static let standbyDevice = DeviceInfo(
        udid: "MOCK-IPHONE-15-PRO-0002",
        name: "测试备机 iPhone 15 Pro",
        productType: "iPhone16,1",
        modelName: "iPhone 15 Pro",
        iosVersion: "17.5",
        batteryLevel: 64,
        connectionType: "usb",
        ready: false,
        simulating: false,
        sessionState: "idle",
        currentLocation: nil,
        healthSteps: healthStepsNeedsPrepare
    )

    static let sampleFavorites: [Favorite] = [
        Favorite(
            id: "fav-bj-tiananmen",
            name: "北京 · 天安门广场",
            note: "日常联调标准打卡基准点（中国区自动纠偏）",
            wgs84Coord: Coordinate(lat: 39.904105, lng: 116.391390),
            displayCoord: Coordinate(lat: 39.905502, lng: 116.397632),
            createdAt: "2026-12-01T10:00:00Z"
        ),
        Favorite(
            id: "fav-sh-lujiazui",
            name: "上海 · 陆家嘴中心绿地",
            note: "华东区测试位置，金融街周边打卡",
            wgs84Coord: Coordinate(lat: 31.237705, lng: 121.497118),
            displayCoord: Coordinate(lat: 31.235812, lng: 121.501540),
            createdAt: "2026-12-01T14:30:00Z"
        ),
        Favorite(
            id: "fav-sf-apple",
            name: "Apple Park（库比蒂诺）",
            note: "海外 WGS-84 直通无纠偏验证",
            wgs84Coord: Coordinate(lat: 37.334606, lng: -122.009102),
            displayCoord: Coordinate(lat: 37.334606, lng: -122.009102),
            createdAt: "2026-12-02T03:00:00Z"
        )
    ]

    static let sampleHistory: [HistoryItem] = [
        HistoryItem(
            id: "hist-1",
            name: "北京 · 天安门广场",
            deviceUDID: "MOCK-IPHONE-16-PRO-0001",
            deviceName: "Vincent 的 iPhone 16 Pro",
            wgs84Coord: Coordinate(lat: 39.904105, lng: 116.391390),
            displayCoord: Coordinate(lat: 39.905502, lng: 116.397632),
            usedAt: "2026-12-02T06:15:00Z"
        ),
        HistoryItem(
            id: "hist-2",
            name: "上海 · 东方明珠广播电视塔",
            deviceUDID: "MOCK-IPHONE-16-PRO-0001",
            deviceName: "Vincent 的 iPhone 16 Pro",
            wgs84Coord: Coordinate(lat: 31.241630, lng: 121.495332),
            displayCoord: Coordinate(lat: 31.239696, lng: 121.499763),
            usedAt: "2026-12-02T05:40:00Z"
        )
    ]

    static let pendingSelectionDefault = PendingLocationSelection(
        name: "上海 · 东方明珠广播电视塔",
        displayCoord: Coordinate(lat: 31.239696, lng: 121.499763),
        wgs84Coord: Coordinate(lat: 31.241630, lng: 121.495332),
        inputCRS: .mapkit,
        inChinaMainland: true,
        autoConverted: true
    )

    static let longTextDevice = DeviceInfo(
        udid: "MOCK-LONG-TEXT-UDID-999999999999",
        name: "研发测试用超长名称主力测试机（北京与上海多端同步自动化验证专机）",
        productType: "iPhone17,2",
        modelName: "iPhone 16 Pro Max",
        iosVersion: "18.4.1",
        batteryLevel: 100,
        connectionType: "usb",
        ready: false,
        simulating: true,
        sessionState: "reconnecting",
        currentLocation: SimulatedLocation(
            name: "北京市朝阳区建国门外大街甲1号国贸大厦A座东门主入口定位基准点",
            displayCoord: Coordinate(lat: 39.909604, lng: 116.458643),
            wgs84Coord: Coordinate(lat: 39.908212, lng: 116.452420),
            inputCRS: "mapkit",
            autoConverted: true,
            updatedAt: "2026-12-02T06:15:00Z"
        ),
        healthSteps: healthStepsNeedsPrepare
    )

    static let sessionErrorDevice = DeviceInfo(
        udid: "MOCK-IPHONE-14-PRO-ERR",
        name: "Vincent’s iPhone",
        productType: "iPhone15,2",
        modelName: "iPhone 14 Pro",
        iosVersion: "18.7.8",
        batteryLevel: 68,
        connectionType: "usb",
        ready: true,
        simulating: false,
        sessionState: "error",
        currentLocation: SimulatedLocation(
            name: "北京 · 故宫博物院",
            displayCoord: Coordinate(lat: 39.916345, lng: 116.397155),
            wgs84Coord: Coordinate(lat: 39.914948, lng: 116.390913),
            inputCRS: "mapkit",
            autoConverted: true,
            updatedAt: "2026-12-02T07:20:00Z"
        ),
        healthSteps: defaultHealthStepsReady
    )

    static let sampleSearchResults: [SearchResolvedPlace] = [
        SearchResolvedPlace(
            name: "故宫博物院",
            subtitle: "北京市东城区景山前街4号",
            coordinate: Coordinate(lat: 39.916345, lng: 116.397155)
        ),
        SearchResolvedPlace(
            name: "王府井步行街",
            subtitle: "北京市东城区王府井大街255号",
            coordinate: Coordinate(lat: 39.913820, lng: 116.410680)
        ),
        SearchResolvedPlace(
            name: "北京首都国际机场 T3 航站楼",
            subtitle: "北京市顺义区机场南路（远距离航站楼超长地址测试）",
            coordinate: Coordinate(lat: 40.079857, lng: 116.603112)
        ),
        SearchResolvedPlace(
            name: "北京大兴国际机场",
            subtitle: "北京市大兴区榆垡镇",
            coordinate: Coordinate(lat: 39.509945, lng: 116.410920)
        ),
        SearchResolvedPlace(
            name: "三里屯太古里",
            subtitle: "北京市朝阳区三里屯路19号",
            coordinate: Coordinate(lat: 39.937112, lng: 116.454328)
        ),
        SearchResolvedPlace(
            name: "国家体育场（鸟巢）",
            subtitle: "北京市朝阳区国家体育场南路1号",
            coordinate: Coordinate(lat: 39.992943, lng: 116.396511)
        )
    ]
}
