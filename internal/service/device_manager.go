package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/vincentchyu/locmock/internal/driver"
	"github.com/vincentchyu/locmock/internal/model"
)

// ErrDeviceNotFound 表示未找到指定 UDID 的设备。
var ErrDeviceNotFound = errors.New("device not found")

// DeviceManager 管理设备发现、5 步健康检查、准备流程及设备状态快照广播。
type DeviceManager struct {
	drv    driver.DeviceDriver
	broker *EventBroker
	logger *slog.Logger

	mu      sync.RWMutex
	devices map[string]model.DeviceInfo
}

// NewDeviceManager 创建设备管理器实例。
func NewDeviceManager(drv driver.DeviceDriver, broker *EventBroker, logger *slog.Logger) *DeviceManager {
	if broker == nil {
		broker = NewEventBroker()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &DeviceManager{
		drv:     drv,
		broker:  broker,
		logger:  logger,
		devices: make(map[string]model.DeviceInfo),
	}
}

// Driver 返回底层设备驱动实例。
func (m *DeviceManager) Driver() driver.DeviceDriver {
	return m.drv
}

// Broker 返回事件广播器。
func (m *DeviceManager) Broker() *EventBroker {
	return m.broker
}

// SubscribeEvents 订阅实时设备与体检进度事件流。
func (m *DeviceManager) SubscribeEvents() (<-chan SSEMessage, func()) {
	return m.broker.Subscribe()
}

// ListDevices 从底层驱动刷新并合并当前会话状态后返回完整设备列表。
func (m *DeviceManager) ListDevices(ctx context.Context) ([]model.DeviceInfo, error) {
	rawList, err := m.drv.ListDevices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list devices from driver: %w", err)
	}

	m.mu.Lock()
	next := make(map[string]model.DeviceInfo, len(rawList))
	result := make([]model.DeviceInfo, 0, len(rawList))
	for _, dev := range rawList {
		merged := mergeDeviceSnapshotLocked(m.devices[dev.UDID], dev)
		next[merged.UDID] = merged
		result = append(result, cloneDeviceInfo(merged))
	}
	m.devices = next
	m.mu.Unlock()

	slices.SortFunc(result, func(a, b model.DeviceInfo) int {
		return cmp.Compare(a.UDID, b.UDID)
	})
	return result, nil
}

// RefreshAndBroadcast 刷新设备列表并通过 SSE 广播全量 devices 事件。
func (m *DeviceManager) RefreshAndBroadcast(ctx context.Context) ([]model.DeviceInfo, error) {
	devices, err := m.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	m.broker.Publish(model.SSEEventDevices, model.DevicesResponse{Devices: devices})
	return devices, nil
}

// GetDevice 获取指定 UDID 的最新设备信息（先尝试读取/刷新列表）。
func (m *DeviceManager) GetDevice(ctx context.Context, udid string) (model.DeviceInfo, error) {
	if _, err := m.ListDevices(ctx); err != nil {
		return model.DeviceInfo{}, err
	}
	m.mu.RLock()
	dev, ok := m.devices[udid]
	m.mu.RUnlock()
	if !ok {
		return model.DeviceInfo{}, fmt.Errorf("%w: %s", ErrDeviceNotFound, udid)
	}
	return cloneDeviceInfo(dev), nil
}

// InspectHealth 对指定设备执行只读 5 步体检，并在过程中广播 health_progress 与 device_updated。
func (m *DeviceManager) InspectHealth(ctx context.Context, udid string) (model.DeviceInfo, error) {
	if _, err := m.GetDevice(ctx, udid); err != nil {
		return model.DeviceInfo{}, err
	}

	steps, err := m.drv.InspectHealth(ctx, udid, m.makeProgressCallback(udid))
	if err != nil {
		return model.DeviceInfo{}, err
	}

	return m.applyHealthSteps(udid, steps)
}

// PrepareDevice 执行设备准备（如开发者模式校验、DDI 挂载、tunnel 启动），实时推送进度并更新 ready 状态。
func (m *DeviceManager) PrepareDevice(ctx context.Context, udid string) (model.DeviceInfo, error) {
	if _, err := m.GetDevice(ctx, udid); err != nil {
		return model.DeviceInfo{}, err
	}

	steps, err := m.drv.Prepare(ctx, udid, m.makeProgressCallback(udid))
	if len(steps) > 0 {
		updated, applyErr := m.applyHealthSteps(udid, steps)
		if applyErr == nil && err != nil {
			return updated, err
		}
		if err == nil && applyErr == nil {
			return updated, nil
		}
	}
	if err != nil {
		return model.DeviceInfo{}, err
	}
	return m.GetDevice(ctx, udid)
}

// UpdateDeviceState 允许 LocationController 原子更新设备模拟与会话状态并触发 device_updated 事件。
func (m *DeviceManager) UpdateDeviceState(udid string, mutator func(*model.DeviceInfo)) (model.DeviceInfo, bool) {
	m.mu.Lock()
	dev, ok := m.devices[udid]
	if !ok {
		m.mu.Unlock()
		return model.DeviceInfo{}, false
	}
	mutator(&dev)
	m.devices[udid] = dev
	snapshot := cloneDeviceInfo(dev)
	m.mu.Unlock()

	m.broker.Publish(model.SSEEventDeviceUpdated, model.DeviceResponse{Device: snapshot})
	return snapshot, true
}

func (m *DeviceManager) makeProgressCallback(udid string) driver.ProgressCallback {
	return func(step model.HealthStep, steps []model.HealthStep) {
		cloned := slices.Clone(steps)
		m.mu.Lock()
		if dev, ok := m.devices[udid]; ok {
			dev.HealthSteps = cloned
			dev.Ready = model.AllHealthStepsPassed(cloned)
			m.devices[udid] = dev
		}
		m.mu.Unlock()

		m.broker.Publish(model.SSEEventHealthProgress, model.HealthProgressPayload{
			UDID:  udid,
			Step:  step,
			Steps: cloned,
		})
	}
}

func (m *DeviceManager) applyHealthSteps(udid string, steps []model.HealthStep) (model.DeviceInfo, error) {
	dev, ok := m.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
		d.HealthSteps = slices.Clone(steps)
		d.Ready = model.AllHealthStepsPassed(steps)
	})
	if !ok {
		return model.DeviceInfo{}, fmt.Errorf("%w: %s", ErrDeviceNotFound, udid)
	}
	return dev, nil
}

func mergeDeviceSnapshotLocked(prev, incoming model.DeviceInfo) model.DeviceInfo {
	merged := cloneDeviceInfo(incoming)
	if len(merged.HealthSteps) == 0 {
		if len(prev.HealthSteps) > 0 {
			merged.HealthSteps = slices.Clone(prev.HealthSteps)
		} else {
			merged.HealthSteps = model.DefaultHealthSteps()
		}
	}
	merged.Ready = merged.Ready || model.AllHealthStepsPassed(merged.HealthSteps)

	// 保留 LocationController 维护中的实时模拟与会话状态。
	if prev.UDID == merged.UDID {
		merged.Simulating = prev.Simulating
		if prev.SessionState != "" {
			merged.SessionState = prev.SessionState
		}
		if prev.CurrentLocation != nil {
			loc := *prev.CurrentLocation
			merged.CurrentLocation = &loc
		}
	}
	if merged.SessionState == "" {
		merged.SessionState = model.SessionStateIdle
	}
	if merged.ConnectionType == "" {
		merged.ConnectionType = "usb"
	}
	return merged
}

func cloneDeviceInfo(dev model.DeviceInfo) model.DeviceInfo {
	out := dev
	out.HealthSteps = slices.Clone(dev.HealthSteps)
	if dev.CurrentLocation != nil {
		loc := *dev.CurrentLocation
		out.CurrentLocation = &loc
	}
	return out
}
