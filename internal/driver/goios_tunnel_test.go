package driver

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Masterminds/semver"
	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/tunnel"
)

func TestGoIOSTunnelManagerExternalTunnelStates(t *testing.T) {
	ver173 := semver.MustParse("17.3.0")
	dev := ios.DeviceEntry{Properties: ios.DeviceProperties{SerialNumber: "UDID-173"}}

	t.Run("代理未运行时返回 ErrIOS170To173UnsupportedUserspaceTunnel", func(t *testing.T) {
		mgr := newGoIOSTunnelManager()
		mgr.isAgentRunning = func() bool { return false }
		mgr.tunnelInfoForDevice = func(_, _ string, _ int) (tunnel.Tunnel, error) {
			return tunnel.Tunnel{}, tunnel.ErrTunnelNotFound
		}

		if err := mgr.CheckTunnelReady(t.Context(), dev, ver173); !errors.Is(err, ErrIOS170To173UnsupportedUserspaceTunnel) {
			t.Fatalf("CheckTunnelReady = %v, want ErrIOS170To173UnsupportedUserspaceTunnel", err)
		}
		if _, err := mgr.GetOrEnsureTunnel(t.Context(), dev, ver173); !errors.Is(err, ErrIOS170To173UnsupportedUserspaceTunnel) {
			t.Fatalf("GetOrEnsureTunnel = %v, want ErrIOS170To173UnsupportedUserspaceTunnel", err)
		}
	})

	t.Run("代理运行中但握手未完成时触发 /retry 并返回 ErrExternalTunnelPending", func(t *testing.T) {
		var retryCount atomic.Int32
		mgr := newGoIOSTunnelManager()
		mgr.retryInterval = time.Millisecond
		mgr.maxExternalWaitAttempts = 3
		mgr.isAgentRunning = func() bool { return true }
		mgr.tunnelInfoForDevice = func(_, _ string, _ int) (tunnel.Tunnel, error) {
			return tunnel.Tunnel{}, tunnel.ErrTunnelNotFound
		}
		mgr.triggerAgentRetry = func(_ context.Context, _ string, _ int, _ string) {
			retryCount.Add(1)
		}

		if err := mgr.CheckTunnelReady(t.Context(), dev, ver173); !errors.Is(err, ErrExternalTunnelPending) {
			t.Fatalf("CheckTunnelReady = %v, want ErrExternalTunnelPending", err)
		}
		if _, err := mgr.GetOrEnsureTunnel(t.Context(), dev, ver173); !errors.Is(err, ErrExternalTunnelPending) {
			t.Fatalf("GetOrEnsureTunnel = %v, want ErrExternalTunnelPending", err)
		}
		if retryCount.Load() != 1 {
			t.Fatalf("期望触发 1 次 /retry，实际: %d", retryCount.Load())
		}
	})

	t.Run("代理运行中触发 /retry 后建连成功并返回增强设备", func(t *testing.T) {
		var retried atomic.Bool
		mgr := newGoIOSTunnelManager()
		mgr.retryInterval = time.Millisecond
		mgr.maxExternalWaitAttempts = 5
		mgr.isAgentRunning = func() bool { return true }
		mgr.triggerAgentRetry = func(_ context.Context, _ string, _ int, _ string) {
			retried.Store(true)
		}
		mgr.tunnelInfoForDevice = func(udid, _ string, _ int) (tunnel.Tunnel, error) {
			if !retried.Load() {
				return tunnel.Tunnel{}, tunnel.ErrTunnelNotFound
			}
			return tunnel.Tunnel{
				Address: "fdef:1c31:b962::1",
				RsdPort: 63637,
				Udid:    udid,
			}, nil
		}
		mgr.attachRSD = func(base ios.DeviceEntry, tun tunnel.Tunnel) (ios.DeviceEntry, error) {
			out := base
			out.Address = tun.Address
			return out, nil
		}

		enhanced, err := mgr.GetOrEnsureTunnel(t.Context(), dev, ver173)
		if err != nil {
			t.Fatalf("GetOrEnsureTunnel 失败: %v", err)
		}
		if enhanced.Address != "fdef:1c31:b962::1" {
			t.Fatalf("期望绑定隧道地址 fdef:1c31:b962::1，实际: %s", enhanced.Address)
		}
	})

	t.Run("外部隧道已建连但 RSD 握手失败时返回 ErrExternalTunnelRSDUnavailable", func(t *testing.T) {
		mgr := newGoIOSTunnelManager()
		mgr.retryInterval = time.Millisecond
		mgr.maxExternalWaitAttempts = 2
		mgr.isAgentRunning = func() bool { return true }
		mgr.tunnelInfoForDevice = func(udid, _ string, _ int) (tunnel.Tunnel, error) {
			return tunnel.Tunnel{
				Address: "fdef:1c31:b962::1",
				RsdPort: 63637,
				Udid:    udid,
			}, nil
		}
		mgr.attachRSD = func(_ ios.DeviceEntry, _ tunnel.Tunnel) (ios.DeviceEntry, error) {
			return ios.DeviceEntry{}, errors.New("service 'com.apple.instruments.dtservicehub' not available in RSD")
		}

		if err := mgr.CheckTunnelReady(t.Context(), dev, ver173); !errors.Is(err, ErrExternalTunnelRSDUnavailable) {
			t.Fatalf("CheckTunnelReady = %v, want ErrExternalTunnelRSDUnavailable", err)
		}
		if _, err := mgr.GetOrEnsureTunnel(t.Context(), dev, ver173); !errors.Is(err, ErrExternalTunnelRSDUnavailable) {
			t.Fatalf("GetOrEnsureTunnel = %v, want ErrExternalTunnelRSDUnavailable", err)
		}
	})
}
