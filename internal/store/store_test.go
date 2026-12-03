package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vincentchyu/locmock/internal/model"
)

func TestStoreFavoritesLifecycle(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatalf("New store failed: %v", err)
	}

	if _, err := os.Stat(s.DDICacheDir()); err != nil {
		t.Fatalf("expected ddi-cache dir to exist: %v", err)
	}

	fav, err := s.AddFavorite(model.Favorite{
		Name:         "天安门",
		Note:         "北京中心",
		WGS84Coord:   model.Coordinate{Lat: 39.9073, Lng: 116.3912},
		DisplayCoord: model.Coordinate{Lat: 39.9087, Lng: 116.3975},
	})
	if err != nil {
		t.Fatalf("AddFavorite failed: %v", err)
	}
	if fav.ID == "" || fav.CreatedAt.IsZero() {
		t.Fatalf("expected generated ID and CreatedAt, got %+v", fav)
	}

	// 重新加载确认磁盘持久化生效
	reloaded, err := New(dir)
	if err != nil {
		t.Fatalf("reload store failed: %v", err)
	}
	favs := reloaded.ListFavorites()
	if len(favs) != 1 || favs[0].Name != "天安门" {
		t.Fatalf("unexpected reloaded favorites: %+v", favs)
	}

	deleted, err := reloaded.DeleteFavorite(fav.ID)
	if err != nil || !deleted {
		t.Fatalf("DeleteFavorite failed: deleted=%v err=%v", deleted, err)
	}
	if len(reloaded.ListFavorites()) != 0 {
		t.Fatalf("expected empty favorites after delete")
	}
	if _, err := os.Stat(filepath.Join(dir, favoritesFile)); err != nil {
		t.Fatalf("expected favorites.json to exist: %v", err)
	}
}

func TestStoreHistoryCapAndClear(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatalf("New store failed: %v", err)
	}

	const total = 115
	for i := range total {
		_, err := s.AddHistory(model.HistoryItem{
			Name:       fmt.Sprintf("地点-%03d", i),
			DeviceUDID: "mock-udid",
			DeviceName: "iPhone 16 Pro",
			WGS84Coord: model.Coordinate{Lat: 31.23, Lng: 121.49},
		})
		if err != nil {
			t.Fatalf("AddHistory(%d) failed: %v", i, err)
		}
	}

	hist := s.ListHistory()
	if len(hist) != MaxHistoryItems {
		t.Fatalf("history len = %d, want %d", len(hist), MaxHistoryItems)
	}
	if hist[0].Name != "地点-114" {
		t.Fatalf("expected newest item first, got %q", hist[0].Name)
	}
	if hist[MaxHistoryItems-1].Name != "地点-015" {
		t.Fatalf("expected oldest kept item 地点-015, got %q", hist[MaxHistoryItems-1].Name)
	}

	if err := s.ClearHistory(); err != nil {
		t.Fatalf("ClearHistory failed: %v", err)
	}
	if len(s.ListHistory()) != 0 {
		t.Fatalf("expected empty history after clear")
	}
}
