package driver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielpaulus/go-ios/ios/tunnel"
)

type fakeTunnelAgentStore struct {
	mu           sync.Mutex
	ready        bool
	tunnels      map[string]tunnel.Tunnel
	lastError    string
	retryTrigger int
}

func (f *fakeTunnelAgentStore) FirstUpdateCompleted() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ready
}

func (f *fakeTunnelAgentStore) ListTunnels() ([]tunnel.Tunnel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]tunnel.Tunnel, 0, len(f.tunnels))
	for _, item := range f.tunnels {
		out = append(out, item)
	}
	return out, nil
}

func (f *fakeTunnelAgentStore) FindTunnel(udid string) (tunnel.Tunnel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tunnels[udid], nil
}

func (f *fakeTunnelAgentStore) RemoveTunnel(_ context.Context, serialNumber string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.tunnels[serialNumber]; !ok {
		return tunnel.ErrTunnelNotFound
	}
	delete(f.tunnels, serialNumber)
	return nil
}

func (f *fakeTunnelAgentStore) Status() tunnelAgentStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	udids := make([]string, 0, len(f.tunnels))
	for udid := range f.tunnels {
		udids = append(udids, udid)
	}
	slices.Sort(udids)
	return tunnelAgentStatus{
		ActiveUDIDs: udids,
		LastError:   f.lastError,
	}
}

func (f *fakeTunnelAgentStore) TriggerRetry() {
	f.mu.Lock()
	f.retryTrigger++
	f.mu.Unlock()
}

func TestBuildTunnelAgentHandlerEndpoints(t *testing.T) {
	store := &fakeTunnelAgentStore{
		ready:     false,
		lastError: "",
		tunnels: map[string]tunnel.Tunnel{
			"UDID-173": {
				Address: "fd12::1",
				RsdPort: 58783,
				Udid:    "UDID-173",
			},
		},
	}

	shutdownCh := make(chan struct{}, 1)
	handler := buildTunnelAgentHandler(store, true, func() {
		select {
		case shutdownCh <- struct{}{}:
		default:
		}
	})

	// 1. /health 返回 200 及活跃隧道字段
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health status = %d, want 200", rec.Code)
	}
	var healthResp struct {
		Status            string   `json:"status"`
		ActiveTunnelCount int      `json:"activeTunnelCount"`
		ActiveUDIDs       []string `json:"activeUdids"`
		LastError         string   `json:"lastError"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &healthResp); err != nil {
		t.Fatalf("unmarshal /health failed: %v", err)
	}
	if healthResp.ActiveTunnelCount != 1 || len(healthResp.ActiveUDIDs) != 1 || healthResp.ActiveUDIDs[0] != "UDID-173" {
		t.Fatalf("unexpected /health payload: %+v", healthResp)
	}

	// 2. /ready 未就绪时返回 503，就绪后返回 200
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /ready before ready status = %d, want 503", rec.Code)
	}

	store.mu.Lock()
	store.ready = true
	store.mu.Unlock()

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /ready after ready status = %d, want 200", rec.Code)
	}

	// 3. POST /retry 触发重试信号并返回 202
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/retry", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /retry status = %d, want 202", rec.Code)
	}
	store.mu.Lock()
	retries := store.retryTrigger
	store.mu.Unlock()
	if retries != 1 {
		t.Fatalf("retryTrigger = %d, want 1", retries)
	}

	// 4. /tunnels 与 /tunnel/{udid}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tunnels", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /tunnels status = %d, want 200", rec.Code)
	}
	var list []tunnel.Tunnel
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].Udid != "UDID-173" {
		t.Fatalf("unexpected /tunnels body: %s (err=%v)", rec.Body.String(), err)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tunnel/UDID-173", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /tunnel/UDID-173 status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tunnel/MISSING", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /tunnel/MISSING status = %d, want 404", rec.Code)
	}

	// 5. DELETE /tunnel/{udid}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/tunnel/UDID-173", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /tunnel/UDID-173 status = %d, want 200", rec.Code)
	}

	// 6. POST /shutdown 触发优雅关闭回调
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/shutdown", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /shutdown status = %d, want 200", rec.Code)
	}
	<-shutdownCh
}

type fakeTunnelManagerBackend struct {
	id         int
	failUpdate bool
	tunnels    []tunnel.Tunnel
	closed     atomic.Bool
	firstDone  atomic.Bool
}

func (f *fakeTunnelManagerBackend) FirstUpdateCompleted() bool {
	return f.firstDone.Load()
}

func (f *fakeTunnelManagerBackend) ListTunnels() ([]tunnel.Tunnel, error) {
	return slices.Clone(f.tunnels), nil
}

func (f *fakeTunnelManagerBackend) FindTunnel(udid string) (tunnel.Tunnel, error) {
	for _, item := range f.tunnels {
		if item.Udid == udid {
			return item, nil
		}
	}
	return tunnel.Tunnel{}, nil
}

func (f *fakeTunnelManagerBackend) RemoveTunnel(_ context.Context, _ string) error {
	return tunnel.ErrTunnelNotFound
}

func (f *fakeTunnelManagerBackend) UpdateTunnels(_ context.Context) error {
	f.firstDone.Store(true)
	if f.failUpdate {
		return errors.New("stream 0 canceled by remote with error code 0")
	}
	return nil
}

func (f *fakeTunnelManagerBackend) Close() error {
	f.closed.Store(true)
	return nil
}

func TestManagedTunnelAgentFastRetryAndStatus(t *testing.T) {
	var created []*fakeTunnelManagerBackend
	var seq int
	agent := newManagedTunnelAgent(func() tunnelManagerBackend {
		seq++
		var tunnels []tunnel.Tunnel
		fail := seq == 1
		if !fail {
			tunnels = []tunnel.Tunnel{{Address: "fd00::1", RsdPort: 61234, Udid: "UDID-173"}}
		}
		m := &fakeTunnelManagerBackend{
			id:         seq,
			failUpdate: fail,
			tunnels:    tunnels,
		}
		created = append(created, m)
		return m
	}, nil)
	agent.fastRetryBackoffs = []time.Duration{time.Millisecond}

	// 首次同步失败：应记录错误，尚未重建
	agent.syncOnce(t.Context(), false)
	st := agent.Status()
	if len(st.ActiveUDIDs) != 0 || st.LastError == "" {
		t.Fatalf("期望首次失败记录错误且无活跃隧道，实际: %+v", st)
	}
	if len(created) != 1 {
		t.Fatalf("期望只创建 1 个 manager，实际: %d", len(created))
	}

	// 强制触发重试：应关闭旧 manager 并创建新 manager 完成建连
	agent.syncOnce(t.Context(), true)
	if !created[0].closed.Load() {
		t.Fatalf("期望旧 TunnelManager 在重建前已被关闭")
	}
	if len(created) != 2 {
		t.Fatalf("期望触发重试后重建为第 2 个 manager，实际: %d", len(created))
	}
	st = agent.Status()
	if len(st.ActiveUDIDs) != 1 || st.ActiveUDIDs[0] != "UDID-173" || st.LastError != "" {
		t.Fatalf("期望重试后建连成功并清空错误，实际: %+v", st)
	}
}

func TestRunTunnelAgentRequiresRootWhenNotPrivileged(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("当前已是 root 进程，跳过非 root 权限校验测试")
	}
	err := RunTunnelAgent(t.Context(), TunnelAgentConfig{}, nil)
	if !errors.Is(err, ErrPrivilegedTunnelRequired) {
		t.Fatalf("expected ErrPrivilegedTunnelRequired, got: %v", err)
	}
}
