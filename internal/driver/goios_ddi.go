package driver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Masterminds/semver"
	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/amfi"
	"github.com/danielpaulus/go-ios/ios/imagemounter"
)

// ddiOps 抽象开发者模式检查与 DDI 镜像缓存/挂载能力，便于在单测中替换实现。
type ddiOps interface {
	IsDevModeEnabled(device ios.DeviceEntry) (bool, error)
	RevealDevMode(device ios.DeviceEntry) error
	IsDDIMounted(device ios.DeviceEntry, version *semver.Version) (bool, error)
	DownloadAndCacheDDI(device ios.DeviceEntry, cacheDir string) (string, error)
	MountDDI(device ios.DeviceEntry, imagePath string) error
}

type realDDIOps struct{}

func (realDDIOps) IsDevModeEnabled(device ios.DeviceEntry) (bool, error) {
	return imagemounter.IsDevModeEnabled(device)
}

func (realDDIOps) RevealDevMode(device ios.DeviceEntry) error {
	conn, err := amfi.New(device)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.RevealDevMode()
}

func (realDDIOps) IsDDIMounted(device ios.DeviceEntry, version *semver.Version) (bool, error) {
	mounter, err := newImageMounterForVersion(device, version)
	if err != nil {
		return false, err
	}
	defer mounter.Close()

	sigs, err := mounter.ListImages()
	if err != nil {
		return false, err
	}
	return len(sigs) > 0, nil
}

func (realDDIOps) DownloadAndCacheDDI(device ios.DeviceEntry, cacheDir string) (string, error) {
	dir := cacheDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "locmock-ddi-cache")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建 DDI 缓存目录失败: %w", err)
	}
	imagePath, err := imagemounter.DownloadImageFor(device, dir)
	if err != nil {
		return "", err
	}
	return imagePath, nil
}

func (realDDIOps) MountDDI(device ios.DeviceEntry, imagePath string) error {
	if imagePath == "" {
		return errors.New("DDI 镜像路径为空")
	}
	return imagemounter.MountImage(device, imagePath)
}

// newImageMounterForVersion 根据设备 iOS 版本创建静态或 Personalized DDI 挂载器。
func newImageMounterForVersion(device ios.DeviceEntry, version *semver.Version) (imagemounter.ImageMounter, error) {
	if version != nil {
		if version.Major() < 17 {
			return imagemounter.NewDeveloperDiskImageMounter(device, version)
		}
		return imagemounter.NewPersonalizedDeveloperDiskImageMounter(device, version)
	}
	return imagemounter.NewImageMounter(device)
}
