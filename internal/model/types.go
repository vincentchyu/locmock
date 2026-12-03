package model

import (
	"slices"
	"time"
)

// CRS 定义支持的地理坐标系枚举。
type CRS string

const (
	CRSWGS84  CRS = "wgs84"
	CRSGCJ02  CRS = "gcj02"
	CRSBD09   CRS = "bd09"
	CRSMapKit CRS = "mapkit"
)

// IsValid 判断坐标系是否为受支持的枚举值。
func (c CRS) IsValid() bool {
	return slices.Contains([]CRS{CRSWGS84, CRSGCJ02, CRSBD09, CRSMapKit}, c)
}

// Coordinate 表示经纬度坐标点。
type Coordinate struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// HealthStepKey 定义设备准备 5 步体检的步骤键。
type HealthStepKey string

const (
	StepUSBConnected  HealthStepKey = "usb_connected"
	StepPairedTrusted HealthStepKey = "paired_trusted"
	StepDeveloperMode HealthStepKey = "developer_mode"
	StepDDIMounted    HealthStepKey = "ddi_mounted"
	StepTunnelReady   HealthStepKey = "tunnel_ready"
)

// HealthStepStatus 定义健康体检步骤的状态。
type HealthStepStatus string

const (
	StepStatusPending HealthStepStatus = "pending"
	StepStatusRunning HealthStepStatus = "running"
	StepStatusPassed  HealthStepStatus = "passed"
	StepStatusFailed  HealthStepStatus = "failed"
)

// HealthStep 表示单步设备体检结果与指引信息。
type HealthStep struct {
	Key        HealthStepKey    `json:"key"`
	Title      string           `json:"title"`
	Status     HealthStepStatus `json:"status"`
	Progress   int              `json:"progress"`
	Message    string           `json:"message"`
	ActionHint string           `json:"actionHint"`
}

// DefaultHealthSteps 返回按标准顺序初始化的 5 步健康体检列表。
func DefaultHealthSteps() []HealthStep {
	return []HealthStep{
		{Key: StepUSBConnected, Title: "USB 连接检测", Status: StepStatusPending, Progress: 0, Message: "等待检测 USB 连接"},
		{Key: StepPairedTrusted, Title: "设备配对与信任", Status: StepStatusPending, Progress: 0, Message: "等待验证配对信任状态"},
		{Key: StepDeveloperMode, Title: "开发者模式", Status: StepStatusPending, Progress: 0, Message: "等待检查开发者模式"},
		{Key: StepDDIMounted, Title: "开发者磁盘镜像", Status: StepStatusPending, Progress: 0, Message: "等待检查 DDI 挂载状态"},
		{Key: StepTunnelReady, Title: "安全隧道与定位服务", Status: StepStatusPending, Progress: 0, Message: "等待检查通信隧道"},
	}
}

// AllHealthStepsPassed 判断全部 5 步体检是否均已通过。
func AllHealthStepsPassed(steps []HealthStep) bool {
	if len(steps) == 0 {
		return false
	}
	for _, s := range steps {
		if s.Status != StepStatusPassed {
			return false
		}
	}
	return true
}

// SessionState 定义设备定位模拟会话状态。
type SessionState string

const (
	SessionStateIdle         SessionState = "idle"
	SessionStateActive       SessionState = "active"
	SessionStateReconnecting SessionState = "reconnecting"
	SessionStateError        SessionState = "error"
)

// SimulatedLocation 描述当前设备上正在模拟的位置信息。
type SimulatedLocation struct {
	Name          string     `json:"name"`
	DisplayCoord  Coordinate `json:"displayCoord"`
	WGS84Coord    Coordinate `json:"wgs84Coord"`
	InputCRS      CRS        `json:"inputCRS"`
	AutoConverted bool       `json:"autoConverted"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

// DeviceInfo 描述 iOS 设备的连接、健康检查与定位模拟状态。
type DeviceInfo struct {
	UDID            string             `json:"udid"`
	Name            string             `json:"name"`
	ProductType     string             `json:"productType"`
	ModelName       string             `json:"modelName"`
	IOSVersion      string             `json:"iosVersion"`
	BatteryLevel    int                `json:"batteryLevel"`
	ConnectionType  string             `json:"connectionType"`
	Ready           bool               `json:"ready"`
	Simulating      bool               `json:"simulating"`
	SessionState    SessionState       `json:"sessionState"`
	CurrentLocation *SimulatedLocation `json:"currentLocation"`
	HealthSteps     []HealthStep       `json:"healthSteps"`
}

// Favorite 表示用户收藏的地点。
type Favorite struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Note         string     `json:"note"`
	WGS84Coord   Coordinate `json:"wgs84Coord"`
	DisplayCoord Coordinate `json:"displayCoord"`
	CreatedAt    time.Time  `json:"createdAt"`
}

// HistoryItem 表示定位模拟历史记录条目。
type HistoryItem struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	DeviceUDID   string     `json:"deviceUDID"`
	DeviceName   string     `json:"deviceName"`
	WGS84Coord   Coordinate `json:"wgs84Coord"`
	DisplayCoord Coordinate `json:"displayCoord"`
	UsedAt       time.Time  `json:"usedAt"`
}

// NowUTC 返回截断至秒级的 UTC 时间，确保 JSON 序列化为标准 RFC3339 格式。
func NowUTC() time.Time {
	return time.Now().UTC().Truncate(time.Second)
}

// APIError 表示标准化的接口错误载荷。
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ErrorResponse 表示顶层错误响应体。
type ErrorResponse struct {
	Error APIError `json:"error"`
}

// HealthResponse 表示健康检查响应体。
type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Mock    bool   `json:"mock"`
}

// DevicesResponse 表示设备列表响应体。
type DevicesResponse struct {
	Devices []DeviceInfo `json:"devices"`
}

// DeviceResponse 表示单设备操作响应体。
type DeviceResponse struct {
	Device DeviceInfo `json:"device"`
}

// SetLocationRequest 表示设置设备模拟位置的请求体。
type SetLocationRequest struct {
	Lat           float64 `json:"lat"`
	Lng           float64 `json:"lng"`
	CRS           CRS     `json:"crs"`
	Name          string  `json:"name"`
	AutoConvertCN bool    `json:"autoConvertCN"`
}

// SetLocationResponse 表示设置设备模拟位置的响应体。
type SetLocationResponse struct {
	Device   DeviceInfo        `json:"device"`
	Location SimulatedLocation `json:"location"`
}

// CoordConvertRequest 表示坐标转换请求体。
type CoordConvertRequest struct {
	Lat           float64 `json:"lat"`
	Lng           float64 `json:"lng"`
	CRS           CRS     `json:"crs"`
	AutoConvertCN bool    `json:"autoConvertCN"`
}

// CoordConvertResponse 表示坐标转换响应体。
type CoordConvertResponse struct {
	WGS84           Coordinate `json:"wgs84"`
	MapKit          Coordinate `json:"mapkit"`
	GCJ02           Coordinate `json:"gcj02"`
	InChinaMainland bool       `json:"inChinaMainland"`
	AutoConverted   bool       `json:"autoConverted"`
}

// FavoritesResponse 表示收藏夹列表响应体。
type FavoritesResponse struct {
	Favorites []Favorite `json:"favorites"`
}

// CreateFavoriteRequest 表示新增收藏请求体。
type CreateFavoriteRequest struct {
	Name          string  `json:"name"`
	Note          string  `json:"note"`
	Lat           float64 `json:"lat"`
	Lng           float64 `json:"lng"`
	CRS           CRS     `json:"crs"`
	AutoConvertCN bool    `json:"autoConvertCN"`
}

// FavoriteResponse 表示单个收藏响应体。
type FavoriteResponse struct {
	Favorite Favorite `json:"favorite"`
}

// HistoryResponse 表示历史记录列表响应体。
type HistoryResponse struct {
	History []HistoryItem `json:"history"`
}

// SSE 事件名称常量。
const (
	SSEEventDevices        = "devices"
	SSEEventDeviceUpdated  = "device_updated"
	SSEEventHealthProgress = "health_progress"
	SSEEventHeartbeat      = "heartbeat"
)

// HealthProgressPayload 表示 SSE health_progress 事件载荷。
type HealthProgressPayload struct {
	UDID  string       `json:"udid"`
	Step  HealthStep   `json:"step"`
	Steps []HealthStep `json:"steps"`
}
