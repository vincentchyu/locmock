package driver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/vincentchyu/locmock/internal/model"
)

const DefaultMockUDID = "00008140-001A2B3C4D5E001E"

var (
	// ErrMockDeviceNotFound 表示未找到指定的虚拟设备。
	ErrMockDeviceNotFound = errors.New("mock device not found")
	// ErrMockDeviceNotReady 表示虚拟设备尚未完成准备流程。
	ErrMockDeviceNotReady = errors.New("mock device is not ready")
)

// MockOption 用于自定义 MockDriver 的行为（例如在单元测试中将步骤延迟设为 0）。
type MockOption func(*MockDriver)

// WithMockStepDelay 设置 5 步体检与准备时的单步演示延迟。
func WithMockStepDelay(d time.Duration) MockOption {
	return func(m *MockDriver) {
		m.stepDelay = d
	}
}

type mockDeviceState struct {
	info            model.DeviceInfo
	steps           []model.HealthStep
	dropNextPin     bool
	blockReconnect  bool
	activeSess      *mockLocationSession
}

// MockDriver 实现无需物理 iPhone 即可全链路联调的虚拟 iOS 18.4 设备驱动。
type MockDriver struct {
	mu        sync.Mutex
	stepDelay time.Duration
	devices   map[string]*mockDeviceState
}

// NewMockDriver 创建内置虚拟 iPhone 16 Pro (iOS 18.4) 的驱动实例。
func NewMockDriver(opts ...MockOption) *MockDriver {
	m := &MockDriver{
		stepDelay: 80 * time.Millisecond,
		devices:   make(map[string]*mockDeviceState),
	}
	for _, opt := range opts {
		opt(m)
	}

	steps := initialMockHealthSteps()
	m.devices[DefaultMockUDID] = &mockDeviceState{
		info: model.DeviceInfo{
			UDID:           DefaultMockUDID,
			Name:           "iPhone 16 Pro (模拟设备)",
			ProductType:    "iPhone17,1",
			ModelName:      "iPhone 16 Pro",
			IOSVersion:     "18.4",
			BatteryLevel:   92,
			ConnectionType: "usb",
			Ready:          false,
			Simulating:     false,
			SessionState:   model.SessionStateIdle,
			HealthSteps:    slices.Clone(steps),
		},
		steps: steps,
	}
	return m
}

func initialMockHealthSteps() []model.HealthStep {
	return []model.HealthStep{
		{Key: model.StepUSBConnected, Title: "USB 连接检测", Status: model.StepStatusPassed, Progress: 100, Message: "已通过虚拟 USB 总线连接"},
		{Key: model.StepPairedTrusted, Title: "设备配对与信任", Status: model.StepStatusPassed, Progress: 100, Message: "设备配对记录有效"},
		{Key: model.StepDeveloperMode, Title: "开发者模式", Status: model.StepStatusPassed, Progress: 100, Message: "iOS 18.4 开发者模式已开启"},
		{Key: model.StepDDIMounted, Title: "开发者磁盘镜像", Status: model.StepStatusPending, Progress: 0, Message: "点击「一键准备设备」挂载 Personalized DDI"},
		{Key: model.StepTunnelReady, Title: "安全隧道与定位服务", Status: model.StepStatusPending, Progress: 0, Message: "等待建立 userspace 安全隧道"},
	}
}

// Name 返回驱动名称。
func (m *MockDriver) Name() string {
	return "mock"
}

// ListDevices 返回当前虚拟设备快照。
func (m *MockDriver) ListDevices(ctx context.Context) ([]model.DeviceInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]model.DeviceInfo, 0, len(m.devices))
	for _, st := range m.devices {
		dev := st.info
		dev.HealthSteps = slices.Clone(st.steps)
		dev.Ready = model.AllHealthStepsPassed(st.steps)
		out = append(out, dev)
	}
	return out, nil
}

// InspectHealth 返回虚拟设备当前的 5 步只读检查状态，并通知回调。
func (m *MockDriver) InspectHealth(ctx context.Context, udid string, onProgress ProgressCallback) ([]model.HealthStep, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	st, ok := m.devices[udid]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrMockDeviceNotFound, udid)
	}
	steps := slices.Clone(st.steps)
	m.mu.Unlock()

	if onProgress != nil {
		for _, s := range steps {
			onProgress(s, slices.Clone(steps))
		}
	}
	return steps, nil
}

// Prepare 模拟分步完成 5 步体检与隧道建立过程，并通过回调汇报进度。
func (m *MockDriver) Prepare(ctx context.Context, udid string, onProgress ProgressCallback) ([]model.HealthStep, error) {
	m.mu.Lock()
	st, ok := m.devices[udid]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrMockDeviceNotFound, udid)
	}
	steps := slices.Clone(st.steps)
	delay := m.stepDelay
	m.mu.Unlock()

	passMessages := map[model.HealthStepKey]string{
		model.StepUSBConnected:  "已通过虚拟 USB 总线连接",
		model.StepPairedTrusted: "设备配对记录与信任证书已校验",
		model.StepDeveloperMode: "iOS 18.4 开发者模式已开启",
		model.StepDDIMounted:    "Personalized DDI 镜像已加载并校验",
		model.StepTunnelReady:   "userspace 安全隧道与 DVT 定位服务已就绪",
	}

	for i := range steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		steps[i].Status = model.StepStatusRunning
		steps[i].Progress = 45
		steps[i].Message = "正在执行检查..."
		steps[i].ActionHint = ""
		m.saveSteps(udid, steps)
		if onProgress != nil {
			onProgress(steps[i], slices.Clone(steps))
		}

		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}

		steps[i].Status = model.StepStatusPassed
		steps[i].Progress = 100
		steps[i].Message = passMessages[steps[i].Key]
		steps[i].ActionHint = ""
		m.saveSteps(udid, steps)
		if onProgress != nil {
			onProgress(steps[i], slices.Clone(steps))
		}
	}

	return steps, nil
}

func (m *MockDriver) saveSteps(udid string, steps []model.HealthStep) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st, ok := m.devices[udid]; ok {
		st.steps = slices.Clone(steps)
		st.info.HealthSteps = slices.Clone(steps)
		st.info.Ready = model.AllHealthStepsPassed(steps)
	}
}

// StartSession 为已准备就绪的虚拟设备建立定位会话。
func (m *MockDriver) StartSession(ctx context.Context, udid string) (LocationSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	st, ok := m.devices[udid]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrMockDeviceNotFound, udid)
	}
	if st.blockReconnect {
		return nil, fmt.Errorf("mock reconnect blocked for %s", udid)
	}
	if !model.AllHealthStepsPassed(st.steps) {
		return nil, fmt.Errorf("%w: %s", ErrMockDeviceNotReady, udid)
	}

	sess := &mockLocationSession{
		driver: m,
		udid:   udid,
	}
	st.activeSess = sess
	return sess, nil
}

// InjectSessionPingError 用于在单元测试中模拟底层隧道意外断开。
func (m *MockDriver) InjectSessionPingError(udid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st, ok := m.devices[udid]; ok {
		st.dropNextPin = true
	}
}

// SetReconnectBlocked 控制是否在 StartSession 时拒绝建连（用于测试重连失败降级）。
func (m *MockDriver) SetReconnectBlocked(udid string, blocked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st, ok := m.devices[udid]; ok {
		st.blockReconnect = blocked
	}
}

type mockLocationSession struct {
	driver *MockDriver
	udid   string

	mu     sync.Mutex
	coord  *model.Coordinate
	closed bool
}

func (s *mockLocationSession) UpdateLocation(ctx context.Context, wgs84 model.Coordinate) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return errors.New("mock session is closed")
	}

	s.driver.mu.Lock()
	if st, ok := s.driver.devices[s.udid]; ok && st.dropNextPin {
		st.dropNextPin = false
		s.driver.mu.Unlock()
		return errors.New("simulated tunnel disconnected")
	}
	s.driver.mu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("mock session is closed")
	}
	c := wgs84
	s.coord = &c
	return nil
}

func (s *mockLocationSession) StopLocation(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("mock session is closed")
	}
	s.coord = nil
	return nil
}

func (s *mockLocationSession) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return errors.New("mock session closed")
	}

	s.driver.mu.Lock()
	defer s.driver.mu.Unlock()
	st, ok := s.driver.devices[s.udid]
	if !ok {
		return ErrMockDeviceNotFound
	}
	if st.dropNextPin {
		st.dropNextPin = false
		return errors.New("simulated tunnel disconnected")
	}
	return nil
}

func (s *mockLocationSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}
