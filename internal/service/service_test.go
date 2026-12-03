package service

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/vincentchyu/locmock/internal/coord"
	"github.com/vincentchyu/locmock/internal/driver"
	"github.com/vincentchyu/locmock/internal/model"
	"github.com/vincentchyu/locmock/internal/store"
)

func newTestController(t *testing.T, opts ...ControllerOption) (*LocationController, *driver.MockDriver) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store.New failed: %v", err)
	}
	drv := driver.NewMockDriver(driver.WithMockStepDelay(0))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	dm := NewDeviceManager(drv, NewEventBroker(), logger)
	ctrl := NewLocationController(dm, st, logger, opts...)
	t.Cleanup(ctrl.Close)
	return ctrl, drv
}

func TestLocationControllerPrepareSetAndReset(t *testing.T) {
	ctrl, _ := newTestController(t)
	ctx := context.Background()

	events, unsub := ctrl.Devices().SubscribeEvents()
	defer unsub()

	devices, err := ctrl.ListDevices(ctx)
	if err != nil || len(devices) != 1 {
		t.Fatalf("ListDevices failed: devices=%+v err=%v", devices, err)
	}
	udid := devices[0].UDID
	if devices[0].Ready {
		t.Fatalf("expected initial mock device not ready before prepare")
	}

	// Beijing Tiananmen GCJ-02 (MapKit coordinate)
	gcj := model.Coordinate{Lat: 39.908722, Lng: 116.397499}
	resp, err := ctrl.SetLocation(ctx, udid, model.SetLocationRequest{
		Lat:           gcj.Lat,
		Lng:           gcj.Lng,
		CRS:           model.CRSMapKit,
		Name:          "天安门广场",
		AutoConvertCN: true,
	})
	if err != nil {
		t.Fatalf("SetLocation failed: %v", err)
	}
	if !resp.Device.Ready || !resp.Device.Simulating || resp.Device.SessionState != model.SessionStateActive {
		t.Fatalf("unexpected device state after SetLocation: %+v", resp.Device)
	}
	if !resp.Location.AutoConverted {
		t.Fatalf("expected AutoConverted=true for mainland MapKit coord")
	}
	if dist := coord.HaversineDistanceMeters(resp.Location.WGS84Coord, gcj); dist < 100 {
		t.Fatalf("expected WGS84Coord to be unshifted relative to GCJ-02 display coord, dist=%.2fm", dist)
	}

	// 验证历史记录已自动联动写入
	hist := ctrl.ListHistory()
	if len(hist) != 1 || hist[0].Name != "天安门广场" {
		t.Fatalf("expected 1 history item, got %+v", hist)
	}

	// 验证 ResetLocation 还原真实定位
	resetDev, err := ctrl.ResetLocation(ctx, udid)
	if err != nil {
		t.Fatalf("ResetLocation failed: %v", err)
	}
	if resetDev.Simulating || resetDev.SessionState != model.SessionStateIdle || resetDev.CurrentLocation != nil {
		t.Fatalf("unexpected device state after reset: %+v", resetDev)
	}

	// 检查事件流至少收到过 health_progress 和 device_updated
	var gotProgress, gotDeviceUpdated bool
	drain := true
	for drain {
		select {
		case msg := <-events:
			if msg.Event == model.SSEEventHealthProgress {
				gotProgress = true
			}
			if msg.Event == model.SSEEventDeviceUpdated {
				gotDeviceUpdated = true
			}
		default:
			drain = false
		}
	}
	if !gotProgress || !gotDeviceUpdated {
		t.Fatalf("expected SSE events gotProgress=%v gotDeviceUpdated=%v", gotProgress, gotDeviceUpdated)
	}
}

func TestLocationControllerAutoReconnect(t *testing.T) {
	ctrl, drv := newTestController(t, WithKeepAliveInterval(20*time.Millisecond))
	ctx := context.Background()

	devices, err := ctrl.ListDevices(ctx)
	if err != nil {
		t.Fatalf("ListDevices failed: %v", err)
	}
	udid := devices[0].UDID

	if _, err := ctrl.SetLocation(ctx, udid, model.SetLocationRequest{
		Lat:           37.7749,
		Lng:           -122.4194,
		CRS:           model.CRSWGS84,
		Name:          "San Francisco",
		AutoConvertCN: true,
	}); err != nil {
		t.Fatalf("SetLocation failed: %v", err)
	}

	events, unsub := ctrl.Devices().SubscribeEvents()
	defer unsub()

	// 注入一次隧道断连，验证保活协程能自动检测并重连恢复 active 状态
	drv.InjectSessionPingError(udid)

	var sawReconnecting, sawActiveAfterReconnect bool
	deadline := time.After(2 * time.Second)
	for !(sawReconnecting && sawActiveAfterReconnect) {
		select {
		case msg := <-events:
			if msg.Event != model.SSEEventDeviceUpdated {
				continue
			}
			dr, ok := msg.Data.(model.DeviceResponse)
			if !ok {
				continue
			}
			switch dr.Device.SessionState {
			case model.SessionStateReconnecting:
				sawReconnecting = true
			case model.SessionStateActive:
				if sawReconnecting {
					sawActiveAfterReconnect = true
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for auto-reconnect (reconnecting=%v active=%v)", sawReconnecting, sawActiveAfterReconnect)
		}
	}
}

func TestLocationControllerFavoritesCRUD(t *testing.T) {
	ctrl, _ := newTestController(t)

	fav, err := ctrl.AddFavorite(model.CreateFavoriteRequest{
		Name:          "陆家嘴",
		Note:          "上海金融中心",
		Lat:           31.239689,
		Lng:           121.499755,
		CRS:           model.CRSMapKit,
		AutoConvertCN: true,
	})
	if err != nil {
		t.Fatalf("AddFavorite failed: %v", err)
	}
	if len(ctrl.ListFavorites()) != 1 {
		t.Fatalf("expected 1 favorite")
	}
	deleted, err := ctrl.DeleteFavorite(fav.ID)
	if err != nil || !deleted {
		t.Fatalf("DeleteFavorite failed: deleted=%v err=%v", deleted, err)
	}
	if len(ctrl.ListFavorites()) != 0 {
		t.Fatalf("expected 0 favorites after delete")
	}
}

func TestLocationControllerKeepAliveMicroJitterRefresh(t *testing.T) {
	ctrl, _ := newTestController(
		t,
		WithKeepAliveInterval(25*time.Millisecond),
		WithKeepAliveRefresh(true),
		WithKeepAliveJitter(1.0),
	)

	ctx := context.Background()
	resp, err := ctrl.SetLocation(ctx, driver.DefaultMockUDID, model.SetLocationRequest{
		Lat:           39.904105,
		Lng:           116.391390,
		CRS:           model.CRSWGS84,
		Name:          "保活微抖动测试",
		AutoConvertCN: false,
	})
	if err != nil {
		t.Fatalf("SetLocation failed: %v", err)
	}

	// 等待几个保活周期触发主动微抖动重推
	time.Sleep(110 * time.Millisecond)

	dev, err := ctrl.Devices().GetDevice(ctx, driver.DefaultMockUDID)
	if err != nil {
		t.Fatalf("GetDevice failed: %v", err)
	}
	if !dev.Simulating || dev.SessionState != model.SessionStateActive {
		t.Fatalf("expected active simulating device, got simulating=%v state=%s", dev.Simulating, dev.SessionState)
	}
	// 对外展示的基准坐标必须保持原样
	if dev.CurrentLocation == nil || dev.CurrentLocation.WGS84Coord != resp.Location.WGS84Coord {
		t.Fatalf("expected displayed base WGS84 coordinate unchanged: got=%+v want=%+v", dev.CurrentLocation, resp.Location)
	}

	// 检查底层微抖动偏移严格保持在 ~1.5m 内且确实发生了位移
	jittered := applyMicroJitter(resp.Location.WGS84Coord, 1, 1.0)
	if jittered == resp.Location.WGS84Coord {
		t.Fatalf("expected applyMicroJitter to produce non-zero offset")
	}
	dist := coord.HaversineDistanceMeters(resp.Location.WGS84Coord, jittered)
	if dist < 0.8 || dist > 1.3 {
		t.Fatalf("expected ~1m jitter distance, got %.4fm", dist)
	}
}

func TestLocationControllerReconnectFailureMarksNotSimulating(t *testing.T) {
	ctrl, drv := newTestController(
		t,
		WithKeepAliveInterval(25*time.Millisecond),
		WithKeepAliveRefresh(true),
	)

	ctx := context.Background()
	if _, err := ctrl.SetLocation(ctx, driver.DefaultMockUDID, model.SetLocationRequest{
		Lat:           37.334606,
		Lng:           -122.009102,
		CRS:           model.CRSWGS84,
		Name:          "断连告警测试",
		AutoConvertCN: false,
	}); err != nil {
		t.Fatalf("SetLocation failed: %v", err)
	}

	ch, unsub := ctrl.Devices().SubscribeEvents()
	defer unsub()

	// 模拟断连且重连被阻塞
	drv.SetReconnectBlocked(driver.DefaultMockUDID, true)
	drv.InjectSessionPingError(driver.DefaultMockUDID)

	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-ch:
			if msg.Event != model.SSEEventDeviceUpdated {
				continue
			}
			dr, ok := msg.Data.(model.DeviceResponse)
			if !ok {
				continue
			}
			if dr.Device.SessionState == model.SessionStateError {
				if dr.Device.Simulating {
					t.Fatalf("expected Simulating=false when reconnect fails and sessionState=error")
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for sessionState=error and simulating=false")
		}
	}
}
