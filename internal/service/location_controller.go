package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/vincentchyu/locmock/internal/coord"
	"github.com/vincentchyu/locmock/internal/driver"
	"github.com/vincentchyu/locmock/internal/model"
	"github.com/vincentchyu/locmock/internal/store"
)

const (
	defaultKeepAliveInterval     = 3 * time.Second
	defaultKeepAliveJitterMeters = 1.0
	metersPerDegreeLat           = 111320.0
)

// ControllerOption 用于配置 LocationController 的运行参数。
type ControllerOption func(*LocationController)

// WithKeepAliveInterval 设置后台定位会话保活检测间隔。
func WithKeepAliveInterval(d time.Duration) ControllerOption {
	return func(c *LocationController) {
		if d > 0 {
			c.keepAliveInterval = d
		}
	}
}

// WithKeepAliveRefresh 控制是否在保活周期内主动重推微抖动坐标以持续触发系统定位刷新。
func WithKeepAliveRefresh(enabled bool) ControllerOption {
	return func(c *LocationController) {
		c.keepAliveRefresh = enabled
	}
}

// WithKeepAliveJitter 设置保活刷新时的微抖动半径（单位：米），避免设备长时间静止后被融合定位覆盖。
func WithKeepAliveJitter(meters float64) ControllerOption {
	return func(c *LocationController) {
		if meters >= 0 {
			c.keepAliveJitterMeters = meters
		}
	}
}

type managedDeviceSession struct {
	mu            sync.Mutex
	session       driver.LocationSession
	cancelKeep    context.CancelFunc
	lastLocation  *model.SimulatedLocation
	keepAliveTick uint64
}

// LocationController 是定位模拟系统的唯一调度中枢，供 HTTP API 与 CLI 共用。
type LocationController struct {
	devices               *DeviceManager
	store                 *store.Store
	logger                *slog.Logger
	keepAliveInterval     time.Duration
	keepAliveRefresh      bool
	keepAliveJitterMeters float64

	sessionsMu sync.Mutex
	sessions   map[string]*managedDeviceSession
}

// NewLocationController 创建统一定位调度控制器。
func NewLocationController(devices *DeviceManager, st *store.Store, logger *slog.Logger, opts ...ControllerOption) *LocationController {
	if logger == nil {
		logger = slog.Default()
	}
	c := &LocationController{
		devices:               devices,
		store:                 st,
		logger:                logger,
		keepAliveInterval:     defaultKeepAliveInterval,
		keepAliveRefresh:      true,
		keepAliveJitterMeters: defaultKeepAliveJitterMeters,
		sessions:              make(map[string]*managedDeviceSession),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Devices 返回关联的设备管理器。
func (c *LocationController) Devices() *DeviceManager {
	return c.devices
}

// ListDevices 列出全部设备及其当前状态。
func (c *LocationController) ListDevices(ctx context.Context) ([]model.DeviceInfo, error) {
	return c.devices.ListDevices(ctx)
}

// InspectDeviceHealth 对指定设备执行 5 步只读健康检查。
func (c *LocationController) InspectDeviceHealth(ctx context.Context, udid string) (model.DeviceInfo, error) {
	return c.devices.InspectHealth(ctx, udid)
}

// PrepareDevice 为指定设备执行准备流程（开发者模式、DDI 挂载与安全隧道）。
func (c *LocationController) PrepareDevice(ctx context.Context, udid string) (model.DeviceInfo, error) {
	ms := c.getManagedSession(udid)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return c.devices.PrepareDevice(ctx, udid)
}

// SetLocation 归一化输入坐标、保障设备就绪、通过持久会话下发 WGS-84 坐标并记录历史。
func (c *LocationController) SetLocation(ctx context.Context, udid string, req model.SetLocationRequest) (model.SetLocationResponse, error) {
	crs := cmp.Or(req.CRS, model.CRSWGS84)
	wgs84, converted, err := coord.NormalizeToWGS84(
		model.Coordinate{Lat: req.Lat, Lng: req.Lng},
		crs,
		req.AutoConvertCN,
	)
	if err != nil {
		return model.SetLocationResponse{}, err
	}
	displayCoord := coord.ProjectForMapKit(wgs84, req.AutoConvertCN)

	ms := c.getManagedSession(udid)
	ms.mu.Lock()
	defer ms.mu.Unlock()

	dev, err := c.devices.GetDevice(ctx, udid)
	if err != nil {
		return model.SetLocationResponse{}, err
	}
	if !dev.Ready {
		dev, err = c.devices.PrepareDevice(ctx, udid)
		if err != nil {
			return model.SetLocationResponse{}, fmt.Errorf("prepare device before location simulation: %w", err)
		}
	}

	if ms.session == nil {
		sess, err := c.devices.Driver().StartSession(ctx, udid)
		if err != nil {
			c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
				d.SessionState = model.SessionStateError
			})
			return model.SetLocationResponse{}, fmt.Errorf("start location session: %w", err)
		}
		ms.session = sess
	}

	if err := ms.session.UpdateLocation(ctx, wgs84); err != nil {
		// 若已有会话失效，自动重连一次再下发，避免瞬时断连影响体验。
		_ = ms.session.Close()
		ms.session = nil
		sess, reconnectErr := c.devices.Driver().StartSession(ctx, udid)
		if reconnectErr != nil {
			c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
				d.SessionState = model.SessionStateError
			})
			return model.SetLocationResponse{}, fmt.Errorf("update location failed (%v) and reconnect failed: %w", err, reconnectErr)
		}
		if updateErr := sess.UpdateLocation(ctx, wgs84); updateErr != nil {
			_ = sess.Close()
			c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
				d.SessionState = model.SessionStateError
			})
			return model.SetLocationResponse{}, fmt.Errorf("update location after reconnect: %w", updateErr)
		}
		ms.session = sess
	}

	name := cmp.Or(req.Name, fmt.Sprintf("%.5f, %.5f", displayCoord.Lat, displayCoord.Lng))
	simLoc := model.SimulatedLocation{
		Name:          name,
		DisplayCoord:  displayCoord,
		WGS84Coord:    wgs84,
		InputCRS:      crs,
		AutoConverted: converted,
		UpdatedAt:     model.NowUTC(),
	}
	ms.lastLocation = &simLoc

	c.ensureKeepAliveLocked(udid, ms)

	updatedDev, ok := c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
		locCopy := simLoc
		d.Ready = true
		d.Simulating = true
		d.SessionState = model.SessionStateActive
		d.CurrentLocation = &locCopy
	})
	if !ok {
		updatedDev = dev
	}

	if c.store != nil {
		if _, err := c.store.AddHistory(model.HistoryItem{
			Name:         name,
			DeviceUDID:   updatedDev.UDID,
			DeviceName:   updatedDev.Name,
			WGS84Coord:   wgs84,
			DisplayCoord: displayCoord,
			UsedAt:       simLoc.UpdatedAt,
		}); err != nil {
			c.logger.Warn("保存模拟历史记录失败", "udid", udid, "error", err)
		}
	}

	return model.SetLocationResponse{
		Device:   updatedDev,
		Location: simLoc,
	}, nil
}

// ResetLocation 停止指定设备的模拟定位，恢复真实 GPS 并关闭保活会话。
func (c *LocationController) ResetLocation(ctx context.Context, udid string) (model.DeviceInfo, error) {
	ms := c.getManagedSession(udid)
	ms.mu.Lock()
	defer ms.mu.Unlock()

	if ms.cancelKeep != nil {
		ms.cancelKeep()
		ms.cancelKeep = nil
	}
	ms.lastLocation = nil

	dev, err := c.devices.GetDevice(ctx, udid)
	if err != nil {
		return model.DeviceInfo{}, err
	}

	if ms.session != nil {
		stopErr := ms.session.StopLocation(ctx)
		closeErr := ms.session.Close()
		ms.session = nil
		if stopErr != nil {
			return model.DeviceInfo{}, fmt.Errorf("stop location simulation: %w", stopErr)
		}
		if closeErr != nil {
			c.logger.Warn("关闭定位会话资源时出现警告", "udid", udid, "error", closeErr)
		}
	} else if dev.Ready {
		// 针对短生命周期 CLI 独立调用 reset 的场景，按需建立短会话显式下发还原命令。
		if sess, startErr := c.devices.Driver().StartSession(ctx, udid); startErr == nil {
			stopErr := sess.StopLocation(ctx)
			_ = sess.Close()
			if stopErr != nil {
				return model.DeviceInfo{}, fmt.Errorf("stop location via transient session: %w", stopErr)
			}
		}
	}

	updatedDev, _ := c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
		d.Simulating = false
		d.SessionState = model.SessionStateIdle
		d.CurrentLocation = nil
	})
	return updatedDev, nil
}

// ConvertCoord 执行纯坐标转换与纠偏测算。
func (c *LocationController) ConvertCoord(req model.CoordConvertRequest) (model.CoordConvertResponse, error) {
	crs := cmp.Or(req.CRS, model.CRSWGS84)
	return coord.Convert(model.Coordinate{Lat: req.Lat, Lng: req.Lng}, crs, req.AutoConvertCN)
}

// ListFavorites 返回全部收藏地点。
func (c *LocationController) ListFavorites() []model.Favorite {
	if c.store == nil {
		return []model.Favorite{}
	}
	return c.store.ListFavorites()
}

// AddFavorite 归一化坐标并新增收藏地点。
func (c *LocationController) AddFavorite(req model.CreateFavoriteRequest) (model.Favorite, error) {
	if c.store == nil {
		return model.Favorite{}, errors.New("store is not configured")
	}
	crs := cmp.Or(req.CRS, model.CRSWGS84)
	wgs84, _, err := coord.NormalizeToWGS84(model.Coordinate{Lat: req.Lat, Lng: req.Lng}, crs, req.AutoConvertCN)
	if err != nil {
		return model.Favorite{}, err
	}
	displayCoord := coord.ProjectForMapKit(wgs84, req.AutoConvertCN)
	name := cmp.Or(req.Name, fmt.Sprintf("%.5f, %.5f", displayCoord.Lat, displayCoord.Lng))

	return c.store.AddFavorite(model.Favorite{
		Name:         name,
		Note:         req.Note,
		WGS84Coord:   wgs84,
		DisplayCoord: displayCoord,
	})
}

// DeleteFavorite 删除指定 ID 的收藏项。
func (c *LocationController) DeleteFavorite(id string) (bool, error) {
	if c.store == nil {
		return false, errors.New("store is not configured")
	}
	return c.store.DeleteFavorite(id)
}

// ListHistory 返回模拟定位历史记录。
func (c *LocationController) ListHistory() []model.HistoryItem {
	if c.store == nil {
		return []model.HistoryItem{}
	}
	return c.store.ListHistory()
}

// ClearHistory 清空全部模拟历史记录。
func (c *LocationController) ClearHistory() error {
	if c.store == nil {
		return errors.New("store is not configured")
	}
	return c.store.ClearHistory()
}

// Close 停止所有设备的后台保活循环并释放底层会话句柄。
func (c *LocationController) Close() {
	c.sessionsMu.Lock()
	all := make([]*managedDeviceSession, 0, len(c.sessions))
	for _, ms := range c.sessions {
		all = append(all, ms)
	}
	c.sessionsMu.Unlock()

	for _, ms := range all {
		ms.mu.Lock()
		if ms.cancelKeep != nil {
			ms.cancelKeep()
			ms.cancelKeep = nil
		}
		if ms.session != nil {
			_ = ms.session.Close()
			ms.session = nil
		}
		ms.mu.Unlock()
	}
}

func (c *LocationController) getManagedSession(udid string) *managedDeviceSession {
	c.sessionsMu.Lock()
	defer c.sessionsMu.Unlock()
	if ms, ok := c.sessions[udid]; ok {
		return ms
	}
	ms := &managedDeviceSession{}
	c.sessions[udid] = ms
	return ms
}

func (c *LocationController) ensureKeepAliveLocked(udid string, ms *managedDeviceSession) {
	if ms.cancelKeep != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ms.cancelKeep = cancel
	interval := c.keepAliveInterval
	go c.runKeepAliveLoop(ctx, udid, ms, interval)
}

func (c *LocationController) runKeepAliveLoop(ctx context.Context, udid string, ms *managedDeviceSession, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.checkAndHealSession(ctx, udid, ms)
		}
	}
}

func (c *LocationController) checkAndHealSession(ctx context.Context, udid string, ms *managedDeviceSession) {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	if ctx.Err() != nil || ms.session == nil || ms.lastLocation == nil {
		return
	}

	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	var probeErr error
	if c.keepAliveRefresh {
		// 周期性附加约 1 米级自然微抖动重推坐标，持续触发微信等融合定位应用刷新位置并真实探测 DVT 通道活性。
		ms.keepAliveTick++
		refreshCoord := applyMicroJitter(ms.lastLocation.WGS84Coord, ms.keepAliveTick, c.keepAliveJitterMeters)
		probeErr = ms.session.UpdateLocation(probeCtx, refreshCoord)
	} else {
		probeErr = ms.session.Ping(probeCtx)
	}
	cancel()
	if probeErr == nil {
		return
	}

	c.logger.Warn("检测到设备定位会话断开，正在尝试自动重连", "udid", udid, "error", probeErr)
	c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
		d.Simulating = false
		d.SessionState = model.SessionStateReconnecting
	})

	_ = ms.session.Close()
	ms.session = nil

	reconnCtx, reconnCancel := context.WithTimeout(ctx, 10*time.Second)
	defer reconnCancel()

	sess, err := c.devices.Driver().StartSession(reconnCtx, udid)
	if err != nil {
		c.logger.Error("定位会话自动重连失败，已标记停止模拟", "udid", udid, "error", err)
		c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
			d.Simulating = false
			d.SessionState = model.SessionStateError
		})
		return
	}

	if err := sess.UpdateLocation(reconnCtx, ms.lastLocation.WGS84Coord); err != nil {
		_ = sess.Close()
		c.logger.Error("重连后重新下发坐标失败，已标记停止模拟", "udid", udid, "error", err)
		c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
			d.Simulating = false
			d.SessionState = model.SessionStateError
		})
		return
	}

	ms.session = sess
	c.devices.UpdateDeviceState(udid, func(d *model.DeviceInfo) {
		locCopy := *ms.lastLocation
		d.Simulating = true
		d.SessionState = model.SessionStateActive
		d.CurrentLocation = &locCopy
	})
}

// applyMicroJitter 在基准 WGS-84 坐标周围生成固定步长的微小正交偏移，避免长期静止后坐标飘远或被忽略刷新。
func applyMicroJitter(base model.Coordinate, tick uint64, radiusMeters float64) model.Coordinate {
	if radiusMeters <= 0 {
		return base
	}
	dLat := radiusMeters / metersPerDegreeLat
	cosLat := math.Cos(base.Lat * math.Pi / 180.0)
	if math.Abs(cosLat) < 0.1 {
		cosLat = 0.1
	}
	dLng := radiusMeters / (metersPerDegreeLat * cosLat)

	switch tick % 4 {
	case 0:
		return model.Coordinate{Lat: base.Lat + dLat, Lng: base.Lng}
	case 1:
		return model.Coordinate{Lat: base.Lat, Lng: base.Lng + dLng}
	case 2:
		return model.Coordinate{Lat: base.Lat - dLat, Lng: base.Lng}
	default:
		return model.Coordinate{Lat: base.Lat, Lng: base.Lng - dLng}
	}
}
