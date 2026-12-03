package driver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/tunnel"
)

var (
	// ErrPrivilegedTunnelRequired 表示启动 iOS 17.0–17.3 内核隧道代理需要 root / 管理员权限。
	ErrPrivilegedTunnelRequired = errors.New("启动 iOS 17.0–17.3 内核隧道需要管理员权限（请通过 App 授权或 sudo 运行）")
)

const (
	defaultTunnelAgentHost     = "127.0.0.1"
	tunnelPollInterval         = 1500 * time.Millisecond
	parentWatchdogInterval     = 2 * time.Second
	tunnelUpdateAttemptTimeout = 12 * time.Second
)

// TunnelAgentConfig 描述 iOS 17.0–17.3 内核级隧道代理守护进程的运行参数。
type TunnelAgentConfig struct {
	Host         string
	Port         int
	PairDir      string
	UDID         string
	PauseRemoted bool
	ParentPID    int
}

type tunnelAgentStore interface {
	FirstUpdateCompleted() bool
	ListTunnels() ([]tunnel.Tunnel, error)
	FindTunnel(udid string) (tunnel.Tunnel, error)
	RemoveTunnel(ctx context.Context, serialNumber string) error
}

// RunTunnelAgent 启动与 go-ios TunnelInfo API 兼容的内核隧道守护进程（专用于 iOS 17.0–17.3）。
// 运行期间在 macOS 上按需挂起 remoted 以避免抢占 USB NCM 接口，并在退出或父进程死亡时自动恢复。
func RunTunnelAgent(ctx context.Context, cfg TunnelAgentConfig, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	if os.Geteuid() != 0 {
		return ErrPrivilegedTunnelRequired
	}

	host := cmp.Or(strings.TrimSpace(cfg.Host), defaultTunnelAgentHost)
	port := cfg.Port
	if port <= 0 {
		port = ios.HttpApiPort()
	}
	pairDir := strings.TrimSpace(cfg.PairDir)
	if pairDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("解析用户主目录失败: %w", err)
		}
		pairDir = filepath.Join(home, ".locmock", "tunnel-pairs")
	}

	// go-ios 的 PairRecordManager 要求 peers 子目录提前存在，否则 StoreDeviceInfo 会报错。
	if err := os.MkdirAll(filepath.Join(pairDir, "peers"), 0o755); err != nil {
		return fmt.Errorf("创建隧道配对目录失败: %w", err)
	}

	// 先监听本地端口，避免重复启动或端口占用时误挂起 remoted。
	listenAddr := net.JoinHostPort(host, strconv.Itoa(port))
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("监听本地隧道信息端口 %s 失败: %w", listenAddr, err)
	}
	defer ln.Close()

	pausedRemoted := false
	if runtime.GOOS == "darwin" && cfg.PauseRemoted {
		if err := pauseRemoted(logger); err != nil {
			logger.Warn("挂起系统 remoted 进程失败（可能未运行），将继续尝试建连", "error", err)
		} else {
			pausedRemoted = true
			defer resumeRemoted(logger)
		}
	}

	pm, err := tunnel.NewPairRecordManager(pairDir)
	if err != nil {
		return fmt.Errorf("初始化远程配对记录管理器失败: %w", err)
	}

	// userspaceTUN=false 表示使用内核 utun 隧道，从而支持 iOS 17.0–17.3 的 QUIC NCM 隧道。
	tm := tunnel.NewTunnelManagerForDevice(pm, false, strings.TrimSpace(cfg.UDID), port)
	defer func() {
		if closeErr := tm.Close(); closeErr != nil {
			logger.Warn("关闭隧道管理器时出现警告", "error", closeErr)
		}
	}()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// 立即同步一次当前已连 USB 设备，尽量缩短 /ready 等待时间。
	firstCtx, firstCancel := context.WithTimeout(runCtx, tunnelUpdateAttemptTimeout)
	if err := tm.UpdateTunnels(firstCtx); err != nil {
		logger.Debug("首次更新设备隧道状态未立即完成，将在后台继续重试", "error", err)
	}
	firstCancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(tunnelPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				uCtx, uCancel := context.WithTimeout(runCtx, tunnelUpdateAttemptTimeout)
				if err := tm.UpdateTunnels(uCtx); err != nil && runCtx.Err() == nil {
					logger.Debug("轮询刷新隧道状态失败", "error", err)
				}
				uCancel()
			}
		}
	}()

	if cfg.ParentPID > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			watchParentProcess(runCtx, cfg.ParentPID, cancel, logger)
		}()
	}

	httpServer := &http.Server{
		Handler:           buildTunnelAgentHandler(tm, pausedRemoted, cancel),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErrCh <- err
		}
		close(serveErrCh)
	}()

	logger.Info("iOS 17.0–17.3 内核隧道代理已启动",
		"listen", listenAddr,
		"pairDir", pairDir,
		"udid", cfg.UDID,
		"pausedRemoted", pausedRemoted,
		"parentPID", cfg.ParentPID,
	)

	select {
	case <-runCtx.Done():
		logger.Info("正在优雅关闭 iOS 17.0–17.3 内核隧道代理并恢复系统服务...")
	case serveErr := <-serveErrCh:
		if serveErr != nil {
			cancel()
			wg.Wait()
			return fmt.Errorf("隧道信息 HTTP 服务异常退出: %w", serveErr)
		}
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutdownCancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("关闭隧道代理 HTTP 服务超时", "error", err)
	}
	wg.Wait()
	return nil
}

func buildTunnelAgentHandler(tm tunnelAgentStore, pausedRemoted bool, onShutdown func()) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeTunnelAgentJSON(w, http.StatusOK, map[string]any{
			"status":        "ok",
			"pid":           os.Getpid(),
			"pausedRemoted": pausedRemoted,
		})
	})

	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, _ *http.Request) {
		if tm.FirstUpdateCompleted() {
			writeTunnelAgentJSON(w, http.StatusOK, map[string]any{"ready": true})
			return
		}
		writeTunnelAgentJSON(w, http.StatusServiceUnavailable, map[string]any{"ready": false})
	})

	shutdownHandler := func(w http.ResponseWriter, _ *http.Request) {
		writeTunnelAgentJSON(w, http.StatusOK, map[string]any{"shuttingDown": true})
		if onShutdown != nil {
			go func() {
				time.Sleep(100 * time.Millisecond)
				onShutdown()
			}()
		}
	}
	mux.HandleFunc("GET /shutdown", shutdownHandler)
	mux.HandleFunc("POST /shutdown", shutdownHandler)

	mux.HandleFunc("GET /tunnels", func(w http.ResponseWriter, _ *http.Request) {
		tunnels, err := tm.ListTunnels()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if tunnels == nil {
			tunnels = []tunnel.Tunnel{}
		}
		writeTunnelAgentJSON(w, http.StatusOK, tunnels)
	})

	mux.HandleFunc("GET /tunnel/{udid}", func(w http.ResponseWriter, r *http.Request) {
		udid := strings.TrimSpace(r.PathValue("udid"))
		if udid == "" {
			http.Error(w, "missing udid", http.StatusBadRequest)
			return
		}
		t, err := tm.FindTunnel(udid)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if t.Udid == "" {
			http.Error(w, tunnel.ErrTunnelNotFound.Error(), http.StatusNotFound)
			return
		}
		writeTunnelAgentJSON(w, http.StatusOK, t)
	})

	mux.HandleFunc("DELETE /tunnel/{udid}", func(w http.ResponseWriter, r *http.Request) {
		udid := strings.TrimSpace(r.PathValue("udid"))
		if udid == "" {
			http.Error(w, "missing udid", http.StatusBadRequest)
			return
		}
		if err := tm.RemoveTunnel(r.Context(), udid); err != nil {
			if errors.Is(err, tunnel.ErrTunnelNotFound) {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	return mux
}

func writeTunnelAgentJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func pauseRemoted(logger *slog.Logger) error {
	out, err := exec.Command("pkill", "-SIGSTOP", "remoted").CombinedOutput()
	if err != nil {
		return fmt.Errorf("pkill -SIGSTOP remoted: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	logger.Info("已临时挂起 macOS remoted 服务以建立 iOS 17.0–17.3 USB 隧道")
	return nil
}

func resumeRemoted(logger *slog.Logger) {
	if out, err := exec.Command("pkill", "-SIGCONT", "remoted").CombinedOutput(); err != nil {
		logger.Warn("恢复系统 remoted 服务时返回异常", "error", err, "output", strings.TrimSpace(string(out)))
		return
	}
	logger.Info("已恢复 macOS remoted 系统服务")
}

func watchParentProcess(ctx context.Context, parentPID int, onExit func(), logger *slog.Logger) {
	ticker := time.NewTicker(parentWatchdogInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			err := syscall.Kill(parentPID, 0)
			if err != nil && !errors.Is(err, syscall.EPERM) {
				logger.Info("检测到父进程已退出，自动停止内核隧道代理", "parentPID", parentPID, "error", err)
				onExit()
				return
			}
		}
	}
}
