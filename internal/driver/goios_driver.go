package driver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/Masterminds/semver"
	"github.com/danielpaulus/go-ios/ios"
	dtx "github.com/danielpaulus/go-ios/ios/dtx_codec"
	"github.com/danielpaulus/go-ios/ios/simlocation"
	"github.com/vincentchyu/locmock/internal/model"
)

const (
	realDriverName            = "go-ios"
	locationSimServiceChannel = "com.apple.instruments.server.services.LocationSimulation"
)

func init() {
	// 将 go-ios 内部日志重定向至 stderr，避免干扰 locmockd stdout 首行 JSON 握手输出。
	ios.SetLogger(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	RegisterRealDriver(NewGoIOSDriver)
}

var (
	// ErrDeviceNotFound 表示在当前 USB 设备列表中未找到指定 UDID 的设备。
	ErrDeviceNotFound = errors.New("未找到指定的 USB iOS 设备")
	// ErrSessionClosed 表示定位模拟会话已关闭。
	ErrSessionClosed = errors.New("定位模拟会话已关闭")
	// ErrDeviceLockedOrUntrusted 表示设备尚未解锁或未点击信任此电脑。
	ErrDeviceLockedOrUntrusted = errors.New("设备未解锁或尚未信任此电脑")
)

// productTypeNames 将 Apple ProductType 标识映射为易读机型名称。
var productTypeNames = map[string]string{
	// iPhone 16 系列
	"iPhone17,1": "iPhone 16 Pro",
	"iPhone17,2": "iPhone 16 Pro Max",
	"iPhone17,3": "iPhone 16",
	"iPhone17,4": "iPhone 16 Plus",
	"iPhone17,5": "iPhone 16e",
	// iPhone 15 系列
	"iPhone15,4": "iPhone 15",
	"iPhone15,5": "iPhone 15 Plus",
	"iPhone16,1": "iPhone 15 Pro",
	"iPhone16,2": "iPhone 15 Pro Max",
	// iPhone 14 系列
	"iPhone14,7": "iPhone 14",
	"iPhone14,8": "iPhone 14 Plus",
	"iPhone15,2": "iPhone 14 Pro",
	"iPhone15,3": "iPhone 14 Pro Max",
	// iPhone 13 与 SE3 系列
	"iPhone14,2": "iPhone 13 Pro",
	"iPhone14,3": "iPhone 13 Pro Max",
	"iPhone14,4": "iPhone 13 mini",
	"iPhone14,5": "iPhone 13",
	"iPhone14,6": "iPhone SE (第 3 代)",
	// iPhone 12 系列
	"iPhone13,1": "iPhone 12 mini",
	"iPhone13,2": "iPhone 12",
	"iPhone13,3": "iPhone 12 Pro",
	"iPhone13,4": "iPhone 12 Pro Max",
	// iPhone 11 与 SE2 系列
	"iPhone12,1": "iPhone 11",
	"iPhone12,3": "iPhone 11 Pro",
	"iPhone12,5": "iPhone 11 Pro Max",
	"iPhone12,8": "iPhone SE (第 2 代)",
	// iPhone XS / XR / X 系列
	"iPhone11,2": "iPhone XS",
	"iPhone11,4": "iPhone XS Max",
	"iPhone11,6": "iPhone XS Max",
	"iPhone11,8": "iPhone XR",
	"iPhone10,3": "iPhone X",
	"iPhone10,6": "iPhone X",
	// 常见 iPad 系列
	"iPad13,18": "iPad (第 10 代)",
	"iPad13,19": "iPad (第 10 代)",
	"iPad14,1":  "iPad mini (第 6 代)",
	"iPad14,2":  "iPad mini (第 6 代)",
	"iPad16,1":  "iPad mini (A17 Pro)",
	"iPad16,2":  "iPad mini (A17 Pro)",
	"iPad14,8":  "iPad Air 11-inch (M2)",
	"iPad14,9":  "iPad Air 11-inch (M2)",
	"iPad14,10": "iPad Air 13-inch (M2)",
	"iPad14,11": "iPad Air 13-inch (M2)",
	"iPad16,3":  "iPad Pro 11-inch (M4)",
	"iPad16,4":  "iPad Pro 11-inch (M4)",
	"iPad16,5":  "iPad Pro 13-inch (M4)",
	"iPad16,6":  "iPad Pro 13-inch (M4)",
}

// MapProductType 将原始 ProductType 转换为友好的设备型号名称。
func MapProductType(productType string) string {
	trimmed := strings.TrimSpace(productType)
	if trimmed == "" {
		return "Apple 设备"
	}
	if name, ok := productTypeNames[trimmed]; ok {
		return name
	}
	return trimmed
}

// iosBackend 抽象底层 USB 设备通信、DDI 管理、隧道管理与定位通道建立，便于单元测试替换。
type iosBackend interface {
	ListUSBDevices(ctx context.Context) ([]ios.DeviceEntry, error)
	CheckPairAndTrust(device ios.DeviceEntry) error
	PairDevice(device ios.DeviceEntry) error
	GetDeviceValues(device ios.DeviceEntry) (ios.AllValuesType, error)
	GetBatteryLevel(device ios.DeviceEntry) (int, error)
	IsDevModeEnabled(device ios.DeviceEntry) (bool, error)
	RevealDevMode(device ios.DeviceEntry) error
	IsDDIMounted(device ios.DeviceEntry, version *semver.Version) (bool, error)
	DownloadAndCacheDDI(device ios.DeviceEntry, cacheDir string) (string, error)
	MountDDI(device ios.DeviceEntry, imagePath string) error
	CheckTunnelReady(ctx context.Context, device ios.DeviceEntry, version *semver.Version) error
	GetOrEnsureTunnel(ctx context.Context, device ios.DeviceEntry, version *semver.Version) (ios.DeviceEntry, error)
	InvalidateTunnel(udid string)
	OpenLocationSession(ctx context.Context, device ios.DeviceEntry, version *semver.Version) (LocationSession, error)
}

// GoIOSDriver 基于 github.com/danielpaulus/go-ios 实现真实 iOS USB 设备驱动。
type GoIOSDriver struct {
	ddiCacheDir string
	backend     iosBackend
}

// NewGoIOSDriver 创建面向真实 iOS USB 设备的驱动实例。
func NewGoIOSDriver(ddiCacheDir string) DeviceDriver {
	tunnelMgr := newGoIOSTunnelManager()
	backend := &realIOSBackend{
		ddi:    realDDIOps{},
		tunnel: tunnelMgr,
	}
	return newGoIOSDriverWithBackend(ddiCacheDir, backend)
}

func newGoIOSDriverWithBackend(ddiCacheDir string, backend iosBackend) *GoIOSDriver {
	return &GoIOSDriver{
		ddiCacheDir: ddiCacheDir,
		backend:     backend,
	}
}

// Name 返回驱动标识名称。
func (d *GoIOSDriver) Name() string {
	return realDriverName
}

// ListDevices 枚举当前通过 USB 连接的真实 iOS 设备并读取其状态快照。
func (d *GoIOSDriver) ListDevices(ctx context.Context) ([]model.DeviceInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	entries, err := d.backend.ListUSBDevices(ctx)
	if err != nil {
		msg, _ := TranslateError(err)
		return nil, fmt.Errorf("%s: %w", msg, err)
	}

	devices := make([]model.DeviceInfo, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		devices = append(devices, d.inspectDeviceSnapshot(ctx, entry))
	}
	return devices, nil
}

// InspectHealth 对指定设备执行只读 5 步健康体检并触发进度回调。
func (d *GoIOSDriver) InspectHealth(ctx context.Context, udid string, onProgress ProgressCallback) ([]model.HealthStep, error) {
	steps, err := d.runHealthFlow(ctx, udid, false, onProgress)
	if len(steps) == 0 && err != nil {
		return nil, err
	}
	return steps, nil
}

// Prepare 对指定设备执行自动准备流程（配对引导、开发者模式、DDI 下载缓存与挂载、免 sudo 隧道）。
func (d *GoIOSDriver) Prepare(ctx context.Context, udid string, onProgress ProgressCallback) ([]model.HealthStep, error) {
	return d.runHealthFlow(ctx, udid, true, onProgress)
}

// StartSession 为已准备就绪的设备创建长连接定位模拟会话。
func (d *GoIOSDriver) StartSession(ctx context.Context, udid string) (LocationSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	entry, err := d.findUSBDevice(ctx, udid)
	if err != nil {
		return nil, err
	}

	if err := d.backend.CheckPairAndTrust(entry); err != nil {
		msg, hint := TranslateError(err)
		return nil, fmt.Errorf("%s（%s）: %w", msg, hint, err)
	}

	vals, err := d.backend.GetDeviceValues(entry)
	if err != nil {
		msg, _ := TranslateError(err)
		return nil, fmt.Errorf("读取设备版本信息失败（%s）: %w", msg, err)
	}

	ver, err := parseIOSVersion(vals.ProductVersion)
	if err != nil {
		return nil, err
	}

	if ver.Major() >= 16 {
		devEnabled, devErr := d.backend.IsDevModeEnabled(entry)
		if devErr != nil {
			msg, hint := TranslateError(devErr)
			return nil, fmt.Errorf("%s（%s）: %w", msg, hint, devErr)
		}
		if !devEnabled {
			return nil, errors.New("设备尚未开启「开发者模式」，请先在「设置 → 隐私与安全性 → 开发者模式」中开启并重启后执行「一键准备设备」")
		}
	}

	// 若尚未挂载 DDI，明确拒绝开启会话并给出提示。
	mounted, mountErr := d.backend.IsDDIMounted(entry, ver)
	if mountErr != nil {
		msg, hint := TranslateError(mountErr)
		return nil, fmt.Errorf("%s（%s）: %w", msg, hint, mountErr)
	}
	if !mounted {
		return nil, errors.New("开发者磁盘镜像尚未挂载，请先执行「一键准备设备」")
	}

	sessionDevice := entry
	if requiresTunnel(ver) {
		enhanced, tunErr := d.backend.GetOrEnsureTunnel(ctx, entry, ver)
		if tunErr != nil {
			msg, hint := TranslateError(tunErr)
			return nil, fmt.Errorf("%s；%s: %w", msg, hint, tunErr)
		}
		sessionDevice = enhanced
	}

	sess, err := d.backend.OpenLocationSession(ctx, sessionDevice, ver)
	if err != nil {
		if requiresTunnel(ver) {
			d.backend.InvalidateTunnel(udid)
		}
		msg, hint := TranslateError(err)
		return nil, fmt.Errorf("建立定位模拟会话失败：%s（%s）: %w", msg, hint, err)
	}
	return sess, nil
}

func (d *GoIOSDriver) inspectDeviceSnapshot(ctx context.Context, entry ios.DeviceEntry) model.DeviceInfo {
	udid := entry.Properties.SerialNumber
	info := model.DeviceInfo{
		UDID:           udid,
		Name:           "iPhone",
		ProductType:    "",
		ModelName:      "Apple 设备",
		IOSVersion:     "",
		BatteryLevel:   0,
		ConnectionType: "usb",
		Ready:          false,
		Simulating:     false,
		SessionState:   model.SessionStateIdle,
		HealthSteps:    model.DefaultHealthSteps(),
	}

	steps, parsedVals, _ := d.evaluateHealthWithEntry(ctx, entry, false, nil)
	if parsedVals != nil {
		info.Name = cmp.Or(parsedVals.DeviceName, MapProductType(parsedVals.ProductType), "iPhone")
		info.ProductType = parsedVals.ProductType
		info.ModelName = MapProductType(parsedVals.ProductType)
		info.IOSVersion = parsedVals.ProductVersion
	}

	if len(steps) > 1 && steps[1].Status == model.StepStatusPassed {
		if level, err := d.backend.GetBatteryLevel(entry); err == nil {
			info.BatteryLevel = level
		}
	} else {
		info.Name = "iPhone (未信任)"
	}

	info.HealthSteps = steps
	info.Ready = model.AllHealthStepsPassed(steps)
	return info
}

func (d *GoIOSDriver) runHealthFlow(ctx context.Context, udid string, prepareMode bool, onProgress ProgressCallback) ([]model.HealthStep, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	steps := model.DefaultHealthSteps()
	emit := func(idx int, status model.HealthStepStatus, progress int, msg, hint string) {
		steps[idx].Status = status
		steps[idx].Progress = progress
		steps[idx].Message = msg
		steps[idx].ActionHint = hint
		if onProgress != nil {
			onProgress(steps[idx], slices.Clone(steps))
		}
	}

	// Step 1: usb_connected
	emit(0, model.StepStatusRunning, 30, "正在检查 USB 设备连接...", "")
	entry, err := d.findUSBDevice(ctx, udid)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		if errors.Is(err, ErrDeviceNotFound) {
			emit(0, model.StepStatusFailed, 0, "未检测到该设备的 USB 连接", "请使用数据线将 iPhone 直连至 Mac，确认设备已开机并解锁")
			return steps, fmt.Errorf("%w: %s", ErrDeviceNotFound, udid)
		}
		msg, hint := TranslateError(err)
		emit(0, model.StepStatusFailed, 0, msg, hint)
		return steps, err
	}
	emit(0, model.StepStatusPassed, 100, "已通过 USB 连接设备", "")

	_, _, flowErr := d.evaluateHealthWithEntry(ctx, entry, prepareMode, steps, onProgress)
	return steps, flowErr
}

// evaluateHealthWithEntry 执行从 Step 2 开始的健康检查或准备动作。
// 若传入 prebuiltSteps 则原地更新（Step 0 已被标记 passed），否则初始化新的 5 步切片。
func (d *GoIOSDriver) evaluateHealthWithEntry(
	ctx context.Context,
	entry ios.DeviceEntry,
	prepareMode bool,
	prebuiltSteps []model.HealthStep,
	callbacks ...ProgressCallback,
) ([]model.HealthStep, *ios.AllValuesType, error) {
	var onProgress ProgressCallback
	if len(callbacks) > 0 {
		onProgress = callbacks[0]
	}

	steps := prebuiltSteps
	if steps == nil {
		steps = model.DefaultHealthSteps()
		steps[0].Status = model.StepStatusPassed
		steps[0].Progress = 100
		steps[0].Message = "已通过 USB 连接设备"
	}

	emit := func(idx int, status model.HealthStepStatus, progress int, msg, hint string) {
		steps[idx].Status = status
		steps[idx].Progress = progress
		steps[idx].Message = msg
		steps[idx].ActionHint = hint
		if onProgress != nil {
			onProgress(steps[idx], slices.Clone(steps))
		}
	}

	// Step 2: paired_trusted
	emit(1, model.StepStatusRunning, 30, "正在校验设备配对与信任状态...", "")
	if err := d.backend.CheckPairAndTrust(entry); err != nil {
		if prepareMode {
			emit(1, model.StepStatusRunning, 60, "正在请求设备信任配对，请在手机上点击「信任」...", "请在 iPhone 屏幕解锁后点击弹窗中的「信任此电脑」并输入锁屏密码")
			_ = d.backend.PairDevice(entry)
			err = d.backend.CheckPairAndTrust(entry)
		}
		if err != nil {
			msg, hint := TranslateError(err)
			emit(1, model.StepStatusFailed, 0, msg, hint)
			return steps, nil, fmt.Errorf("%s: %w", msg, err)
		}
	}
	emit(1, model.StepStatusPassed, 100, "设备配对记录与信任状态有效", "")

	vals, err := d.backend.GetDeviceValues(entry)
	if err != nil {
		msg, hint := TranslateError(err)
		emit(2, model.StepStatusFailed, 0, "读取设备系统版本失败: "+msg, hint)
		return steps, nil, fmt.Errorf("读取设备属性失败: %w", err)
	}
	ver, err := parseIOSVersion(vals.ProductVersion)
	if err != nil {
		emit(2, model.StepStatusFailed, 0, "无法解析设备系统版本: "+vals.ProductVersion, "请确认设备系统版本信息完整后重试")
		return steps, &vals, err
	}

	// Step 3: developer_mode
	emit(2, model.StepStatusRunning, 30, "正在检查设备开发者模式状态...", "")
	if ver.Major() < 16 {
		emit(2, model.StepStatusPassed, 100, fmt.Sprintf("iOS %s 无需开启开发者模式", vals.ProductVersion), "")
	} else {
		devEnabled, err := d.backend.IsDevModeEnabled(entry)
		if err != nil {
			msg, hint := TranslateError(err)
			emit(2, model.StepStatusFailed, 0, msg, hint)
			return steps, &vals, fmt.Errorf("%s: %w", msg, err)
		}
		if !devEnabled {
			if prepareMode {
				// RevealDevMode 可让「开发者模式」入口在设置里立即显现，但仍需用户确认与重启。
				_ = d.backend.RevealDevMode(entry)
			}
			msg := "设备尚未开启「开发者模式」"
			hint := "请在 iPhone 上打开「设置 → 隐私与安全性 → 开发者模式」开关，重启设备并按提示输入密码确认启用后重试"
			emit(2, model.StepStatusFailed, 0, msg, hint)
			return steps, &vals, errors.New(msg)
		}
		emit(2, model.StepStatusPassed, 100, fmt.Sprintf("iOS %s 开发者模式已开启", vals.ProductVersion), "")
	}

	// Step 4: ddi_mounted
	emit(3, model.StepStatusRunning, 20, "正在检查开发者磁盘镜像 (DDI) 挂载状态...", "")
	mounted, err := d.backend.IsDDIMounted(entry, ver)
	if err != nil {
		msg, hint := TranslateError(err)
		emit(3, model.StepStatusFailed, 0, msg, hint)
		return steps, &vals, fmt.Errorf("%s: %w", msg, err)
	}
	if !mounted {
		if !prepareMode {
			emit(3, model.StepStatusFailed, 0, "尚未挂载开发者磁盘镜像 (DDI)", "请点击「一键准备设备」，系统将自动下载并缓存匹配的 DDI 镜像后挂载")
			return steps, &vals, errors.New("开发者磁盘镜像尚未挂载")
		}
		if err := ctx.Err(); err != nil {
			return steps, &vals, err
		}
		emit(3, model.StepStatusRunning, 40, fmt.Sprintf("正在检查/下载 iOS %s 开发者磁盘镜像...", vals.ProductVersion), "")
		imgPath, dlErr := d.backend.DownloadAndCacheDDI(entry, d.ddiCacheDir)
		if dlErr != nil {
			msg, hint := TranslateError(dlErr)
			emit(3, model.StepStatusFailed, 0, "DDI 下载或缓存失败: "+msg, hint)
			return steps, &vals, fmt.Errorf("DDI 镜像准备失败: %w", dlErr)
		}

		if err := ctx.Err(); err != nil {
			return steps, &vals, err
		}
		emit(3, model.StepStatusRunning, 75, "正在挂载开发者磁盘镜像到设备...", "")
		if mountErr := d.backend.MountDDI(entry, imgPath); mountErr != nil {
			msg, hint := TranslateError(mountErr)
			emit(3, model.StepStatusFailed, 0, "DDI 挂载失败: "+msg, hint)
			return steps, &vals, fmt.Errorf("DDI 镜像挂载失败: %w", mountErr)
		}
	}
	if ver.Major() >= 17 {
		emit(3, model.StepStatusPassed, 100, "Personalized DDI 镜像已挂载并校验", "")
	} else {
		emit(3, model.StepStatusPassed, 100, "开发者磁盘镜像 (DDI) 已挂载", "")
	}

	// Step 5: tunnel_ready
	emit(4, model.StepStatusRunning, 30, "正在检查安全隧道与定位服务状态...", "")
	if !requiresTunnel(ver) {
		emit(4, model.StepStatusPassed, 100, fmt.Sprintf("iOS %s 将直接使用 USB 定位模拟服务，已就绪", vals.ProductVersion), "")
		return steps, &vals, nil
	}

	if !prepareMode {
		if err := d.backend.CheckTunnelReady(ctx, entry, ver); err != nil {
			msg, hint := TranslateError(err)
			emit(4, model.StepStatusFailed, 0, msg, hint)
			return steps, &vals, fmt.Errorf("%s: %w", msg, err)
		}
		emit(4, model.StepStatusPassed, 100, "安全通信隧道与 DVT 定位服务已就绪", "")
		return steps, &vals, nil
	}

	if supportsUserspaceTunnel(ver) {
		emit(4, model.StepStatusRunning, 60, "正在建立免 sudo 用户态安全通信隧道...", "")
	} else {
		emit(4, model.StepStatusRunning, 60, "正在连接管理员内核隧道与 DVT 定位服务...", "")
	}
	if _, err := d.backend.GetOrEnsureTunnel(ctx, entry, ver); err != nil {
		msg, hint := TranslateError(err)
		emit(4, model.StepStatusFailed, 0, msg, hint)
		return steps, &vals, fmt.Errorf("%s: %w", msg, err)
	}
	if supportsUserspaceTunnel(ver) {
		emit(4, model.StepStatusPassed, 100, "免 sudo 用户态安全隧道与 DVT 定位服务已就绪", "")
	} else {
		emit(4, model.StepStatusPassed, 100, "管理员内核隧道与 DVT 定位服务已就绪", "")
	}
	return steps, &vals, nil
}

func (d *GoIOSDriver) findUSBDevice(ctx context.Context, udid string) (ios.DeviceEntry, error) {
	entries, err := d.backend.ListUSBDevices(ctx)
	if err != nil {
		return ios.DeviceEntry{}, err
	}
	for _, entry := range entries {
		if entry.Properties.SerialNumber == udid {
			return entry, nil
		}
	}
	return ios.DeviceEntry{}, fmt.Errorf("%w: %s", ErrDeviceNotFound, udid)
}

func parseIOSVersion(raw string) (*semver.Version, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("设备系统版本为空")
	}
	ver, err := semver.NewVersion(trimmed)
	if err != nil {
		return nil, fmt.Errorf("解析 iOS 版本 %q 失败: %w", trimmed, err)
	}
	return ver, nil
}

// TranslateError 将 go-ios 底层错误翻译为中文错误说明及可执行排查指引。
func TranslateError(err error) (message string, actionHint string) {
	if err == nil {
		return "", ""
	}

	if errors.Is(err, ErrExternalTunnelPending) {
		return "管理员内核隧道正在与设备握手建连",
			"管理员内核隧道代理已运行，但设备 QUIC 隧道尚未完成握手（挂起 remoted 后偶发被手机拒绝）。请保持 iPhone 解锁亮屏，等待几秒后点击「一键准备设备」或点上方「重试」；若持续未就绪可先点「停止」再重新授权开启"
	}
	if errors.Is(err, ErrExternalTunnelRSDUnavailable) {
		return "已建立内核隧道，但连接设备 DVT 定位服务失败",
			"内核隧道已连通，但设备 RSD/DVT 握手未通过。请确认 iPhone 已解锁且开发者磁盘镜像 (DDI) 已挂载，然后重试「一键准备设备」"
	}
	if errors.Is(err, ErrIOS170To173UnsupportedUserspaceTunnel) {
		return "当前设备为 iOS 17.0–17.3，需要开启管理员内核隧道",
			"iOS 17.0–17.3 需开启管理员内核隧道。请点击「授权开启 iOS 17.0–17.3 隧道」按钮输入系统密码（推荐），或在终端执行 `sudo ./build/locmock tunnel` 后重试（iOS 17.4+ 可免 sudo 直连）"
	}
	if errors.Is(err, ErrTunnelNotEstablished) {
		return "iOS 17+ 安全通信隧道尚未建立",
			"请点击「一键准备设备」，系统将自动启动免 sudo 用户态通信隧道"
	}
	if errors.Is(err, ErrDeviceNotFound) {
		return "未找到对应的 USB iOS 设备",
			"请检查 USB 数据线连接状态，确保设备已开机并解锁"
	}
	if errors.Is(err, ios.ErrDeviceLockedPairingDeferred) {
		return "设备处于锁屏状态，配对信任未能完成保存",
			"请先解锁 iPhone 屏幕并在弹窗中点击「信任此电脑」，然后重新尝试准备设备"
	}

	lower := strings.ToLower(err.Error())

	switch {
	case strings.Contains(lower, "usbmux") || strings.Contains(lower, "connect to usbmuxd"):
		return "无法连接到本机 usbmuxd 服务",
			"请确认已插入 USB 数据线、设备已开机，并检查 macOS 系统 usbmuxd 服务状态"
	case strings.Contains(lower, "pair") && (strings.Contains(lower, "lock") || strings.Contains(lower, "dialog") || strings.Contains(lower, "pending") || strings.Contains(lower, "denied") || strings.Contains(lower, "is the device paired")):
		return "设备尚未配对或未点击信任此电脑",
			"请解锁 iPhone，在弹出的「要信任此电脑吗？」提示框中点击「信任」并输入设备密码"
	case strings.Contains(lower, "passwordprotected") || strings.Contains(lower, "device is locked") || strings.Contains(lower, "devicelocked"):
		return "设备处于锁屏受保护状态",
			"请解锁 iPhone 屏幕并保持亮屏状态后重试"
	case strings.Contains(lower, "invalidhostid") || strings.Contains(lower, "session"):
		return "设备配对会话校验失效",
			"请拔插 USB 数据线，解锁 iPhone 并重新点击「信任此电脑」"
	case strings.Contains(lower, "developermode") || strings.Contains(lower, "developer mode"):
		return "设备开发者模式未开启或未完成重启确认",
			"请在 iPhone 前往「设置 → 隐私与安全性 → 开发者模式」打开开关，重启手机后按弹窗确认开启"
	case strings.Contains(lower, "signature") || strings.Contains(lower, "tss") || strings.Contains(lower, "gs.apple.com"):
		return "请求 Apple 个性化镜像签名 (TSS) 失败",
			"请确认 Mac 网络畅通（可访问 Apple TSS 签名服务），并保持 iPhone 处于解锁状态后重试"
	case strings.Contains(lower, "download") || strings.Contains(lower, "unexpected status code") || strings.Contains(lower, "timeout") || strings.Contains(lower, "devicebox"):
		return "下载开发者磁盘镜像 (DDI) 超时或网络失败",
			"请检查 Mac 网络与代理配置，确保可访问 GitHub / deviceboxhq 镜像源，或将对应版本 DDI 镜像放入缓存目录后重试"
	case strings.Contains(lower, "mount") || strings.Contains(lower, "imagemounter"):
		return "挂载开发者磁盘镜像 (DDI) 失败",
			"请确保设备已解锁且已开启开发者模式，然后重新执行准备设备"
	case strings.Contains(lower, "not available in rsd") || strings.Contains(lower, "dtservicehub"):
		return "设备 RSD 中未发现 DVT 定位服务",
			"请确认当前已成功挂载匹配版本的开发者磁盘镜像 (DDI)，必要时重启设备或重新拔插数据线后重试"
	case strings.Contains(lower, "quic") || strings.Contains(lower, "remoted") || strings.Contains(lower, "tunnel"):
		return "安全通信隧道建立或保持失败",
			"请重新拔插 USB 数据线，确保设备已解锁并重试「一键准备设备」"
	default:
		return err.Error(), "请保持 iPhone 解锁并通过原装 USB 线直连 Mac 后重试"
	}
}

// realIOSBackend 是对接真实 go-ios 库的后台实现。
type realIOSBackend struct {
	ddi    ddiOps
	tunnel tunnelOps
}

func (b *realIOSBackend) ListUSBDevices(ctx context.Context) ([]ios.DeviceEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	list, err := ios.ListDevices()
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(list.DeviceList))
	usbOnly := make([]ios.DeviceEntry, 0, len(list.DeviceList))
	for _, entry := range list.DeviceList {
		udid := entry.Properties.SerialNumber
		if udid == "" {
			continue
		}
		// 仅保留 USB 连接设备（排除 Network/Wi-Fi 发现的重复记录）。
		if entry.Properties.ConnectionType != "" && !strings.EqualFold(entry.Properties.ConnectionType, "USB") {
			continue
		}
		if _, dup := seen[udid]; dup {
			continue
		}
		seen[udid] = struct{}{}
		usbOnly = append(usbOnly, entry)
	}
	return usbOnly, nil
}

func (b *realIOSBackend) CheckPairAndTrust(device ios.DeviceEntry) error {
	if _, err := ios.ReadPairRecord(device.Properties.SerialNumber); err != nil {
		return err
	}
	conn, err := ios.ConnectLockdownWithSession(device)
	if err != nil {
		return err
	}
	conn.Close()
	return nil
}

func (b *realIOSBackend) PairDevice(device ios.DeviceEntry) error {
	return ios.Pair(device)
}

func (b *realIOSBackend) GetDeviceValues(device ios.DeviceEntry) (ios.AllValuesType, error) {
	resp, err := ios.GetValues(device)
	if err != nil {
		return ios.AllValuesType{}, err
	}
	return resp.Value, nil
}

func (b *realIOSBackend) GetBatteryLevel(device ios.DeviceEntry) (int, error) {
	info, err := ios.GetBatteryDiagnostics(device)
	if err != nil {
		return 0, err
	}
	return min(int(info.BatteryCurrentCapacity), 100), nil
}

func (b *realIOSBackend) IsDevModeEnabled(device ios.DeviceEntry) (bool, error) {
	return b.ddi.IsDevModeEnabled(device)
}

func (b *realIOSBackend) RevealDevMode(device ios.DeviceEntry) error {
	return b.ddi.RevealDevMode(device)
}

func (b *realIOSBackend) IsDDIMounted(device ios.DeviceEntry, version *semver.Version) (bool, error) {
	return b.ddi.IsDDIMounted(device, version)
}

func (b *realIOSBackend) DownloadAndCacheDDI(device ios.DeviceEntry, cacheDir string) (string, error) {
	return b.ddi.DownloadAndCacheDDI(device, cacheDir)
}

func (b *realIOSBackend) MountDDI(device ios.DeviceEntry, imagePath string) error {
	return b.ddi.MountDDI(device, imagePath)
}

func (b *realIOSBackend) CheckTunnelReady(ctx context.Context, device ios.DeviceEntry, version *semver.Version) error {
	return b.tunnel.CheckTunnelReady(ctx, device, version)
}

func (b *realIOSBackend) GetOrEnsureTunnel(ctx context.Context, device ios.DeviceEntry, version *semver.Version) (ios.DeviceEntry, error) {
	return b.tunnel.GetOrEnsureTunnel(ctx, device, version)
}

func (b *realIOSBackend) InvalidateTunnel(udid string) {
	b.tunnel.Invalidate(udid)
}

func (b *realIOSBackend) OpenLocationSession(ctx context.Context, device ios.DeviceEntry, version *semver.Version) (LocationSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if requiresTunnel(version) {
		return newDVTLocationSession(device, b)
	}
	return &simlocationSession{
		udid:    device.Properties.SerialNumber,
		device:  device,
		backend: b,
	}, nil
}

// simlocationSession 实现 iOS <= 16 基于 com.apple.dt.simulatelocation 的定位模拟会话。
type simlocationSession struct {
	udid    string
	device  ios.DeviceEntry
	backend iosBackend

	mu     sync.Mutex
	closed bool
}

func (s *simlocationSession) UpdateLocation(ctx context.Context, wgs84 model.Coordinate) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrSessionClosed
	}
	return simlocation.SetLocation(s.device, fmt.Sprintf("%.8f", wgs84.Lat), fmt.Sprintf("%.8f", wgs84.Lng))
}

func (s *simlocationSession) StopLocation(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	return simlocation.ResetLocation(s.device)
}

func (s *simlocationSession) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return ErrSessionClosed
	}

	entries, err := s.backend.ListUSBDevices(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Properties.SerialNumber == s.udid {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrDeviceNotFound, s.udid)
}

func (s *simlocationSession) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

// dtxAckDispatcher 为 DTX channel 响应来自设备端的消息确认。
type dtxAckDispatcher struct {
	conn *dtx.Connection
}

func (d dtxAckDispatcher) Dispatch(m dtx.Message) {
	dtx.SendAckIfNeeded(d.conn, m)
}

// dvtLocationSession 实现 iOS 17+ 基于 tunnel + DVT LocationSimulation 的长连接保活定位会话。
type dvtLocationSession struct {
	udid    string
	conn    *dtx.Connection
	channel *dtx.Channel
	backend iosBackend

	mu        sync.Mutex
	stopped   bool
	closed    bool
	closeOnce sync.Once
}

func newDVTLocationSession(device ios.DeviceEntry, backend iosBackend) (*dvtLocationSession, error) {
	conn, err := dtx.NewTunnelConnection(device, dvtServiceNameRsd)
	if err != nil {
		return nil, err
	}
	// 发送标准 DTX 能力握手，确保 iOS 17+/18+ DTServiceHub 完成服务能力协商。
	caps := map[string]any{
		"com.apple.private.DTXBlockCompression": uint64(2),
		"com.apple.private.DTXConnection":       uint64(1),
	}
	if err := conn.GlobalChannel().MethodCallAsync("_notifyOfPublishedCapabilities:", caps); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("发送 DTX 能力握手失败: %w", err)
	}
	ch := conn.RequestChannelIdentifier(locationSimServiceChannel, dtxAckDispatcher{conn: conn})
	return &dvtLocationSession{
		udid:    device.Properties.SerialNumber,
		conn:    conn,
		channel: ch,
		backend: backend,
	}, nil
}

func (s *dvtLocationSession) UpdateLocation(ctx context.Context, wgs84 model.Coordinate) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrSessionClosed
	}
	select {
	case <-s.conn.Closed():
		s.backend.InvalidateTunnel(s.udid)
		return fmt.Errorf("DVT 连接已断开: %w", cmp.Or(s.conn.Err(), dtx.ErrConnectionClosed))
	default:
	}

	if _, err := s.channel.MethodCallWithContext(ctx, "simulateLocationWithLatitude:longitude:", wgs84.Lat, wgs84.Lng); err != nil {
		s.backend.InvalidateTunnel(s.udid)
		return err
	}
	s.stopped = false
	return nil
}

func (s *dvtLocationSession) StopLocation(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.stopped {
		return nil
	}
	select {
	case <-s.conn.Closed():
		s.stopped = true
		return nil
	default:
	}

	_, err := s.channel.MethodCall("stopLocationSimulation")
	s.stopped = true
	return err
}

func (s *dvtLocationSession) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return ErrSessionClosed
	}

	select {
	case <-s.conn.Closed():
		s.backend.InvalidateTunnel(s.udid)
		return fmt.Errorf("DVT 连接已断开: %w", cmp.Or(s.conn.Err(), dtx.ErrConnectionClosed))
	default:
	}

	entries, err := s.backend.ListUSBDevices(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Properties.SerialNumber == s.udid {
			return nil
		}
	}
	s.backend.InvalidateTunnel(s.udid)
	return fmt.Errorf("%w: %s", ErrDeviceNotFound, s.udid)
}

func (s *dvtLocationSession) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		if s.conn != nil {
			closeErr = s.conn.Close()
		}
	})
	return closeErr
}
