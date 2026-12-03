package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vincentchyu/locmock/internal/driver"
	"github.com/vincentchyu/locmock/internal/model"
	"github.com/vincentchyu/locmock/internal/service"
)

// version 定义 CLI 版本号（可通过编译期 -ldflags 注入覆盖）。
var version = "0.1.0"

func main() {
	var (
		mockMode = flag.Bool("mock", false, "使用内置虚拟设备驱动")
		dataDir  = flag.String("data-dir", "", "持久化数据目录（默认 ~/.locmock）")
		asJSON   = flag.Bool("json", false, "以 JSON 格式输出结果")
	)
	flag.Usage = printUsage
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		printUsage()
		os.Exit(2)
	}

	subCmd := args[0]
	subArgs := args[1:]

	if subCmd == "version" {
		ver := strings.TrimPrefix(version, "v")
		fmt.Printf("locmock v%s\n", ver)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if subCmd == "tunnel" {
		tunnelLogger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
			Level: slog.LevelInfo,
		}))
		runTunnel(ctx, subArgs, *dataDir, tunnelLogger)
		return
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	}))

	ctrl, _, err := service.OpenController(service.BootstrapConfig{
		DataDir: *dataDir,
		Mock:    *mockMode,
		Logger:  logger,
	})
	if err != nil {
		fatalf("初始化控制器失败: %v", err)
	}
	defer ctrl.Close()

	switch subCmd {
	case "devices":
		runDevices(ctx, ctrl, *asJSON)
	case "prepare":
		runPrepare(ctx, ctrl, subArgs, *asJSON)
	case "set":
		runSet(ctx, ctrl, subArgs, *asJSON)
	case "reset":
		runReset(ctx, ctrl, subArgs, *asJSON)
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", subCmd)
		printUsage()
		os.Exit(2)
	}
}

func runDevices(ctx context.Context, ctrl *service.LocationController, asJSON bool) {
	devices, err := ctrl.ListDevices(ctx)
	if err != nil {
		fatalf("获取设备列表失败: %v", err)
	}
	if asJSON {
		printJSON(model.DevicesResponse{Devices: devices})
		return
	}
	if len(devices) == 0 {
		fmt.Println("未发现任何已连接的 iOS 设备。")
		return
	}
	for _, dev := range devices {
		fmt.Printf("- %s [%s] | 型号: %s (%s) | iOS %s | 电量: %d%% | 就绪: %v | 模拟中: %v\n",
			dev.Name, dev.UDID, dev.ModelName, dev.ProductType, dev.IOSVersion, dev.BatteryLevel, dev.Ready, dev.Simulating)
	}
}

func runPrepare(ctx context.Context, ctrl *service.LocationController, args []string, asJSON bool) {
	fs := flag.NewFlagSet("prepare", flag.ExitOnError)
	udid := fs.String("udid", "", "目标设备 UDID（仅连接单台设备时可省略）")
	_ = fs.Parse(args)

	targetUDID, err := resolveTargetUDID(ctx, ctrl, *udid)
	if err != nil {
		fatalf("%v", err)
	}

	dev, err := ctrl.PrepareDevice(ctx, targetUDID)
	if err != nil {
		if len(dev.HealthSteps) > 0 && asJSON {
			printJSON(model.DeviceResponse{Device: dev})
		}
		fatalf("准备设备失败: %v", err)
	}

	if asJSON {
		printJSON(model.DeviceResponse{Device: dev})
		return
	}
	fmt.Printf("设备已就绪: %s (%s)\n", dev.Name, dev.UDID)
	for _, s := range dev.HealthSteps {
		fmt.Printf("  [%s] %s - %s\n", s.Status, s.Title, s.Message)
	}
}

func runSet(ctx context.Context, ctrl *service.LocationController, args []string, asJSON bool) {
	fs := flag.NewFlagSet("set", flag.ExitOnError)
	udid := fs.String("udid", "", "目标设备 UDID（仅连接单台设备时可省略）")
	lat := fs.Float64("lat", 0, "纬度（必填）")
	lng := fs.Float64("lng", 0, "经度（必填）")
	crsStr := fs.String("crs", string(model.CRSMapKit), "输入坐标系: mapkit|wgs84|gcj02|bd09")
	name := fs.String("name", "", "地点显示名称")
	autoConvertCN := fs.Bool("auto-convert-cn", true, "是否对中国大陆 MapKit 坐标自动纠偏为 WGS-84")
	hold := fs.Bool("hold", false, "保持会话保活阻塞直到按下 Ctrl+C")
	_ = fs.Parse(args)

	var hasLat, hasLng bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "lat" {
			hasLat = true
		}
		if f.Name == "lng" {
			hasLng = true
		}
	})
	if !hasLat || !hasLng {
		fatalf("必须提供 --lat 与 --lng 参数")
	}

	targetUDID, err := resolveTargetUDID(ctx, ctrl, *udid)
	if err != nil {
		fatalf("%v", err)
	}

	resp, err := ctrl.SetLocation(ctx, targetUDID, model.SetLocationRequest{
		Lat:           *lat,
		Lng:           *lng,
		CRS:           model.CRS(*crsStr),
		Name:          *name,
		AutoConvertCN: *autoConvertCN,
	})
	if err != nil {
		fatalf("设置模拟定位失败: %v", err)
	}

	if asJSON {
		printJSON(resp)
	} else {
		fmt.Printf("定位模拟已激活: %s (%s)\n", resp.Device.Name, resp.Device.UDID)
		fmt.Printf("  地点名称: %s\n", resp.Location.Name)
		fmt.Printf("  展示坐标: %.6f, %.6f\n", resp.Location.DisplayCoord.Lat, resp.Location.DisplayCoord.Lng)
		fmt.Printf("  下发坐标 (WGS-84): %.6f, %.6f (自动纠偏: %v)\n",
			resp.Location.WGS84Coord.Lat, resp.Location.WGS84Coord.Lng, resp.Location.AutoConverted)
	}

	if *hold {
		fmt.Fprintln(os.Stderr, "会话保活中，按 Ctrl+C 停止并退出...")
		<-ctx.Done()
		resetCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = ctrl.ResetLocation(resetCtx, targetUDID)
	}
}

func runReset(ctx context.Context, ctrl *service.LocationController, args []string, asJSON bool) {
	fs := flag.NewFlagSet("reset", flag.ExitOnError)
	udid := fs.String("udid", "", "目标设备 UDID（仅连接单台设备时可省略）")
	_ = fs.Parse(args)

	targetUDID, err := resolveTargetUDID(ctx, ctrl, *udid)
	if err != nil {
		fatalf("%v", err)
	}

	dev, err := ctrl.ResetLocation(ctx, targetUDID)
	if err != nil {
		fatalf("还原真实定位失败: %v", err)
	}

	if asJSON {
		printJSON(model.DeviceResponse{Device: dev})
		return
	}
	fmt.Printf("已停止模拟并恢复真实定位: %s (%s)\n", dev.Name, dev.UDID)
}

func resolveTargetUDID(ctx context.Context, ctrl *service.LocationController, udid string) (string, error) {
	if udid != "" {
		return udid, nil
	}
	devices, err := ctrl.ListDevices(ctx)
	if err != nil {
		return "", fmt.Errorf("枚举设备失败: %w", err)
	}
	switch len(devices) {
	case 0:
		return "", errors.New("未检测到已连接设备")
	case 1:
		return devices[0].UDID, nil
	default:
		return "", fmt.Errorf("检测到 %d 台设备，请使用 --udid 指定目标设备", len(devices))
	}
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "错误: "+format+"\n", args...)
	os.Exit(1)
}

func runTunnel(ctx context.Context, args []string, defaultDataDir string, logger *slog.Logger) {
	fs := flag.NewFlagSet("tunnel", flag.ExitOnError)
	port := fs.Int("port", 60105, "隧道信息 HTTP 监听端口")
	pairDir := fs.String("pair-dir", "", "远程配对记录目录（默认 <data-dir>/tunnel-pairs）")
	udid := fs.String("udid", "", "仅绑定指定设备 UDID（留空则监听全部 USB 设备）")
	parentPID := fs.Int("parent-pid", 0, "监听父进程 PID，父进程退出时自动关闭隧道并恢复 remoted")
	pauseRemoted := fs.Bool("pause-remoted", true, "macOS 下临时挂起 remoted 以建立 iOS 17.0–17.3 USB 隧道并在退出时自动恢复")
	_ = fs.Parse(args)

	resolvedPairDir := *pairDir
	if resolvedPairDir == "" {
		baseDir := defaultDataDir
		if baseDir == "" {
			if home, err := os.UserHomeDir(); err == nil {
				baseDir = filepath.Join(home, ".locmock")
			}
		}
		if baseDir != "" {
			resolvedPairDir = filepath.Join(baseDir, "tunnel-pairs")
		}
	}

	err := driver.RunTunnelAgent(ctx, driver.TunnelAgentConfig{
		Port:         *port,
		PairDir:      resolvedPairDir,
		UDID:         *udid,
		ParentPID:    *parentPID,
		PauseRemoted: *pauseRemoted,
	}, logger)
	if err != nil {
		fatalf("%v", err)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `用法: locmock [--mock] [--data-dir <dir>] [--json] <子命令> [参数]

子命令:
  devices                                   列出已连接设备
  prepare [--udid <udid>]                   执行设备准备（DDI / 隧道）
  set --lat <lat> --lng <lng> [options]     设置设备模拟定位
  reset [--udid <udid>]                     还原设备真实定位
  tunnel [options]                          启动 iOS 17.0–17.3 管理员内核隧道代理（需 sudo）
  version                                   打印当前版本号`)
}
