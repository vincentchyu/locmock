package driver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/danielpaulus/go-ios/ios/tunnel"
)

type fakeTunnelAgentStore struct {
	mu      sync.Mutex
	ready   bool
	tunnels map[string]tunnel.Tunnel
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

func TestBuildTunnelAgentHandlerEndpoints(t *testing.T) {
	store := &fakeTunnelAgentStore{
		ready: false,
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

	// 1. /health 返回 200
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health status = %d, want 200", rec.Code)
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

	// 3. /tunnels 与 /tunnel/{udid}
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

	// 4. DELETE /tunnel/{udid}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/tunnel/UDID-173", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /tunnel/UDID-173 status = %d, want 200", rec.Code)
	}

	// 5. POST /shutdown 触发优雅关闭回调
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/shutdown", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /shutdown status = %d, want 200", rec.Code)
	}
	<-shutdownCh
}

func TestRunTunnelAgentRequiresRootWhenNotPrivileged(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("当前已是 root 进程，跳过非 root 权限校验测试")
	}
	err := RunTunnelAgent(context.Background(), TunnelAgentConfig{}, nil)
	if !errors.Is(err, ErrPrivilegedTunnelRequired) {
		t.Fatalf("expected ErrPrivilegedTunnelRequired, got: %v", err)
	}
}
