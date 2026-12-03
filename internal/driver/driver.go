package driver

import (
	"context"
	"errors"
	"sync"

	"github.com/vincentchyu/locmock/internal/model"
)

// ErrRealDriverNotRegistered 表示尚未通过 RegisterRealDriver 注册真实设备驱动。
var ErrRealDriverNotRegistered = errors.New("real iOS driver is not registered")

// ProgressCallback 用于在健康检查与设备准备期间向上层实时汇报每一步进度。
type ProgressCallback func(step model.HealthStep, steps []model.HealthStep)

// LocationSession 封装单台设备的实时定位模拟会话与保活能力。
type LocationSession interface {
	// UpdateLocation 下发经纬度（必须为 WGS-84 坐标系）到设备。
	UpdateLocation(ctx context.Context, wgs84 model.Coordinate) error
	// StopLocation 停止模拟定位并恢复设备真实 GPS。
	StopLocation(ctx context.Context) error
	// Ping 检查底层隧道或 DVT 连接是否仍然健康。
	Ping(ctx context.Context) error
	// Close 关闭并释放会话资源。
	Close() error
}

// DeviceDriver 抽象物理设备与虚拟设备的统一驱动接口。
type DeviceDriver interface {
	// Name 返回驱动标识名称（例如 "mock" 或 "go-ios"）。
	Name() string
	// ListDevices 获取当前可发现的 USB 设备列表。
	ListDevices(ctx context.Context) ([]model.DeviceInfo, error)
	// InspectHealth 对指定设备执行 5 步只读健康检查。
	InspectHealth(ctx context.Context, udid string, onProgress ProgressCallback) ([]model.HealthStep, error)
	// Prepare 对指定设备执行准备动作（开发者模式检查、DDI 挂载、用户态隧道建立等）。
	Prepare(ctx context.Context, udid string, onProgress ProgressCallback) ([]model.HealthStep, error)
	// StartSession 为已准备就绪的设备开启定位模拟长连接会话。
	StartSession(ctx context.Context, udid string) (LocationSession, error)
}

// RealDriverFactory 是创建真实 iOS 设备驱动的工厂函数类型。
type RealDriverFactory func(ddiCacheDir string) DeviceDriver

var (
	realDriverMu      sync.RWMutex
	realDriverFactory RealDriverFactory
)

// RegisterRealDriver 注册真实 iOS 设备驱动工厂，通常由驱动实现包的 init() 调用。
func RegisterRealDriver(factory RealDriverFactory) {
	realDriverMu.Lock()
	defer realDriverMu.Unlock()
	realDriverFactory = factory
}

// NewRealDriver 使用已注册的真实驱动工厂创建设备驱动实例。
func NewRealDriver(ddiCacheDir string) (DeviceDriver, error) {
	realDriverMu.RLock()
	factory := realDriverFactory
	realDriverMu.RUnlock()
	if factory == nil {
		return nil, ErrRealDriverNotRegistered
	}
	return factory(ddiCacheDir), nil
}
