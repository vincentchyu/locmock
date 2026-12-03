.DEFAULT_GOAL := help
.PHONY: help build build-go run-mock devices tunnel macos dmg install-macos client-install release release-local test test-go test-macos ui-snapshots clean

# 自动探测 Go 编译器（优先 PATH，其次 asdf 活跃版本）
GO_BIN := $(shell command -v go 2>/dev/null)
ifeq ($(GO_BIN),)
  ifneq ($(wildcard $(HOME)/.asdf/installs/golang/1.27.1/go/bin/go),)
    GO_BIN := $(HOME)/.asdf/installs/golang/1.27.1/go/bin/go
  else ifneq ($(wildcard $(HOME)/.asdf/shims/go),)
    GO_BIN := $(HOME)/.asdf/shims/go
  else
    GO_BIN := go
  endif
endif

BUILD_DIR := build
MACOS_DIR := macos/LocMockApp

help:
	@echo ""
	@echo "📍 LocMock 统一构建、真机调试与打包中枢 (Makefile)"
	@echo "=================================================================="
	@echo "⚙️ Go 核心与 CLI (locmockd / locmock):"
	@echo "  make build-go        编译 Go Sidecar (locmockd) 与 CLI (locmock) 至 build/"
	@echo "  make build           build-go 的别名"
	@echo "  make run-mock        编译并启动内置 Mock 设备的 locmockd (--mock --keep-alive)"
	@echo "  make devices         编译并枚举当前通过 USB 连接的真实 iOS 设备"
	@echo "  make tunnel          编译并以 sudo 启动 iOS 17.0–17.3 内核隧道代理"
	@echo ""
	@echo "🍏 macOS 原生客户端 (LocMockApp):"
	@echo "  make macos           先编译 Go Sidecar，再打包 Release 版 dist/LocMock.app"
	@echo "  make dmg             完整打包 macOS DMG + ZIP + SHA-256 校验文件 (dist/)"
	@echo "  make install-macos   编译 Release 版并覆盖安装至 /Applications/LocMock.app 且启动"
	@echo "  make client-install  install-macos 的别名"
	@echo "  make release-local   本地打包 Universal (arm64 + x86_64) 全量产物至 dist/"
	@echo "  make release         全自动打包、发布 GitHub Release 并同步 Homebrew Tap (可用 VERSION=vX.Y.Z)"
	@echo ""
	@echo "🧪 自动化测试、UI 快照自检与清理:"
	@echo "  make test            运行 Go 全量静态检查与竞态单元测试"
	@echo "  make test-go         运行 go vet 与 go test -race -count=1 ./..."
	@echo "  make test-macos      运行 LocMockAppTests（模型、Sidecar 与快照测试）"
	@echo "  make ui-snapshots    生成 macOS SwiftUI 离屏多态快照 (.derivedData/ui_snapshots/macos/)"
	@echo "  make clean           清理 build/、dist/、.derivedData/ 等构建缓存"
	@echo "=================================================================="
	@echo ""

# ==============================================================================
# Go 核心与 CLI
# ==============================================================================
build-go:
	@mkdir -p $(BUILD_DIR)
	@"$(GO_BIN)" build -o $(BUILD_DIR)/locmockd ./cmd/locmockd
	@"$(GO_BIN)" build -o $(BUILD_DIR)/locmock ./cmd/locmock
	@echo "✅ Go 二进制编译完成: $(BUILD_DIR)/locmockd, $(BUILD_DIR)/locmock"

build: build-go

run-mock: build-go
	./$(BUILD_DIR)/locmockd --mock --keep-alive

devices: build-go
	./$(BUILD_DIR)/locmock devices

tunnel: build-go
	sudo ./$(BUILD_DIR)/locmock tunnel

# ==============================================================================
# macOS 客户端构建与打包
# ==============================================================================
macos: build-go
	@bash ./$(MACOS_DIR)/scripts/package_macos.sh --app-only

dmg: build-go
	@bash ./$(MACOS_DIR)/scripts/package_macos.sh

install-macos: build-go
	@bash ./$(MACOS_DIR)/scripts/verify_ui.sh install

client-install: install-macos

# ==============================================================================
# Release 自动化发布与 Homebrew Tap 同步
# ==============================================================================
release-local:
	@VERSION="$(or $(VERSION),v0.1.0)" bash ./scripts/release.sh --build-only

release:
	@VERSION="$(or $(VERSION),v0.1.0)" bash ./scripts/release.sh

# ==============================================================================
# 测试、UI 自检与清理
# ==============================================================================
test-go:
	@"$(GO_BIN)" vet ./...
	@"$(GO_BIN)" test -race -count=1 ./...

test: test-go

test-macos: build-go
	@bash ./$(MACOS_DIR)/scripts/verify_ui.sh test

ui-snapshots: build-go
	@bash ./$(MACOS_DIR)/scripts/verify_ui.sh snapshots

clean:
	@echo "🧹 清理 LocMock 构建产物与缓存..."
	@rm -rf $(BUILD_DIR) dist .derivedData $(MACOS_DIR)/.derivedData $(MACOS_DIR)/Resources/locmockd
	@echo "✨ 清理完成"
