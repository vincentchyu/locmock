package driver

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/Masterminds/semver"
	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/tunnel"
	"github.com/vincentchyu/locmock/internal/model"
)

type fakeLocationSession struct {
	mu           sync.Mutex
	updates      []model.Coordinate
	stopCalled   bool
	closeCalled  bool
	pingErr      error
	updateErr    error
	stopErr      error
	versionMajor int64
}

func (f *fakeLocationSession) UpdateLocation(_ context.Context, wgs84 model.Coordinate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return f.updateErr
	}
	f.updates = append(f.updates, wgs84)
	return nil
}

func (f *fakeLocationSession) StopLocation(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalled = true
	return f.stopErr
}

func (f *fakeLocationSession) Ping(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pingErr
}

func (f *fakeLocationSession) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closeCalled = true
	return nil
}

type fakeDeviceRecord struct {
	entry         ios.DeviceEntry
	paired        bool
	pairWillFix   bool
	values        ios.AllValuesType
	valuesErr     error
	battery       int
	batteryErr    error
	devMode       bool
	devModeErr    error
	revealCalled  bool
	ddiMounted    bool
	ddiMountErr   error
	downloadPath  string
	downloadErr   error
	mountErr      error
	tunnelReady   bool
	tunnelErr     error
	tunnelEnsured bool
	rsdAttached   bool
}

type fakeIOSBackend struct {
	mu               sync.Mutex
	devices          map[string]*fakeDeviceRecord
	listErr          error
	downloadCalls    []string
	mountCalls       []string
	tunnelCalls      []string
	invalidateCalls  []string
	openedVersion    *semver.Version
	openedWithRsd    bool
	returnedSession  LocationSession
	openSessionError error
}

func newFakeBackend(records ...*fakeDeviceRecord) *fakeIOSBackend {
	m := make(map[string]*fakeDeviceRecord, len(records))
	for _, r := range records {
		m[r.entry.Properties.SerialNumber] = r
	}
	return &fakeIOSBackend{devices: m}
}

func (b *fakeIOSBackend) ListUSBDevices(_ context.Context) ([]ios.DeviceEntry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listErr != nil {
		return nil, b.listErr
	}
	out := make([]ios.DeviceEntry, 0, len(b.devices))
	for _, rec := range b.devices {
		out = append(out, rec.entry)
	}
	return out, nil
}

func (b *fakeIOSBackend) CheckPairAndTrust(device ios.DeviceEntry) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return ErrDeviceNotFound
	}
	if !rec.paired {
		return errors.New("ReadPair failed with errorcode '1', is the device paired?")
	}
	return nil
}

func (b *fakeIOSBackend) PairDevice(device ios.DeviceEntry) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return ErrDeviceNotFound
	}
	if rec.pairWillFix {
		rec.paired = true
		return nil
	}
	return ios.ErrDeviceLockedPairingDeferred
}

func (b *fakeIOSBackend) GetDeviceValues(device ios.DeviceEntry) (ios.AllValuesType, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return ios.AllValuesType{}, ErrDeviceNotFound
	}
	if rec.valuesErr != nil {
		return ios.AllValuesType{}, rec.valuesErr
	}
	return rec.values, nil
}

func (b *fakeIOSBackend) GetBatteryLevel(device ios.DeviceEntry) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return 0, ErrDeviceNotFound
	}
	if rec.batteryErr != nil {
		return 0, rec.batteryErr
	}
	return rec.battery, nil
}

func (b *fakeIOSBackend) IsDevModeEnabled(device ios.DeviceEntry) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return false, ErrDeviceNotFound
	}
	if rec.devModeErr != nil {
		return false, rec.devModeErr
	}
	return rec.devMode, nil
}

func (b *fakeIOSBackend) RevealDevMode(device ios.DeviceEntry) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if rec, ok := b.devices[device.Properties.SerialNumber]; ok {
		rec.revealCalled = true
	}
	return nil
}

func (b *fakeIOSBackend) IsDDIMounted(device ios.DeviceEntry, _ *semver.Version) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return false, ErrDeviceNotFound
	}
	if rec.ddiMountErr != nil {
		return false, rec.ddiMountErr
	}
	return rec.ddiMounted, nil
}

func (b *fakeIOSBackend) DownloadAndCacheDDI(device ios.DeviceEntry, cacheDir string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.downloadCalls = append(b.downloadCalls, cacheDir)
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return "", ErrDeviceNotFound
	}
	if rec.downloadErr != nil {
		return "", rec.downloadErr
	}
	if rec.downloadPath != "" {
		return rec.downloadPath, nil
	}
	return cacheDir + "/ddi/Restore", nil
}

func (b *fakeIOSBackend) MountDDI(device ios.DeviceEntry, imagePath string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.mountCalls = append(b.mountCalls, imagePath)
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return ErrDeviceNotFound
	}
	if rec.mountErr != nil {
		return rec.mountErr
	}
	rec.ddiMounted = true
	return nil
}

func (b *fakeIOSBackend) CheckTunnelReady(_ context.Context, device ios.DeviceEntry, version *semver.Version) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return ErrDeviceNotFound
	}
	if !requiresTunnel(version) {
		return nil
	}
	if rec.tunnelReady {
		return nil
	}
	if !supportsUserspaceTunnel(version) {
		return ErrIOS170To173UnsupportedUserspaceTunnel
	}
	if rec.tunnelErr != nil {
		return rec.tunnelErr
	}
	return ErrTunnelNotEstablished
}

func (b *fakeIOSBackend) GetOrEnsureTunnel(_ context.Context, device ios.DeviceEntry, version *semver.Version) (ios.DeviceEntry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tunnelCalls = append(b.tunnelCalls, device.Properties.SerialNumber)
	rec, ok := b.devices[device.Properties.SerialNumber]
	if !ok {
		return ios.DeviceEntry{}, ErrDeviceNotFound
	}
	if !requiresTunnel(version) {
		return device, nil
	}
	if !supportsUserspaceTunnel(version) && !rec.tunnelReady {
		return ios.DeviceEntry{}, ErrIOS170To173UnsupportedUserspaceTunnel
	}
	if rec.tunnelErr != nil {
		return ios.DeviceEntry{}, rec.tunnelErr
	}
	rec.tunnelReady = true
	rec.tunnelEnsured = true
	enhanced := device
	enhanced.Address = "fd00::1"
	enhanced.UserspaceTUN = true
	enhanced.UserspaceTUNHost = userspaceTUNHost
	enhanced.UserspaceTUNPort = 61234
	enhanced.Rsd = ios.RsdHandshakeResponse{
		Udid: device.Properties.SerialNumber,
		Services: map[string]ios.RsdServiceEntry{
			dvtServiceNameRsd: {Port: 50001},
		},
	}
	return enhanced, nil
}

func (b *fakeIOSBackend) InvalidateTunnel(udid string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.invalidateCalls = append(b.invalidateCalls, udid)
	if rec, ok := b.devices[udid]; ok {
		rec.tunnelReady = false
	}
}

func (b *fakeIOSBackend) OpenLocationSession(_ context.Context, device ios.DeviceEntry, version *semver.Version) (LocationSession, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.openedVersion = version
	b.openedWithRsd = device.SupportsRsd()
	if b.openSessionError != nil {
		return nil, b.openSessionError
	}
	if b.returnedSession != nil {
		return b.returnedSession, nil
	}
	return &fakeLocationSession{versionMajor: version.Major()}, nil
}

func TestRealDriverRegisteredInInit(t *testing.T) {
	drv, err := NewRealDriver("/tmp/test-ddi-cache")
	if err != nil {
		t.Fatalf("期望真实驱动已通过 init() 注册，但返回错误: %v", err)
	}
	if drv.Name() != "go-ios" {
		t.Fatalf("期望驱动名称为 go-ios，实际为 %q", drv.Name())
	}
}

func TestMapProductType(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"iPhone17,1", "iPhone 16 Pro"},
		{"iPhone17,2", "iPhone 16 Pro Max"},
		{"iPhone17,3", "iPhone 16"},
		{"iPhone17,4", "iPhone 16 Plus"},
		{"iPhone17,5", "iPhone 16e"},
		{"iPhone16,1", "iPhone 15 Pro"},
		{"iPhone15,2", "iPhone 14 Pro"},
		{"iPhone14,5", "iPhone 13"},
		{"iPhone14,6", "iPhone SE (第 3 代)"},
		{"iPhone99,9", "iPhone99,9"},
		{"  ", "Apple 设备"},
	}

	for _, tc := range cases {
		if got := MapProductType(tc.input); got != tc.want {
			t.Errorf("MapProductType(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestVersionRoutingHelpers(t *testing.T) {
	cases := []struct {
		ver              string
		wantNeedTunnel   bool
		wantUserspaceTUN bool
	}{
		{"15.8", false, false},
		{"16.6", false, false},
		{"17.0", true, false},
		{"17.3.1", true, false},
		{"17.4", true, true},
		{"17.4.1", true, true},
		{"18.4", true, true},
		{"26.0", true, true},
	}

	for _, tc := range cases {
		v, err := parseIOSVersion(tc.ver)
		if err != nil {
			t.Fatalf("parseIOSVersion(%q) 失败: %v", tc.ver, err)
		}
		if got := requiresTunnel(v); got != tc.wantNeedTunnel {
			t.Errorf("requiresTunnel(%s) = %v, want %v", tc.ver, got, tc.wantNeedTunnel)
		}
		if got := supportsUserspaceTunnel(v); got != tc.wantUserspaceTUN {
			t.Errorf("supportsUserspaceTunnel(%s) = %v, want %v", tc.ver, got, tc.wantUserspaceTUN)
		}
	}
}

func TestListDevicesSnapshot(t *testing.T) {
	trustedRec := &fakeDeviceRecord{
		entry: ios.DeviceEntry{
			DeviceID: 1,
			Properties: ios.DeviceProperties{
				SerialNumber:   "UDID-16PRO",
				ConnectionType: "USB",
			},
		},
		paired:  true,
		battery: 88,
		devMode: true,
		values: ios.AllValuesType{
			DeviceName:     "Vincent 的 iPhone",
			ProductType:    "iPhone17,1",
			ProductVersion: "18.4",
		},
	}
	untrustedRec := &fakeDeviceRecord{
		entry: ios.DeviceEntry{
			DeviceID: 2,
			Properties: ios.DeviceProperties{
				SerialNumber:   "UDID-UNTRUSTED",
				ConnectionType: "USB",
			},
		},
		paired: false,
	}

	drv := newGoIOSDriverWithBackend("/tmp/ddi", newFakeBackend(trustedRec, untrustedRec))
	devs, err := drv.ListDevices(context.Background())
	if err != nil {
		t.Fatalf("ListDevices 失败: %v", err)
	}
	if len(devs) != 2 {
		t.Fatalf("期望 2 台设备，实际 %d", len(devs))
	}

	var trusted, untrusted *model.DeviceInfo
	for i := range devs {
		switch devs[i].UDID {
		case "UDID-16PRO":
			trusted = &devs[i]
		case "UDID-UNTRUSTED":
			untrusted = &devs[i]
		}
	}
	if trusted == nil || untrusted == nil {
		t.Fatalf("设备列表未包含预期 UDID: %+v", devs)
	}
	if trusted.ModelName != "iPhone 16 Pro" || trusted.BatteryLevel != 88 || trusted.IOSVersion != "18.4" {
		t.Fatalf("已信任设备字段映射异常: %+v", trusted)
	}
	if trusted.Ready {
		t.Fatalf("未挂载 DDI 与未建隧道前 Ready 应为 false")
	}
	if untrusted.Name != "iPhone (未信任)" || untrusted.HealthSteps[1].Status != model.StepStatusFailed {
		t.Fatalf("未信任设备降级信息异常: %+v", untrusted)
	}
}

func TestHealthStateMachineAndPrepareFlows(t *testing.T) {
	t.Run("设备未插线导致 usb_connected 失败", func(t *testing.T) {
		drv := newGoIOSDriverWithBackend("/tmp/ddi", newFakeBackend())
		steps, err := drv.InspectHealth(context.Background(), "MISSING-UDID", nil)
		if err != nil {
			t.Fatalf("InspectHealth 设备未找到应返回带失败步骤的列表而非系统错误: %v", err)
		}
		if steps[0].Status != model.StepStatusFailed || steps[0].ActionHint == "" {
			t.Fatalf("期望第一步 usb_connected 失败并给出中文提示，实际: %+v", steps[0])
		}
		if steps[1].Status != model.StepStatusPending {
			t.Fatalf("后续步骤应保持 pending，实际: %+v", steps[1])
		}
	})

	t.Run("iOS 15.8 跳过开发者模式与隧道，Prepare 自动缓存并挂载静态 DDI", func(t *testing.T) {
		rec := &fakeDeviceRecord{
			entry: ios.DeviceEntry{
				DeviceID: 1,
				Properties: ios.DeviceProperties{
					SerialNumber:   "UDID-IOS15",
					ConnectionType: "USB",
				},
			},
			paired: true,
			values: ios.AllValuesType{
				DeviceName:     "iPhone 13",
				ProductType:    "iPhone14,5",
				ProductVersion: "15.8",
			},
		}
		backend := newFakeBackend(rec)
		cacheDir := t.TempDir()
		drv := newGoIOSDriverWithBackend(cacheDir, backend)

		// 只读体检时应停在 ddi_mounted 失败
		inspectSteps, err := drv.InspectHealth(context.Background(), "UDID-IOS15", nil)
		if err != nil {
			t.Fatalf("InspectHealth 返回异常: %v", err)
		}
		if inspectSteps[2].Status != model.StepStatusPassed || inspectSteps[3].Status != model.StepStatusFailed {
			t.Fatalf("iOS 15.8 只读体检状态异常: devMode=%+v, ddi=%+v", inspectSteps[2], inspectSteps[3])
		}

		// Prepare 自动下载并挂载 DDI 且跳过隧道，同时测试进度回调
		var callbacks []model.HealthStep
		prepSteps, err := drv.Prepare(context.Background(), "UDID-IOS15", func(step model.HealthStep, _ []model.HealthStep) {
			callbacks = append(callbacks, step)
		})
		if err != nil {
			t.Fatalf("Prepare 应成功，实际报错: %v", err)
		}
		if !model.AllHealthStepsPassed(prepSteps) {
			t.Fatalf("期望 5 步全部 passed，实际: %+v", prepSteps)
		}
		if len(backend.downloadCalls) != 1 || backend.downloadCalls[0] != cacheDir {
			t.Fatalf("DDI 应缓存到指定 ddiCacheDir=%q，实际调用: %v", cacheDir, backend.downloadCalls)
		}
		if len(backend.tunnelCalls) != 0 {
			t.Fatalf("iOS 15.8 不应触发隧道建立，实际调用: %v", backend.tunnelCalls)
		}
		if len(callbacks) < 5 {
			t.Fatalf("期望收到实时进度回调，实际仅收到 %d 次", len(callbacks))
		}
	})

	t.Run("iOS 18.4 一键准备自动挂载 Personalized DDI 并启动免 sudo 用户态隧道", func(t *testing.T) {
		rec := &fakeDeviceRecord{
			entry: ios.DeviceEntry{
				DeviceID: 2,
				Properties: ios.DeviceProperties{
					SerialNumber:   "UDID-IOS18",
					ConnectionType: "USB",
				},
			},
			paired:  true,
			devMode: true,
			values: ios.AllValuesType{
				DeviceName:     "iPhone 16 Pro",
				ProductType:    "iPhone17,1",
				ProductVersion: "18.4",
			},
		}
		backend := newFakeBackend(rec)
		drv := newGoIOSDriverWithBackend(t.TempDir(), backend)

		steps, err := drv.Prepare(context.Background(), "UDID-IOS18", nil)
		if err != nil {
			t.Fatalf("iOS 18.4 Prepare 失败: %v", err)
		}
		if !model.AllHealthStepsPassed(steps) {
			t.Fatalf("期望 5 步全部通过，实际: %+v", steps)
		}
		if !rec.tunnelEnsured || len(backend.tunnelCalls) != 1 {
			t.Fatalf("期望已建立免 sudo 用户态隧道")
		}
	})

	t.Run("iOS 17.0-17.3 不支持免 sudo 用户态隧道时返回清晰中文 actionHint", func(t *testing.T) {
		rec := &fakeDeviceRecord{
			entry: ios.DeviceEntry{
				DeviceID: 3,
				Properties: ios.DeviceProperties{
					SerialNumber:   "UDID-IOS172",
					ConnectionType: "USB",
				},
			},
			paired:     true,
			devMode:    true,
			ddiMounted: true,
			values: ios.AllValuesType{
				DeviceName:     "iPhone 15 Pro",
				ProductType:    "iPhone16,1",
				ProductVersion: "17.2",
			},
		}
		backend := newFakeBackend(rec)
		drv := newGoIOSDriverWithBackend(t.TempDir(), backend)

		steps, err := drv.Prepare(context.Background(), "UDID-IOS172", nil)
		if !errors.Is(err, ErrIOS170To173UnsupportedUserspaceTunnel) {
			t.Fatalf("期望返回 ErrIOS170To173UnsupportedUserspaceTunnel，实际: %v", err)
		}
		tunnelStep := steps[4]
		if tunnelStep.Status != model.StepStatusFailed {
			t.Fatalf("期望 tunnel_ready 失败，实际: %+v", tunnelStep)
		}
		if !strings.Contains(tunnelStep.ActionHint, "17.4") || !strings.Contains(tunnelStep.ActionHint, "sudo") {
			t.Fatalf("期望 actionHint 包含升级 17.4+ 与 sudo 替代指引，实际: %q", tunnelStep.ActionHint)
		}
	})

	t.Run("iOS 16+ 未开启开发者模式时 Prepare 调用 RevealDevMode 并给出开启指引", func(t *testing.T) {
		rec := &fakeDeviceRecord{
			entry: ios.DeviceEntry{
				DeviceID: 4,
				Properties: ios.DeviceProperties{
					SerialNumber:   "UDID-NODEVMODE",
					ConnectionType: "USB",
				},
			},
			paired:  true,
			devMode: false,
			values: ios.AllValuesType{
				DeviceName:     "iPhone 15",
				ProductType:    "iPhone15,4",
				ProductVersion: "17.5",
			},
		}
		backend := newFakeBackend(rec)
		drv := newGoIOSDriverWithBackend(t.TempDir(), backend)

		steps, err := drv.Prepare(context.Background(), "UDID-NODEVMODE", nil)
		if err == nil {
			t.Fatalf("未开启开发者模式时 Prepare 应返回错误")
		}
		if !rec.revealCalled {
			t.Fatalf("Prepare 应调用 RevealDevMode 激活系统设置里的开发者模式菜单")
		}
		if steps[2].Status != model.StepStatusFailed || !strings.Contains(steps[2].ActionHint, "隐私与安全性") {
			t.Fatalf("开发者模式引导文案异常: %+v", steps[2])
		}
	})
}

func TestStartSessionVersionRouting(t *testing.T) {
	t.Run("iOS <= 16 直连 simlocation 路径不经过隧道", func(t *testing.T) {
		rec := &fakeDeviceRecord{
			entry: ios.DeviceEntry{
				DeviceID: 1,
				Properties: ios.DeviceProperties{
					SerialNumber:   "UDID-16",
					ConnectionType: "USB",
				},
			},
			paired:     true,
			devMode:    true,
			ddiMounted: true,
			values: ios.AllValuesType{
				ProductType:    "iPhone14,5",
				ProductVersion: "16.6",
			},
		}
		backend := newFakeBackend(rec)
		drv := newGoIOSDriverWithBackend(t.TempDir(), backend)

		sess, err := drv.StartSession(context.Background(), "UDID-16")
		if err != nil {
			t.Fatalf("StartSession 失败: %v", err)
		}
		defer sess.Close()

		if backend.openedWithRsd {
			t.Fatalf("iOS 16.6 不应通过 RSD 隧道打开会话")
		}
		if len(backend.tunnelCalls) != 0 {
			t.Fatalf("iOS 16.6 不应调用 GetOrEnsureTunnel")
		}
	})

	t.Run("iOS 17+ 自动经由隧道和 RSD 打开 DVT 会话", func(t *testing.T) {
		rec := &fakeDeviceRecord{
			entry: ios.DeviceEntry{
				DeviceID: 2,
				Properties: ios.DeviceProperties{
					SerialNumber:   "UDID-18",
					ConnectionType: "USB",
				},
			},
			paired:     true,
			devMode:    true,
			ddiMounted: true,
			values: ios.AllValuesType{
				ProductType:    "iPhone17,1",
				ProductVersion: "18.4",
			},
		}
		backend := newFakeBackend(rec)
		drv := newGoIOSDriverWithBackend(t.TempDir(), backend)

		sess, err := drv.StartSession(context.Background(), "UDID-18")
		if err != nil {
			t.Fatalf("StartSession 失败: %v", err)
		}
		defer sess.Close()

		if !backend.openedWithRsd {
			t.Fatalf("iOS 18.4 必须经由 RSD 隧道打开 DVT 会话")
		}
		if err := sess.UpdateLocation(context.Background(), model.Coordinate{Lat: 39.9042, Lng: 116.4074}); err != nil {
			t.Fatalf("UpdateLocation 失败: %v", err)
		}
		if err := sess.StopLocation(context.Background()); err != nil {
			t.Fatalf("StopLocation 失败: %v", err)
		}
	})
}

func TestTranslateError(t *testing.T) {
	cases := []struct {
		name         string
		err          error
		wantMsgPart  string
		wantHintPart string
	}{
		{
			name:         "17.0-17.3 不支持 userspace tunnel",
			err:          ErrIOS170To173UnsupportedUserspaceTunnel,
			wantMsgPart:  "17.0–17.3",
			wantHintPart: "17.4",
		},
		{
			name:         "外部内核隧道握手建连中",
			err:          ErrExternalTunnelPending,
			wantMsgPart:  "握手建连",
			wantHintPart: "重试",
		},
		{
			name:         "外部隧道已通但 RSD/DVT 不可用",
			err:          ErrExternalTunnelRSDUnavailable,
			wantMsgPart:  "DVT 定位服务失败",
			wantHintPart: "开发者磁盘镜像",
		},
		{
			name:         "锁屏延迟配对",
			err:          ios.ErrDeviceLockedPairingDeferred,
			wantMsgPart:  "锁屏",
			wantHintPart: "信任此电脑",
		},
		{
			name:         "PasswordProtected",
			err:          errors.New("lockdown returned PasswordProtected"),
			wantMsgPart:  "锁屏",
			wantHintPart: "解锁",
		},
		{
			name:         "Apple TSS 签名失败",
			err:          errors.New("MountImage: failed to get signature from Apple"),
			wantMsgPart:  "签名",
			wantHintPart: "Apple TSS",
		},
		{
			name:         "DDI 下载失败",
			err:          errors.New("downloadFile: unexpected status code 502"),
			wantMsgPart:  "下载",
			wantHintPart: "网络",
		},
		{
			name:         "RSD 服务缺失",
			err:          errors.New("service 'com.apple.instruments.dtservicehub' is not available in RSD"),
			wantMsgPart:  "DVT",
			wantHintPart: "开发者磁盘镜像",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, hint := TranslateError(tc.err)
			if !strings.Contains(msg, tc.wantMsgPart) {
				t.Errorf("msg = %q, 不包含 %q", msg, tc.wantMsgPart)
			}
			if !strings.Contains(hint, tc.wantHintPart) {
				t.Errorf("hint = %q, 不包含 %q", hint, tc.wantHintPart)
			}
		})
	}
}

func TestTunnelManagerVersionChecks(t *testing.T) {
	mgr := newGoIOSTunnelManager()
	mgr.isAgentRunning = func() bool { return false }
	mgr.tunnelInfoForDevice = func(_, _ string, _ int) (tunnel.Tunnel, error) {
		return tunnel.Tunnel{}, tunnel.ErrTunnelNotFound
	}
	dev := ios.DeviceEntry{Properties: ios.DeviceProperties{SerialNumber: "UDID-TEST"}}

	if err := mgr.CheckTunnelReady(context.Background(), dev, semver.MustParse("16.5.0")); err != nil {
		t.Fatalf("iOS 16.5 不应需要隧道，但返回: %v", err)
	}

	err172 := mgr.CheckTunnelReady(context.Background(), dev, semver.MustParse("17.2.0"))
	if !errors.Is(err172, ErrIOS170To173UnsupportedUserspaceTunnel) {
		t.Fatalf("iOS 17.2 期望返回 ErrIOS170To173UnsupportedUserspaceTunnel，实际: %v", err172)
	}

	err184 := mgr.CheckTunnelReady(context.Background(), dev, semver.MustParse("18.4.0"))
	if !errors.Is(err184, ErrTunnelNotEstablished) {
		t.Fatalf("iOS 18.4 未建隧道时期望返回 ErrTunnelNotEstablished，实际: %v", err184)
	}

	// 验证 Invalidate 与 CloseAll 不会 panic 且线程安全
	mgr.Invalidate("UDID-TEST")
	if err := mgr.CloseAll(); err != nil {
		t.Fatalf("CloseAll 返回意外错误: %v", err)
	}
}
