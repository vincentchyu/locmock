package coord

import (
	"math"
	"testing"

	"github.com/vincentchyu/locmock/internal/model"
)

func TestInChinaMainland(t *testing.T) {
	tests := []struct {
		name string
		c    model.Coordinate
		want bool
	}{
		{"北京天安门", model.Coordinate{Lat: 39.908722, Lng: 116.397499}, true},
		{"上海陆家嘴", model.Coordinate{Lat: 31.239689, Lng: 121.499755}, true},
		{"深圳市民中心", model.Coordinate{Lat: 22.543096, Lng: 114.057865}, true},
		{"旧金山联合广场", model.Coordinate{Lat: 37.787994, Lng: -122.407437}, false},
		{"东京站", model.Coordinate{Lat: 35.681236, Lng: 139.767125}, false},
		{"台北101", model.Coordinate{Lat: 25.033964, Lng: 121.564468}, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := InChinaMainland(tc.c); got != tc.want {
				t.Fatalf("InChinaMainland(%+v) = %v, want %v", tc.c, got, tc.want)
			}
		})
	}
}

func TestWGS84GCJ02RoundTripPrecision(t *testing.T) {
	points := []struct {
		name string
		wgs  model.Coordinate
	}{
		{"北京天安门", model.Coordinate{Lat: 39.907333, Lng: 116.391244}},
		{"上海陆家嘴", model.Coordinate{Lat: 31.237705, Lng: 121.495140}},
		{"成都天府广场", model.Coordinate{Lat: 30.657421, Lng: 104.065751}},
		{"广州塔", model.Coordinate{Lat: 23.106470, Lng: 113.324460}},
	}

	for _, pt := range points {
		t.Run(pt.name, func(t *testing.T) {
			gcj := WGS84ToGCJ02(pt.wgs)
			// 中国大陆境内 GCJ-02 相对 WGS-84 应存在数百米偏移
			offset := HaversineDistanceMeters(pt.wgs, gcj)
			if offset < 100 || offset > 1000 {
				t.Fatalf("unexpected GCJ-02 offset for %s: %.2fm", pt.name, offset)
			}

			back := GCJ02ToWGS84(gcj)
			errMeters := HaversineDistanceMeters(pt.wgs, back)
			if errMeters >= 0.5 {
				t.Fatalf("GCJ02ToWGS84 round-trip error too large for %s: %.6fm (want < 0.5m)", pt.name, errMeters)
			}
		})
	}
}

func TestBD09RoundTripPrecision(t *testing.T) {
	points := []struct {
		name string
		wgs  model.Coordinate
	}{
		{"北京天安门", model.Coordinate{Lat: 39.907333, Lng: 116.391244}},
		{"上海陆家嘴", model.Coordinate{Lat: 31.237705, Lng: 121.495140}},
	}

	for _, pt := range points {
		t.Run(pt.name, func(t *testing.T) {
			bd := WGS84ToBD09(pt.wgs)
			back := BD09ToWGS84(bd)
			errMeters := HaversineDistanceMeters(pt.wgs, back)
			if errMeters >= 0.5 {
				t.Fatalf("BD09ToWGS84 round-trip error too large for %s: %.6fm (want < 0.5m)", pt.name, errMeters)
			}
		})
	}
}

func TestOverseasNoOffset(t *testing.T) {
	sf := model.Coordinate{Lat: 37.774929, Lng: -122.419416}
	if got := WGS84ToGCJ02(sf); got != sf {
		t.Fatalf("expected overseas WGS84ToGCJ02 unchanged, got %+v", got)
	}
	if got := GCJ02ToWGS84(sf); got != sf {
		t.Fatalf("expected overseas GCJ02ToWGS84 unchanged, got %+v", got)
	}
	if got := ProjectForMapKit(sf, true); got != sf {
		t.Fatalf("expected overseas ProjectForMapKit unchanged, got %+v", got)
	}
}

func TestNormalizeAndProjectForMapKit(t *testing.T) {
	tiananmenWGS := model.Coordinate{Lat: 39.907333, Lng: 116.391244}
	tiananmenGCJ := WGS84ToGCJ02(tiananmenWGS)

	// MapKit 模式下开启中国区自动纠偏：传入 GCJ-02 坐标应还原为 WGS-84
	wgs, converted, err := NormalizeToWGS84(tiananmenGCJ, model.CRSMapKit, true)
	if err != nil {
		t.Fatalf("NormalizeToWGS84 error: %v", err)
	}
	if !converted {
		t.Fatalf("expected autoConverted=true for mainland MapKit point")
	}
	if dist := HaversineDistanceMeters(wgs, tiananmenWGS); dist >= 0.5 {
		t.Fatalf("normalized WGS84 distance = %.4fm, want < 0.5m", dist)
	}

	// 关闭中国区自动纠偏时，MapKit 原样透传
	raw, converted, err := NormalizeToWGS84(tiananmenGCJ, model.CRSMapKit, false)
	if err != nil {
		t.Fatalf("NormalizeToWGS84 error: %v", err)
	}
	if converted || raw != tiananmenGCJ {
		t.Fatalf("expected passthrough when autoConvertCN=false, got %+v converted=%v", raw, converted)
	}

	// ProjectForMapKit 应在大陆开启纠偏时输出 GCJ-02
	projected := ProjectForMapKit(tiananmenWGS, true)
	if dist := HaversineDistanceMeters(projected, tiananmenGCJ); dist > 0.01 {
		t.Fatalf("ProjectForMapKit mismatch: %.4fm", dist)
	}

	// 校验旧金山 MapKit 即使开启纠偏也不偏移
	sf := model.Coordinate{Lat: 37.774929, Lng: -122.419416}
	sfWGS, sfConv, err := NormalizeToWGS84(sf, model.CRSMapKit, true)
	if err != nil || sfConv || sfWGS != sf {
		t.Fatalf("expected overseas MapKit passthrough, got %+v converted=%v err=%v", sfWGS, sfConv, err)
	}
}

func TestValidateAndErrors(t *testing.T) {
	if _, _, err := NormalizeToWGS84(model.Coordinate{Lat: 91, Lng: 0}, model.CRSWGS84, true); err == nil {
		t.Fatalf("expected out-of-range lat error")
	}
	if _, _, err := NormalizeToWGS84(model.Coordinate{Lat: math.NaN(), Lng: 0}, model.CRSWGS84, true); err == nil {
		t.Fatalf("expected NaN error")
	}
	if _, _, err := NormalizeToWGS84(model.Coordinate{Lat: 30, Lng: 120}, model.CRS("unknown"), true); err == nil {
		t.Fatalf("expected unsupported CRS error")
	}
}
