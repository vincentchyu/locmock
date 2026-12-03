package service

import (
	"fmt"
	"log/slog"

	"github.com/vincentchyu/locmock/internal/driver"
	"github.com/vincentchyu/locmock/internal/store"
)

// BootstrapConfig 定义初始化核心控制器的统一配置，供 locmockd 与 locmock 共用。
type BootstrapConfig struct {
	DataDir        string
	Mock           bool
	Logger         *slog.Logger
	ControllerOpts []ControllerOption
}

// OpenController 统一完成持久化存储初始化、驱动装配（真实或模拟）以及 LocationController 构建。
func OpenController(cfg BootstrapConfig) (*LocationController, *store.Store, error) {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	st, err := store.New(cfg.DataDir)
	if err != nil {
		return nil, nil, fmt.Errorf("init store: %w", err)
	}

	var drv driver.DeviceDriver
	if cfg.Mock {
		drv = driver.NewMockDriver()
	} else {
		drv, err = driver.NewRealDriver(st.DDICacheDir())
		if err != nil {
			return nil, nil, fmt.Errorf("init real iOS driver: %w", err)
		}
	}

	dm := NewDeviceManager(drv, NewEventBroker(), logger)
	ctrl := NewLocationController(dm, st, logger, cfg.ControllerOpts...)
	return ctrl, st, nil
}
