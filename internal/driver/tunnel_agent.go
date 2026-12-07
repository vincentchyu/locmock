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
	"slices"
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
	remotedSettleDelay         = 400 * time.Millisecond
)

var defaultFastRetryBackoffs = []time.Duration{
	2 * time.Second,
	3 * time.Second,
	4 * time.Second,
	5 * time.Second,
}

// TunnelAgentConfig 描述 iOS 17.0–17.3 内核级隧道代理守护进程的运行参数。
type TunnelAgentConfig struct {
	Host         string
	Port         int
	PairDir      string
	UDID         string
	PauseRemoted bool
	ParentPID    int
}

type tunnelAgentStatus struct {
	ActiveUDIDs   []string
	LastError     string
	LastAttemptAt time.Time
	Retrying      bool
}

type tunnelManagerBackend interface {
	FirstUpdateCompleted() bool
	ListTunnels() ([]tunnel.Tunnel, error)
	FindTunnel(udid string) (tunnel.Tunnel, error)
	RemoveTunnel(ctx context.Context, serialNumber string) error
	UpdateTunnels(ctx context.Context) error
	Close() error
}

type tunnelAgentStore interface {
	FirstUpdateCompleted() bool
	ListTunnels() ([]tunnel.Tunnel, error)
	FindTunnel(udid string) (tunnel.Tunnel, error)
	RemoveTunnel(ctx context.Context, serialNumber string) error
	Status() tunnelAgentStatus
	TriggerRetry()
}

// managedTunnelAgent 统一管理 TunnelManager 生命周期、快速重试重建以及实时运行状态观测。
type managedTunnelAgent struct {
	newManager        func() tunnelManagerBackend
	fastRetryBackoffs []time.Duration
	logger            *slog.Logger
	retryCh           chan struct{}

	mu                     sync.Mutex
	tm                     tunnelManagerBackend
	firstCompleted         bool
	consecutiveEmptyCycles int
	lastResetAt            time.Time
	status                 tunnelAgentStatus
}

func newManagedTunnelAgent(newManager func() tunnelManagerBackend, logger *slog.Logger) *managedTunnelAgent {
	if logger == nil {
		logger = slog.Default()
	}
	return &managedTunnelAgent{
		newManager:        newManager,
		fastRetryBackoffs: slices.Clone(defaultFastRetryBackoffs),
		logger:            logger,
		retryCh:           make(chan struct{}, 1),
		tm:                newManager(),
		lastResetAt:       time.Now(),
		status: tunnelAgentStatus{
			ActiveUDIDs: []string{},
		},
	}
}

func (a *managedTunnelAgent) currentManager() tunnelManagerBackend {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tm
}

func (a *managedTunnelAgent) FirstUpdateCompleted() bool {
	a.mu.Lock()
	completed := a.firstCompleted
	tm := a.tm
	a.mu.Unlock()
	if completed {
		return true
	}
	return tm.FirstUpdateCompleted()
}

func (a *managedTunnelAgent) ListTunnels() ([]tunnel.Tunnel, error) {
	return a.currentManager().ListTunnels()
}

func (a *managedTunnelAgent) FindTunnel(udid string) (tunnel.Tunnel, error) {
	return a.currentManager().FindTunnel(udid)
}

func (a *managedTunnelAgent) RemoveTunnel(ctx context.Context, serialNumber string) error {
	return a.currentManager().RemoveTunnel(ctx, serialNumber)
}

func (a *managedTunnelAgent) Status() tunnelAgentStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return tunnelAgentStatus{
		ActiveUDIDs:   slices.Clone(a.status.ActiveUDIDs),
		LastError:     a.status.LastError,
		LastAttemptAt: a.status.LastAttemptAt,
		Retrying:      a.status.Retrying,
	}
}

func (a *managedTunnelAgent) TriggerRetry() {
	select {
	case a.retryCh <- struct{}{}:
	default:
	}
}

func (a *managedTunnelAgent) Close() error {
	return a.currentManager().Close()
}

// syncOnce 执行一次隧道状态同步；当无活跃隧道且满足快速重试或外部强制触发条件时，
// 重建 TunnelManager 以清除 go-ios 内部私有 failedDevices 退避表。
func (a *managedTunnelAgent) syncOnce(ctx context.Context, forceReset bool) {
	if ctx.Err() != nil {
		return
	}

	tm := a.currentManager()
	existingTunnels, listErr := tm.ListTunnels()
	hasActiveTunnels := listErr == nil && len(existingTunnels) > 0

	shouldReset := false
	if !hasActiveTunnels {
		a.mu.Lock()
		if forceReset {
			shouldReset = a.firstCompleted
		} else if a.firstCompleted && a.consecutiveEmptyCycles > 0 && a.consecutiveEmptyCycles <= len(a.fastRetryBackoffs) {
			delay := a.fastRetryBackoffs[a.consecutiveEmptyCycles-1]
			if time.Since(a.lastResetAt) >= delay {
				shouldReset = true
			}
		}
		if shouldReset {
			a.status.Retrying = true
		}
		a.mu.Unlock()
	}

	if shouldReset {
		a.logger.Info("未检测到活跃内核隧道，正在重置隧道管理器并立即重新握手", "force", forceReset)
		if closeErr := tm.Close(); closeErr != nil {
			a.logger.Debug("重置前关闭旧隧道管理器返回警告", "error", closeErr)
		}
		nextTM := a.newManager()
		a.mu.Lock()
		a.tm = nextTM
		a.lastResetAt = time.Now()
		a.mu.Unlock()
		tm = nextTM
	}

	uCtx, uCancel := context.WithTimeout(ctx, tunnelUpdateAttemptTimeout)
	updateErr := tm.UpdateTunnels(uCtx)
	uCancel()

	if updateErr != nil && ctx.Err() == nil {
		a.logger.Debug("轮询刷新隧道状态失败", "error", updateErr)
	}

	tunnels, err := tm.ListTunnels()
	activeUDIDs := make([]string, 0, len(tunnels))
	if err == nil {
		for _, item := range tunnels {
			if item.Udid != "" {
				activeUDIDs = append(activeUDIDs, item.Udid)
			}
		}
		slices.Sort(activeUDIDs)
	}

	a.mu.Lock()
	a.firstCompleted = a.firstCompleted || tm.FirstUpdateCompleted()
	a.status.ActiveUDIDs = activeUDIDs
	a.status.LastAttemptAt = time.Now()
	a.status.Retrying = false

	switch {
	case len(activeUDIDs) > 0:
		a.consecutiveEmptyCycles = 0
		a.status.LastError = ""
	case updateErr != nil:
		a.consecutiveEmptyCycles++
		a.status.LastError = updateErr.Error()
	case err != nil:
		a.consecutiveEmptyCycles++
		a.status.LastError = err.Error()
	case a.firstCompleted:
		a.consecutiveEmptyCycles++
		a.status.LastError = "正在等待设备完成 QUIC 隧道握手"
	}
	a.mu.Unlock()
}

// RunTunnelAgent 启动与 go-ios TunnelInfo API 兼容的内核隧道守护进程（专用于 iOS 17.0–17.3）。
// 运行期间在 macOS 上按需精确挂起 remoted 以避免抢占 USB NCM 接口，并在退出或父进程死亡时自动恢复。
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

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	pausedRemoted := false
	if runtime.GOOS == "darwin" && cfg.PauseRemoted {
		if err := pauseRemoted(logger); err != nil {
			logger.Warn("挂起系统 remoted 进程失败（可能未运行），将继续尝试建连", "error", err)
		} else {
			pausedRemoted = true
			defer resumeRemoted(logger)
			// 挂起 remoted 后预留短暂缓冲时间，让手机侧旧 USB NCM 会话自然释放。
			if err := sleepWithContext(runCtx, remotedSettleDelay); err != nil {
				return nil
			}
		}
	}

	pm, err := tunnel.NewPairRecordManager(pairDir)
	if err != nil {
		return fmt.Errorf("初始化远程配对记录管理器失败: %w", err)
	}

	udidFilter := strings.TrimSpace(cfg.UDID)
	agent := newManagedTunnelAgent(func() tunnelManagerBackend {
		// userspaceTUN=false 表示使用内核 utun 隧道，从而支持 iOS 17.0–17.3 的 QUIC NCM 隧道。
		return tunnel.NewTunnelManagerForDevice(pm, false, udidFilter, port)
	}, logger)
	defer func() {
		if closeErr := agent.Close(); closeErr != nil {
			logger.Warn("关闭隧道管理器时出现警告", "error", closeErr)
		}
	}()

	httpServer := &http.Server{
		Handler:           buildTunnelAgentHandler(agent, pausedRemoted, cancel),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErrCh <- err
		}
		close(serveErrCh)
	}()

	var wg sync.WaitGroup
	wg.Go(func() {
		// HTTP 服务先行就绪后再在后台执行首轮扫描与快速重试，避免首轮建连耗时阻塞 /health 探针。
		agent.syncOnce(runCtx, false)
		ticker := time.NewTicker(tunnelPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-agent.retryCh:
				agent.syncOnce(runCtx, true)
			case <-ticker.C:
				agent.syncOnce(runCtx, false)
			}
		}
	})

	if cfg.ParentPID > 0 {
		wg.Go(func() {
			watchParentProcess(runCtx, cfg.ParentPID, cancel, logger)
		})
	}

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
		st := tm.Status()
		activeUDIDs := st.ActiveUDIDs
		if activeUDIDs == nil {
			activeUDIDs = []string{}
		}
		writeTunnelAgentJSON(w, http.StatusOK, map[string]any{
			"status":            "ok",
			"pid":               os.Getpid(),
			"pausedRemoted":     pausedRemoted,
			"activeTunnelCount": len(activeUDIDs),
			"activeUdids":       activeUDIDs,
			"lastError":         st.LastError,
		})
	})

	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, _ *http.Request) {
		if tm.FirstUpdateCompleted() {
			writeTunnelAgentJSON(w, http.StatusOK, map[string]any{"ready": true})
			return
		}
		writeTunnelAgentJSON(w, http.StatusServiceUnavailable, map[string]any{"ready": false})
	})

	retryHandler := func(w http.ResponseWriter, _ *http.Request) {
		tm.TriggerRetry()
		writeTunnelAgentJSON(w, http.StatusAccepted, map[string]any{"triggered": true})
	}
	mux.HandleFunc("GET /retry", retryHandler)
	mux.HandleFunc("POST /retry", retryHandler)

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

func sleepWithContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func pauseRemoted(logger *slog.Logger) error {
	// 使用 -x 精确匹配进程名，避免误伤 mediaremoted 等前缀/子串相似进程。
	out, err := exec.Command("pkill", "-SIGSTOP", "-x", "remoted").CombinedOutput()
	if err != nil {
		return fmt.Errorf("pkill -SIGSTOP -x remoted: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	logger.Info("已精确挂起系统 remoted 服务以建立 iOS 17.0–17.3 USB 隧道")
	return nil
}

func resumeRemoted(logger *slog.Logger) {
	if out, err := exec.Command("pkill", "-SIGCONT", "-x", "remoted").CombinedOutput(); err != nil {
		logger.Warn("恢复系统 remoted 服务时返回异常", "error", err, "output", strings.TrimSpace(string(out)))
		return
	}
	logger.Info("已恢复系统 remoted 服务")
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
