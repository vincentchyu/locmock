package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/vincentchyu/locmock/internal/coord"
	"github.com/vincentchyu/locmock/internal/driver"
	"github.com/vincentchyu/locmock/internal/model"
	"github.com/vincentchyu/locmock/internal/service"
)

// Version 定义服务版本号（可通过编译期 -ldflags 注入覆盖）。
var Version = "0.1.0"

const (
	defaultHeartbeatInterval = 15 * time.Second
	maxRequestBodyBytes      = 1 << 20 // 1 MiB
)

// ServerOption 用于配置 HTTP API 服务器行为。
type ServerOption func(*Server)

// WithHeartbeatInterval 设置 SSE 心跳推送间隔。
func WithHeartbeatInterval(d time.Duration) ServerOption {
	return func(s *Server) {
		if d > 0 {
			s.heartbeatInterval = d
		}
	}
}

// Server 提供本地 127.0.0.1 HTTP REST API 与 SSE 实时事件流。
type Server struct {
	ctrl              *service.LocationController
	token             string
	mock              bool
	logger            *slog.Logger
	heartbeatInterval time.Duration
	mux               *http.ServeMux
	handler           http.Handler
}

// NewServer 创建并挂载全部路由与鉴权中间件。
func NewServer(ctrl *service.LocationController, token string, mock bool, logger *slog.Logger, opts ...ServerOption) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		ctrl:              ctrl,
		token:             token,
		mock:              mock,
		logger:            logger,
		heartbeatInterval: defaultHeartbeatInterval,
		mux:               http.NewServeMux(),
	}
	for _, opt := range opts {
		opt(s)
	}
	s.registerRoutes()
	s.handler = s.authMiddleware(s.mux)
	return s
}

// Handler 返回挂载了鉴权与路由的顶层 http.Handler。
func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/devices", s.handleListDevices)
	s.mux.HandleFunc("POST /api/v1/devices/{udid}/prepare", s.handlePrepareDevice)
	s.mux.HandleFunc("PUT /api/v1/devices/{udid}/location", s.handleSetLocation)
	s.mux.HandleFunc("DELETE /api/v1/devices/{udid}/location", s.handleResetLocation)
	s.mux.HandleFunc("POST /api/v1/coord/convert", s.handleCoordConvert)
	s.mux.HandleFunc("GET /api/v1/favorites", s.handleListFavorites)
	s.mux.HandleFunc("POST /api/v1/favorites", s.handleCreateFavorite)
	s.mux.HandleFunc("DELETE /api/v1/favorites/{id}", s.handleDeleteFavorite)
	s.mux.HandleFunc("GET /api/v1/history", s.handleListHistory)
	s.mux.HandleFunc("DELETE /api/v1/history", s.handleClearHistory)
	s.mux.HandleFunc("GET /api/v1/events", s.handleEvents)
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			next.ServeHTTP(w, r)
			return
		}

		provided := extractBearerToken(r.Header.Get("Authorization"))
		if provided == "" && r.URL.Path == "/api/v1/events" {
			provided = r.URL.Query().Get("token")
		}

		if s.token == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "缺少或无效的访问令牌")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func extractBearerToken(header string) string {
	const prefix = "Bearer "
	if len(header) <= len(prefix) {
		return ""
	}
	if !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, model.HealthResponse{
		Status:  "ok",
		Version: Version,
		Mock:    s.mock,
	})
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.ctrl.ListDevices(r.Context())
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model.DevicesResponse{Devices: devices})
}

func (s *Server) handlePrepareDevice(w http.ResponseWriter, r *http.Request) {
	udid := r.PathValue("udid")
	if udid == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "缺少设备 UDID")
		return
	}
	dev, err := s.ctrl.PrepareDevice(r.Context(), udid)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model.DeviceResponse{Device: dev})
}

func (s *Server) handleSetLocation(w http.ResponseWriter, r *http.Request) {
	udid := r.PathValue("udid")
	if udid == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "缺少设备 UDID")
		return
	}
	var req model.SetLocationRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	resp, err := s.ctrl.SetLocation(r.Context(), udid, req)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleResetLocation(w http.ResponseWriter, r *http.Request) {
	udid := r.PathValue("udid")
	if udid == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "缺少设备 UDID")
		return
	}
	dev, err := s.ctrl.ResetLocation(r.Context(), udid)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model.DeviceResponse{Device: dev})
}

func (s *Server) handleCoordConvert(w http.ResponseWriter, r *http.Request) {
	var req model.CoordConvertRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	resp, err := s.ctrl.ConvertCoord(req)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListFavorites(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, model.FavoritesResponse{
		Favorites: s.ctrl.ListFavorites(),
	})
}

func (s *Server) handleCreateFavorite(w http.ResponseWriter, r *http.Request) {
	var req model.CreateFavoriteRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	fav, err := s.ctrl.AddFavorite(req)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model.FavoriteResponse{Favorite: fav})
}

func (s *Server) handleDeleteFavorite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "缺少收藏 ID")
		return
	}
	deleted, err := s.ctrl.DeleteFavorite(id)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "not_found", "收藏项不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleListHistory(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, model.HistoryResponse{
		History: s.ctrl.ListHistory(),
	})
}

func (s *Server) handleClearHistory(w http.ResponseWriter, _ *http.Request) {
	if err := s.ctrl.ClearHistory(); err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"cleared": true})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal_error", "当前响应不支持流式推送")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	events, unsub := s.ctrl.Devices().SubscribeEvents()
	defer unsub()

	// 连接建立后立即推送一次当前设备列表快照，方便前端同步首屏。
	if devices, err := s.ctrl.ListDevices(r.Context()); err == nil {
		if err := writeSSEEvent(w, flusher, model.SSEEventDevices, model.DevicesResponse{Devices: devices}); err != nil {
			return
		}
	}

	ticker := time.NewTicker(s.heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, open := <-events:
			if !open {
				return
			}
			if err := writeSSEEvent(w, flusher, msg.Event, msg.Data); err != nil {
				return
			}
		case <-ticker.C:
			payload := map[string]any{"ts": model.NowUTC()}
			if err := writeSSEEvent(w, flusher, model.SSEEventHeartbeat, payload); err != nil {
				return
			}
		}
	}
}

func writeSSEEvent(w io.Writer, flusher http.Flusher, event string, data any) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, encoded); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func decodeJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	limited := io.LimitReader(r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("无效的 JSON 请求体: %w", err)
	}
	return nil
}

func (s *Server) writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrDeviceNotFound), errors.Is(err, driver.ErrMockDeviceNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, coord.ErrInvalidCoordinate), errors.Is(err, coord.ErrUnsupportedCRS):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	default:
		s.logger.Error("处理请求失败", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, model.ErrorResponse{
		Error: model.APIError{
			Code:    code,
			Message: message,
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
