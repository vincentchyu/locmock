package coord

import (
	"errors"
	"fmt"
	"math"

	"github.com/vincentchyu/locmock/internal/model"
)

const (
	earthRadiusMeters = 6378137.0
	krasovskyA        = 6378245.0
	krasovskyEE       = 0.00669342162296594323
	bdXPi             = math.Pi * 3000.0 / 180.0
)

var (
	// ErrInvalidCoordinate 表示输入的经纬度超出合法范围或包含 NaN/Inf。
	ErrInvalidCoordinate = errors.New("invalid coordinate")
	// ErrUnsupportedCRS 表示不支持的坐标系类型。
	ErrUnsupportedCRS = errors.New("unsupported coordinate reference system")
)

// Validate 判断经纬度是否在物理合法范围内。
func Validate(c model.Coordinate) error {
	if math.IsNaN(c.Lat) || math.IsInf(c.Lat, 0) || math.IsNaN(c.Lng) || math.IsInf(c.Lng, 0) {
		return fmt.Errorf("%w: non-finite value", ErrInvalidCoordinate)
	}
	if c.Lat < -90 || c.Lat > 90 || c.Lng < -180 || c.Lng > 180 {
		return fmt.Errorf("%w: lat=%v lng=%v out of bounds", ErrInvalidCoordinate, c.Lat, c.Lng)
	}
	return nil
}

// InChinaMainland 判断坐标是否位于需要 GCJ-02 偏移的中国大陆境内。
// 台湾及明显境外区域返回 false，确保海外与台湾等非 GCJ-02 区域不发生误纠偏。
func InChinaMainland(c model.Coordinate) bool {
	if c.Lng < 72.004 || c.Lng > 137.8347 {
		return false
	}
	if c.Lat < 0.8293 || c.Lat > 55.8271 {
		return false
	}
	// 排除台湾本岛及周边主要 WGS-84 区域。
	if c.Lat >= 21.8 && c.Lat <= 25.5 && c.Lng >= 119.9 && c.Lng <= 122.2 {
		return false
	}
	return true
}

// WGS84ToGCJ02 将 WGS-84 坐标转换为 GCJ-02（火星坐标系）。
// 若坐标不在中国大陆境内，则原样返回。
func WGS84ToGCJ02(wgs model.Coordinate) model.Coordinate {
	if !InChinaMainland(wgs) {
		return wgs
	}
	dLat, dLng := gcjDelta(wgs.Lat, wgs.Lng)
	return model.Coordinate{
		Lat: wgs.Lat + dLat,
		Lng: wgs.Lng + dLng,
	}
}

// GCJ02ToWGS84 通过高精度迭代反解将 GCJ-02 坐标还原为 WGS-84 坐标（误差远小于 0.5m）。
// 若坐标不在中国大陆境内，则原样返回。
func GCJ02ToWGS84(gcj model.Coordinate) model.Coordinate {
	if !InChinaMainland(gcj) {
		return gcj
	}
	// 使用固定点牛顿迭代逼近，10 次迭代内可达 1e-11 度精度（亚毫米级）。
	wgs := gcj
	const (
		maxIter   = 15
		threshold = 1e-10
	)
	for range maxIter {
		guessed := WGS84ToGCJ02(wgs)
		dLat := gcj.Lat - guessed.Lat
		dLng := gcj.Lng - guessed.Lng
		wgs.Lat += dLat
		wgs.Lng += dLng
		if math.Abs(dLat) < threshold && math.Abs(dLng) < threshold {
			break
		}
	}
	return wgs
}

// GCJ02ToBD09 将 GCJ-02 坐标转换为 BD-09（百度坐标系）。
func GCJ02ToBD09(gcj model.Coordinate) model.Coordinate {
	x := gcj.Lng
	y := gcj.Lat
	z := math.Hypot(x, y) + 0.00002*math.Sin(y*bdXPi)
	theta := math.Atan2(y, x) + 0.000003*math.Cos(x*bdXPi)
	return model.Coordinate{
		Lat: z*math.Sin(theta) + 0.006,
		Lng: z*math.Cos(theta) + 0.0065,
	}
}

// BD09ToGCJ02 将 BD-09（百度坐标系）转换为 GCJ-02 坐标。
func BD09ToGCJ02(bd model.Coordinate) model.Coordinate {
	x := bd.Lng - 0.0065
	y := bd.Lat - 0.006
	z := math.Hypot(x, y) - 0.00002*math.Sin(y*bdXPi)
	theta := math.Atan2(y, x) - 0.000003*math.Cos(x*bdXPi)
	return model.Coordinate{
		Lat: z * math.Sin(theta),
		Lng: z * math.Cos(theta),
	}
}

// WGS84ToBD09 将 WGS-84 坐标转换为 BD-09 坐标。
func WGS84ToBD09(wgs model.Coordinate) model.Coordinate {
	return GCJ02ToBD09(WGS84ToGCJ02(wgs))
}

// BD09ToWGS84 将 BD-09 坐标还原为 WGS-84 坐标。
func BD09ToWGS84(bd model.Coordinate) model.Coordinate {
	return GCJ02ToWGS84(BD09ToGCJ02(bd))
}

// NormalizeToWGS84 根据输入坐标系与纠偏策略将任意输入坐标归一化为设备下发所需的 WGS-84 坐标。
func NormalizeToWGS84(input model.Coordinate, crs model.CRS, autoConvertCN bool) (wgs84 model.Coordinate, autoConverted bool, err error) {
	if err := Validate(input); err != nil {
		return model.Coordinate{}, false, err
	}
	if !crs.IsValid() {
		return model.Coordinate{}, false, fmt.Errorf("%w: %q", ErrUnsupportedCRS, crs)
	}

	switch crs {
	case model.CRSWGS84:
		return input, false, nil
	case model.CRSGCJ02:
		if InChinaMainland(input) {
			return GCJ02ToWGS84(input), true, nil
		}
		return input, false, nil
	case model.CRSBD09:
		gcj := BD09ToGCJ02(input)
		if InChinaMainland(gcj) {
			return GCJ02ToWGS84(gcj), true, nil
		}
		return gcj, true, nil
	case model.CRSMapKit:
		if autoConvertCN && InChinaMainland(input) {
			return GCJ02ToWGS84(input), true, nil
		}
		return input, false, nil
	default:
		return model.Coordinate{}, false, fmt.Errorf("%w: %q", ErrUnsupportedCRS, crs)
	}
}

// ProjectForMapKit 将 WGS-84 真实坐标投影为前端 MapKit 地图展示所需坐标。
func ProjectForMapKit(wgs84 model.Coordinate, autoConvertCN bool) model.Coordinate {
	if autoConvertCN && InChinaMainland(wgs84) {
		return WGS84ToGCJ02(wgs84)
	}
	return wgs84
}

// Convert 执行完整的坐标转换，同时产出 WGS-84、MapKit 展示坐标及 GCJ-02 坐标。
func Convert(input model.Coordinate, crs model.CRS, autoConvertCN bool) (model.CoordConvertResponse, error) {
	wgs84, converted, err := NormalizeToWGS84(input, crs, autoConvertCN)
	if err != nil {
		return model.CoordConvertResponse{}, err
	}
	return model.CoordConvertResponse{
		WGS84:           wgs84,
		MapKit:          ProjectForMapKit(wgs84, autoConvertCN),
		GCJ02:           WGS84ToGCJ02(wgs84),
		InChinaMainland: InChinaMainland(wgs84),
		AutoConverted:   converted,
	}, nil
}

// HaversineDistanceMeters 计算两个 WGS-84 坐标点之间的球面距离（单位：米）。
func HaversineDistanceMeters(a, b model.Coordinate) float64 {
	toRad := math.Pi / 180.0
	lat1 := a.Lat * toRad
	lat2 := b.Lat * toRad
	dLat := (b.Lat - a.Lat) * toRad
	dLng := (b.Lng - a.Lng) * toRad

	sinDLat := math.Sin(dLat / 2)
	sinDLng := math.Sin(dLng / 2)
	h := sinDLat*sinDLat + math.Cos(lat1)*math.Cos(lat2)*sinDLng*sinDLng
	return 2 * earthRadiusMeters * math.Asin(math.Min(1.0, math.Sqrt(h)))
}

func gcjDelta(lat, lng float64) (dLat, dLng float64) {
	x := lng - 105.0
	y := lat - 35.0
	dLat = transformLat(x, y)
	dLng = transformLng(x, y)
	radLat := lat / 180.0 * math.Pi
	magic := math.Sin(radLat)
	magic = 1 - krasovskyEE*magic*magic
	sqrtMagic := math.Sqrt(magic)
	dLat = (dLat * 180.0) / ((krasovskyA * (1 - krasovskyEE)) / (magic * sqrtMagic) * math.Pi)
	dLng = (dLng * 180.0) / (krasovskyA / sqrtMagic * math.Cos(radLat) * math.Pi)
	return dLat, dLng
}

func transformLat(x, y float64) float64 {
	ret := -100.0 + 2.0*x + 3.0*y + 0.2*y*y + 0.1*x*y + 0.2*math.Sqrt(math.Abs(x))
	ret += (20.0*math.Sin(6.0*x*math.Pi) + 20.0*math.Sin(2.0*x*math.Pi)) * 2.0 / 3.0
	ret += (20.0*math.Sin(y*math.Pi) + 40.0*math.Sin(y/3.0*math.Pi)) * 2.0 / 3.0
	ret += (160.0*math.Sin(y/12.0*math.Pi) + 320*math.Sin(y*math.Pi/30.0)) * 2.0 / 3.0
	return ret
}

func transformLng(x, y float64) float64 {
	ret := 300.0 + x + 2.0*y + 0.1*x*x + 0.1*x*y + 0.1*math.Sqrt(math.Abs(x))
	ret += (20.0*math.Sin(6.0*x*math.Pi) + 20.0*math.Sin(2.0*x*math.Pi)) * 2.0 / 3.0
	ret += (20.0*math.Sin(x*math.Pi) + 40.0*math.Sin(x/3.0*math.Pi)) * 2.0 / 3.0
	ret += (150.0*math.Sin(x/12.0*math.Pi) + 300.0*math.Sin(x/30.0*math.Pi)) * 2.0 / 3.0
	return ret
}
