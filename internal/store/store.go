package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/vincentchyu/locmock/internal/model"
)

const (
	// MaxHistoryItems 定义历史记录保留的最大条数。
	MaxHistoryItems = 100
	favoritesFile   = "favorites.json"
	historyFile     = "history.json"
	ddiCacheDirName = "ddi-cache"
)

// Store 负责管理应用本地 JSON 持久化数据与 DDI 缓存目录。
type Store struct {
	mu          sync.RWMutex
	dataDir     string
	ddiCacheDir string
	favorites   []model.Favorite
	history     []model.HistoryItem
}

// DefaultDataDir 返回默认的数据根目录（~/.locmock）。
func DefaultDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".locmock"), nil
}

// New 创建并初始化持久化存储实例，确保数据目录与 ddi-cache 目录存在。
func New(dataDir string) (*Store, error) {
	if dataDir == "" {
		var err error
		dataDir, err = DefaultDataDir()
		if err != nil {
			return nil, err
		}
	}

	ddiDir := filepath.Join(dataDir, ddiCacheDirName)
	if err := os.MkdirAll(ddiDir, 0o755); err != nil {
		return nil, fmt.Errorf("create ddi cache dir: %w", err)
	}

	s := &Store{
		dataDir:     dataDir,
		ddiCacheDir: ddiDir,
		favorites:   []model.Favorite{},
		history:     []model.HistoryItem{},
	}

	favs, err := readJSONFile(filepath.Join(dataDir, favoritesFile), []model.Favorite{})
	if err != nil {
		return nil, fmt.Errorf("load favorites: %w", err)
	}
	hist, err := readJSONFile(filepath.Join(dataDir, historyFile), []model.HistoryItem{})
	if err != nil {
		return nil, fmt.Errorf("load history: %w", err)
	}
	if len(hist) > MaxHistoryItems {
		hist = hist[:MaxHistoryItems]
	}

	s.favorites = favs
	s.history = hist
	return s, nil
}

// DataDir 返回数据目录绝对路径。
func (s *Store) DataDir() string {
	return s.dataDir
}

// DDICacheDir 返回 DDI 缓存目录路径。
func (s *Store) DDICacheDir() string {
	return s.ddiCacheDir
}

// ListFavorites 返回所有收藏地点的副本（最新添加在前）。
func (s *Store) ListFavorites() []model.Favorite {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.favorites)
}

// AddFavorite 新增一条收藏并原子落盘。
func (s *Store) AddFavorite(fav model.Favorite) (model.Favorite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if fav.ID == "" {
		fav.ID = newID()
	}
	if fav.CreatedAt.IsZero() {
		fav.CreatedAt = model.NowUTC()
	}

	next := make([]model.Favorite, 0, len(s.favorites)+1)
	next = append(next, fav)
	next = append(next, s.favorites...)

	if err := writeJSONAtomic(filepath.Join(s.dataDir, favoritesFile), next); err != nil {
		return model.Favorite{}, err
	}
	s.favorites = next
	return fav, nil
}

// DeleteFavorite 按 ID 删除收藏项并原子落盘；若存在并删除则返回 true。
func (s *Store) DeleteFavorite(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := slices.IndexFunc(s.favorites, func(f model.Favorite) bool {
		return f.ID == id
	})
	if idx < 0 {
		return false, nil
	}

	next := slices.Delete(slices.Clone(s.favorites), idx, idx+1)
	if err := writeJSONAtomic(filepath.Join(s.dataDir, favoritesFile), next); err != nil {
		return false, err
	}
	s.favorites = next
	return true, nil
}

// ListHistory 返回模拟定位历史记录副本（按使用时间倒序）。
func (s *Store) ListHistory() []model.HistoryItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.history)
}

// AddHistory 追加一条定位历史记录（最新置顶，最多保留 MaxHistoryItems 条）并原子落盘。
func (s *Store) AddHistory(item model.HistoryItem) (model.HistoryItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if item.ID == "" {
		item.ID = newID()
	}
	if item.UsedAt.IsZero() {
		item.UsedAt = model.NowUTC()
	}

	next := make([]model.HistoryItem, 0, min(len(s.history)+1, MaxHistoryItems))
	next = append(next, item)
	limit := min(len(s.history), MaxHistoryItems-1)
	next = append(next, s.history[:limit]...)

	if err := writeJSONAtomic(filepath.Join(s.dataDir, historyFile), next); err != nil {
		return model.HistoryItem{}, err
	}
	s.history = next
	return item, nil
}

// ClearHistory 清空历史记录并原子落盘。
func (s *Store) ClearHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	empty := []model.HistoryItem{}
	if err := writeJSONAtomic(filepath.Join(s.dataDir, historyFile), empty); err != nil {
		return err
	}
	s.history = empty
	return nil
}

func readJSONFile[T any](path string, fallback T) (T, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fallback, nil
		}
		return fallback, err
	}
	if len(data) == 0 {
		return fallback, nil
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return fallback, err
	}
	return out, nil
}

func writeJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("ensure dir: %w", err)
	}

	payload, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal json: %w", err)
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	cleanup = false
	return nil
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", model.NowUTC().UnixNano())
	}
	return hex.EncodeToString(b[:])
}
