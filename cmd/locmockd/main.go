package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/vincentchyu/locmock/internal/api"
	"github.com/vincentchyu/locmock/internal/service"
)

type readyHandshake struct {
	Port  int    `json:"port"`
	PID   int    `json:"pid"`
	Token string `json:"token"`
	Mock  bool   `json:"mock"`
}

func main() {
	var (
		mockMode  = flag.Bool("mock", false, "使用内置虚拟 iPhone 16 Pro 驱动（无需真实设备）")
		dataDir   = flag.String("data-dir", "", "持久化数据目录（默认 ~/.locmock）")
		addr      = flag.String("addr", "127.0.0.1:0", "HTTP 监听地址")
		keepAlive = flag.Bool("keep-alive", false, "保持进程运行（忽略 stdin EOF，仅响应信号退出）")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	token, err := resolveToken()
	if err != nil {
		logger.Error("生成访问令牌失败", "error", err)
		os.Exit(1)
	}

	ctrl, _, err := service.OpenController(service.BootstrapConfig{
		DataDir: *dataDir,
		Mock:    *mockMode,
		Logger:  logger,
	})
	if err != nil {
		logger.Error("初始化定位控制器失败", "error", err)
		os.Exit(1)
	}
	defer ctrl.Close()

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		logger.Error("监听本地端口失败", "addr", *addr, "error", err)
		os.Exit(1)
	}

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		logger.Error("无法解析监听端口")
		os.Exit(1)
	}

	apiServer := api.NewServer(ctrl, token, *mockMode, logger)
	httpServer := &http.Server{
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// 就绪后向 stdout 输出唯一一行结构化握手 JSON，日志全部留在 stderr。
	handshake, err := json.Marshal(readyHandshake{
		Port:  tcpAddr.Port,
		PID:   os.Getpid(),
		Token: token,
		Mock:  *mockMode,
	})
	if err != nil {
		logger.Error("序列化握手信息失败", "error", err)
		os.Exit(1)
	}
	if _, err := fmt.Fprintln(os.Stdout, string(handshake)); err != nil {
		logger.Error("输出握手信息失败", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if !*keepAlive {
		go watchStdinEOF(stop, logger)
	}

	errCh := make(chan error, 1)
	go func() {
		if serveErr := httpServer.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("收到退出信号，正在优雅关闭 locmockd")
	case serveErr := <-errCh:
		if serveErr != nil {
			logger.Error("HTTP 服务异常退出", "error", serveErr)
			os.Exit(1)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("HTTP 服务优雅关闭超时", "error", err)
	}
}

func resolveToken() (string, error) {
	if envToken := os.Getenv("LOCMOCK_TOKEN"); envToken != "" {
		return envToken, nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func watchStdinEOF(onEOF context.CancelFunc, logger *slog.Logger) {
	_, err := io.Copy(io.Discard, os.Stdin)
	if err != nil {
		logger.Debug("读取 stdin 结束", "error", err)
	}
	logger.Info("检测到父进程 stdin 关闭 (EOF)，自动触发优雅关闭")
	onEOF()
}
