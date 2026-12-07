package driver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/Masterminds/semver"
	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/tunnel"
)

const (
	// dvtServiceNameRsd 是 iOS 17+ 通过 RSD 暴露的 Instruments / DVT 服务名。
	dvtServiceNameRsd              = "com.apple.instruments.dtservicehub"
	userspaceTUNHost               = "127.0.0.1"
	maxTunnelRetries               = 3
	defaultExternalRetryInterval   = 500 * time.Millisecond
	defaultMaxExternalWaitAttempts = 30
)

var (
	// ErrIOS170To173UnsupportedUserspaceTunnel 表示设备处于 iOS 17.0–17.3，系统不支持免 sudo 用户态隧道。
	ErrIOS170To173UnsupportedUserspaceTunnel = errors.New("iOS 17.0-17.3 does not support userspace tunnel without sudo")
	// ErrExternalTunnelPending 表示外部内核隧道代理已在运行，但目标设备的 QUIC 隧道尚未完成握手。
	ErrExternalTunnelPending = errors.New("external tunnel agent is running, but device tunnel is not ready yet")
	// ErrExternalTunnelRSDUnavailable 表示外部隧道已连通，但设备 RSD/DVT 握手或定位服务不可用。
	ErrExternalTunnelRSDUnavailable = errors.New("external tunnel is connected, but RSD/DVT handshake failed")
	// ErrTunnelNotEstablished 表示设备尚未建立 iOS 17+ 通信隧道。
	ErrTunnelNotEstablished = errors.New("iOS 17+ tunnel is not established")

	ios174Version = semver.MustParse("17.4.0")
)

// tunnelOps 管理 iOS 17+ 安全通信隧道生命周期与 RSD 增强。
type tunnelOps interface {
	CheckTunnelReady(ctx context.Context, device ios.DeviceEntry, version *semver.Version) error
	GetOrEnsureTunnel(ctx context.Context, device ios.DeviceEntry, version *semver.Version) (ios.DeviceEntry, error)
	Invalidate(udid string)
	CloseAll() error
}

type managedTunnel struct {
	tunnel    tunnel.Tunnel
	device    ios.DeviceEntry
	external  bool
	createdAt time.Time
}

type goIOSTunnelManager struct {
	mu      sync.Mutex
	tunnels map[string]*managedTunnel

	isAgentRunning          func() bool
	tunnelInfoForDevice     func(udid, host string, port int) (tunnel.Tunnel, error)
	triggerAgentRetry       func(ctx context.Context, host string, port int, udid string)
	attachRSD               func(base ios.DeviceEntry, tun tunnel.Tunnel) (ios.DeviceEntry, error)
	retryInterval           time.Duration
	maxExternalWaitAttempts int
}

func newGoIOSTunnelManager() *goIOSTunnelManager {
	return &goIOSTunnelManager{
		tunnels:                 make(map[string]*managedTunnel),
		isAgentRunning:          tunnel.IsAgentRunning,
		tunnelInfoForDevice:     tunnel.TunnelInfoForDevice,
		triggerAgentRetry:       defaultTriggerAgentRetry,
		attachRSD:               attachRSDProvider,
		retryInterval:           defaultExternalRetryInterval,
		maxExternalWaitAttempts: defaultMaxExternalWaitAttempts,
	}
}

func defaultTriggerAgentRetry(ctx context.Context, host string, port int, udid string) {
	reqCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	endpoint := fmt.Sprintf("http://%s/retry", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
	if udid != "" {
		endpoint += "?udid=" + url.QueryEscape(udid)
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, nil)
	if err != nil {
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
}

// requiresTunnel 判断指定版本是否需要 iOS 17+ 通信隧道。
func requiresTunnel(version *semver.Version) bool {
	return version != nil && version.Major() >= 17
}

// supportsUserspaceTunnel 判断指定版本是否支持免 sudo 用户态隧道（iOS 17.4+）。
func supportsUserspaceTunnel(version *semver.Version) bool {
	return version != nil && !version.LessThan(ios174Version)
}

func (m *goIOSTunnelManager) CheckTunnelReady(ctx context.Context, device ios.DeviceEntry, version *semver.Version) error {
	if !requiresTunnel(version) {
		return nil
	}
	udid := device.Properties.SerialNumber

	m.mu.Lock()
	existing := m.tunnels[udid]
	m.mu.Unlock()

	if existing != nil {
		if refreshed, err := m.attachRSD(existing.device, existing.tunnel); err == nil {
			m.mu.Lock()
			if cur := m.tunnels[udid]; cur == existing {
				cur.device = refreshed
			}
			m.mu.Unlock()
			return nil
		}
		m.Invalidate(udid)
	}

	// 检查本机是否已有外部 go-ios tunnel agent（例如用户通过授权开启或 sudo 启动的 17.0-17.3 隧道）。
	if info, err := m.tunnelInfoForDevice(udid, ios.HttpApiHost(), ios.HttpApiPort()); err == nil {
		enhanced, rsdErr := m.attachRSD(device, info)
		if rsdErr != nil {
			return fmt.Errorf("%w: %w", ErrExternalTunnelRSDUnavailable, rsdErr)
		}
		m.mu.Lock()
		m.tunnels[udid] = &managedTunnel{
			tunnel:    info,
			device:    enhanced,
			external:  true,
			createdAt: time.Now(),
		}
		m.mu.Unlock()
		return nil
	}

	if !supportsUserspaceTunnel(version) {
		if m.isAgentRunning() {
			return ErrExternalTunnelPending
		}
		return ErrIOS170To173UnsupportedUserspaceTunnel
	}
	return ErrTunnelNotEstablished
}

func (m *goIOSTunnelManager) GetOrEnsureTunnel(ctx context.Context, device ios.DeviceEntry, version *semver.Version) (ios.DeviceEntry, error) {
	if !requiresTunnel(version) {
		return device, nil
	}
	udid := device.Properties.SerialNumber

	m.mu.Lock()
	existing := m.tunnels[udid]
	m.mu.Unlock()

	if existing != nil {
		if refreshed, err := m.attachRSD(existing.device, existing.tunnel); err == nil {
			m.mu.Lock()
			if cur := m.tunnels[udid]; cur == existing {
				cur.device = refreshed
			}
			m.mu.Unlock()
			return refreshed, nil
		}
		m.Invalidate(udid)
	}

	// 优先尝试复用外部已在运行的隧道（兼容 iOS 17.0-17.3 管理员内核隧道代理）。
	enhanced, extErr := m.tryAttachExternalTunnel(ctx, device, !supportsUserspaceTunnel(version))
	if extErr == nil {
		return enhanced, nil
	}

	if !supportsUserspaceTunnel(version) {
		return ios.DeviceEntry{}, extErr
	}

	var lastErr error
	for range maxTunnelRetries {
		if err := ctx.Err(); err != nil {
			return ios.DeviceEntry{}, err
		}
		port, err := allocateLocalPort()
		if err != nil {
			lastErr = fmt.Errorf("分配本地用户态隧道端口失败: %w", err)
			continue
		}

		tun, err := tunnel.ConnectUserSpaceTunnelLockdown(device, port)
		if err != nil {
			lastErr = err
			continue
		}
		// ConnectUserSpaceTunnelLockdown 返回的 Tunnel 未自动填充 UserspaceTUN 字段，需显式补全。
		tun.UserspaceTUN = true
		tun.UserspaceTUNPort = port

		enhanced, err := m.attachRSD(device, tun)
		if err != nil {
			_ = tun.Close()
			lastErr = err
			continue
		}

		m.mu.Lock()
		if prev, ok := m.tunnels[udid]; ok && !prev.external {
			_ = prev.tunnel.Close()
		}
		m.tunnels[udid] = &managedTunnel{
			tunnel:    tun,
			device:    enhanced,
			external:  false,
			createdAt: time.Now(),
		}
		m.mu.Unlock()
		return enhanced, nil
	}

	return ios.DeviceEntry{}, lastErr
}

func (m *goIOSTunnelManager) Invalidate(udid string) {
	m.mu.Lock()
	mt, ok := m.tunnels[udid]
	if ok {
		delete(m.tunnels, udid)
	}
	m.mu.Unlock()

	if ok && !mt.external {
		_ = mt.tunnel.Close()
	}
}

func (m *goIOSTunnelManager) CloseAll() error {
	m.mu.Lock()
	items := make([]*managedTunnel, 0, len(m.tunnels))
	for udid, mt := range m.tunnels {
		items = append(items, mt)
		delete(m.tunnels, udid)
	}
	m.mu.Unlock()

	var errs []error
	for _, mt := range items {
		if !mt.external {
			if err := mt.tunnel.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (m *goIOSTunnelManager) tryAttachExternalTunnel(ctx context.Context, device ios.DeviceEntry, waitIfAgentRunning bool) (ios.DeviceEntry, error) {
	udid := device.Properties.SerialNumber
	host := ios.HttpApiHost()
	port := ios.HttpApiPort()

	attempts := 1
	agentRunning := m.isAgentRunning()
	if waitIfAgentRunning && agentRunning {
		attempts = max(m.maxExternalWaitAttempts, 1)
	}
	interval := m.retryInterval
	if interval <= 0 {
		interval = defaultExternalRetryInterval
	}

	var lastRSDErr error
	retryTriggered := false

	for i := range attempts {
		if err := ctx.Err(); err != nil {
			return ios.DeviceEntry{}, err
		}
		if info, err := m.tunnelInfoForDevice(udid, host, port); err == nil {
			enhanced, rsdErr := m.attachRSD(device, info)
			if rsdErr == nil {
				m.mu.Lock()
				m.tunnels[udid] = &managedTunnel{
					tunnel:    info,
					device:    enhanced,
					external:  true,
					createdAt: time.Now(),
				}
				m.mu.Unlock()
				return enhanced, nil
			}
			lastRSDErr = rsdErr
		} else if waitIfAgentRunning && agentRunning && !retryTriggered && m.triggerAgentRetry != nil {
			// 外部代理已运行但尚未建立设备隧道，立即通知其重置退避并重新发起握手。
			retryTriggered = true
			m.triggerAgentRetry(ctx, host, port, udid)
		}

		if i+1 >= attempts {
			break
		}
		agentRunning = m.isAgentRunning()
		if !agentRunning {
			break
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ios.DeviceEntry{}, ctx.Err()
		case <-timer.C:
		}
	}

	if lastRSDErr != nil {
		return ios.DeviceEntry{}, fmt.Errorf("%w: %w", ErrExternalTunnelRSDUnavailable, lastRSDErr)
	}
	if m.isAgentRunning() {
		return ios.DeviceEntry{}, ErrExternalTunnelPending
	}
	return ios.DeviceEntry{}, ErrIOS170To173UnsupportedUserspaceTunnel
}

// attachRSDProvider 通过隧道连接 Remote Service Discovery 完成握手，并校验定位服务可用性。
func attachRSDProvider(base ios.DeviceEntry, tun tunnel.Tunnel) (ios.DeviceEntry, error) {
	dev := base
	dev.Address = tun.Address
	if tun.UserspaceTUN {
		dev.UserspaceTUN = true
		dev.UserspaceTUNHost = userspaceTUNHost
		dev.UserspaceTUNPort = tun.UserspaceTUNPort
	}

	rsdSvc, err := ios.NewWithAddrPortDevice(tun.Address, tun.RsdPort, dev)
	if err != nil {
		return ios.DeviceEntry{}, fmt.Errorf("连接 RSD 端口失败: %w", err)
	}
	defer rsdSvc.Close()

	rsdResp, err := rsdSvc.Handshake()
	if err != nil {
		return ios.DeviceEntry{}, fmt.Errorf("RSD 握手失败: %w", err)
	}
	if _, err := ios.RsdPortForService(rsdResp, dvtServiceNameRsd); err != nil {
		return ios.DeviceEntry{}, err
	}

	dev.Rsd = rsdResp
	return dev, nil
}

func allocateLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("无法解析本地监听端口")
	}
	return addr.Port, nil
}
