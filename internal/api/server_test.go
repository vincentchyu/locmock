package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vincentchyu/locmock/internal/driver"
	"github.com/vincentchyu/locmock/internal/model"
	"github.com/vincentchyu/locmock/internal/service"
	"github.com/vincentchyu/locmock/internal/store"
)

const testToken = "0123456789abcdef0123456789abcdef"

func newTestAPIServer(t *testing.T, opts ...ServerOption) (*Server, *httptest.Server) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store.New failed: %v", err)
	}
	drv := driver.NewMockDriver(driver.WithMockStepDelay(0))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	dm := service.NewDeviceManager(drv, service.NewEventBroker(), logger)
	ctrl := service.NewLocationController(dm, st, logger)
	t.Cleanup(ctrl.Close)

	srv := NewServer(ctrl, testToken, true, logger, opts...)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func doReq(t *testing.T, method, url, token string, body any) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body failed: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("NewRequest failed: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("HTTP request %s %s failed: %v", method, url, err)
	}
	return resp
}

func TestAPIAuthRequired(t *testing.T) {
	_, ts := newTestAPIServer(t)

	resp := doReq(t, http.MethodGet, ts.URL+"/api/v1/health", "", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	var errResp model.ErrorResponse
	if err := json.NewDecoder(resp.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode error response failed: %v", err)
	}
	if errResp.Error.Code != "unauthorized" {
		t.Fatalf("expected code=unauthorized, got %q", errResp.Error.Code)
	}

	// 错误 token 同样返回 401
	badResp := doReq(t, http.MethodGet, ts.URL+"/api/v1/devices", "wrong-token", nil)
	defer badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", badResp.StatusCode)
	}
}

func TestAPIFullWorkflow(t *testing.T) {
	_, ts := newTestAPIServer(t)

	// 1. Health
	hResp := doReq(t, http.MethodGet, ts.URL+"/api/v1/health", testToken, nil)
	defer hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK {
		t.Fatalf("health status=%d", hResp.StatusCode)
	}
	var health model.HealthResponse
	if err := json.NewDecoder(hResp.Body).Decode(&health); err != nil || !health.Mock || health.Status != "ok" {
		t.Fatalf("unexpected health response: %+v err=%v", health, err)
	}

	// 2. Devices
	dResp := doReq(t, http.MethodGet, ts.URL+"/api/v1/devices", testToken, nil)
	defer dResp.Body.Close()
	var devices model.DevicesResponse
	if err := json.NewDecoder(dResp.Body).Decode(&devices); err != nil || len(devices.Devices) != 1 {
		t.Fatalf("unexpected devices response: %+v err=%v", devices, err)
	}
	udid := devices.Devices[0].UDID

	// 3. Prepare
	pResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/devices/"+udid+"/prepare", testToken, nil)
	defer pResp.Body.Close()
	if pResp.StatusCode != http.StatusOK {
		t.Fatalf("prepare status=%d", pResp.StatusCode)
	}
	var prep model.DeviceResponse
	if err := json.NewDecoder(pResp.Body).Decode(&prep); err != nil || !prep.Device.Ready {
		t.Fatalf("expected prepared device ready=true: %+v err=%v", prep, err)
	}

	// 4. Coord convert (北京天安门)
	cResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/coord/convert", testToken, model.CoordConvertRequest{
		Lat:           39.908722,
		Lng:           116.397499,
		CRS:           model.CRSMapKit,
		AutoConvertCN: true,
	})
	defer cResp.Body.Close()
	var conv model.CoordConvertResponse
	if err := json.NewDecoder(cResp.Body).Decode(&conv); err != nil || !conv.InChinaMainland || !conv.AutoConverted {
		t.Fatalf("unexpected convert response: %+v err=%v", conv, err)
	}

	// 5. Set location
	sResp := doReq(t, http.MethodPut, ts.URL+"/api/v1/devices/"+udid+"/location", testToken, model.SetLocationRequest{
		Lat:           39.908722,
		Lng:           116.397499,
		CRS:           model.CRSMapKit,
		Name:          "天安门",
		AutoConvertCN: true,
	})
	defer sResp.Body.Close()
	if sResp.StatusCode != http.StatusOK {
		t.Fatalf("set location status=%d", sResp.StatusCode)
	}
	var setLoc model.SetLocationResponse
	if err := json.NewDecoder(sResp.Body).Decode(&setLoc); err != nil || !setLoc.Device.Simulating {
		t.Fatalf("unexpected set location resp: %+v err=%v", setLoc, err)
	}

	// 6. Favorites CRUD
	fAddResp := doReq(t, http.MethodPost, ts.URL+"/api/v1/favorites", testToken, model.CreateFavoriteRequest{
		Name:          "东方明珠",
		Note:          "打卡点",
		Lat:           31.239689,
		Lng:           121.499755,
		CRS:           model.CRSMapKit,
		AutoConvertCN: true,
	})
	defer fAddResp.Body.Close()
	var favResp model.FavoriteResponse
	if err := json.NewDecoder(fAddResp.Body).Decode(&favResp); err != nil || favResp.Favorite.ID == "" {
		t.Fatalf("unexpected add favorite resp: %+v err=%v", favResp, err)
	}

	fListResp := doReq(t, http.MethodGet, ts.URL+"/api/v1/favorites", testToken, nil)
	defer fListResp.Body.Close()
	var favList model.FavoritesResponse
	if err := json.NewDecoder(fListResp.Body).Decode(&favList); err != nil || len(favList.Favorites) != 1 {
		t.Fatalf("unexpected list favorites resp: %+v err=%v", favList, err)
	}

	fDelResp := doReq(t, http.MethodDelete, ts.URL+"/api/v1/favorites/"+favResp.Favorite.ID, testToken, nil)
	defer fDelResp.Body.Close()
	if fDelResp.StatusCode != http.StatusOK {
		t.Fatalf("delete favorite status=%d", fDelResp.StatusCode)
	}

	// 7. History list & clear
	hListResp := doReq(t, http.MethodGet, ts.URL+"/api/v1/history", testToken, nil)
	defer hListResp.Body.Close()
	var hist model.HistoryResponse
	if err := json.NewDecoder(hListResp.Body).Decode(&hist); err != nil || len(hist.History) != 1 {
		t.Fatalf("unexpected history resp: %+v err=%v", hist, err)
	}

	hClrResp := doReq(t, http.MethodDelete, ts.URL+"/api/v1/history", testToken, nil)
	defer hClrResp.Body.Close()
	if hClrResp.StatusCode != http.StatusOK {
		t.Fatalf("clear history status=%d", hClrResp.StatusCode)
	}

	// 8. Reset location
	rResp := doReq(t, http.MethodDelete, ts.URL+"/api/v1/devices/"+udid+"/location", testToken, nil)
	defer rResp.Body.Close()
	var resetDev model.DeviceResponse
	if err := json.NewDecoder(rResp.Body).Decode(&resetDev); err != nil || resetDev.Device.Simulating {
		t.Fatalf("expected simulating=false after reset: %+v err=%v", resetDev, err)
	}
}

func TestAPISSEStreamWithQueryToken(t *testing.T) {
	_, ts := newTestAPIServer(t, WithHeartbeatInterval(30*time.Millisecond))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events?token="+testToken, nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext failed: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status=%d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	var sawDevices, sawHeartbeat bool
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: devices") {
			sawDevices = true
		}
		if strings.HasPrefix(line, "event: heartbeat") {
			sawHeartbeat = true
		}
		if sawDevices && sawHeartbeat {
			break
		}
	}
	if !sawDevices || !sawHeartbeat {
		t.Fatalf("expected both devices and heartbeat SSE events (devices=%v heartbeat=%v)", sawDevices, sawHeartbeat)
	}
}
