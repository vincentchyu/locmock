#!/bin/bash
set -euo pipefail

# LocMock 全自动多架构构建、GitHub Release 发布与 Homebrew Tap 同步脚本

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
DIST_DIR="$ROOT_DIR/dist"
BUILD_DIR="$ROOT_DIR/build"
BIN_STAGE_DIR="$ROOT_DIR/.derivedData/release_bins"

VERSION="${VERSION:-v0.1.0}"
REPO="${REPO:-vincentchyu/locmock}"
TAP_REPO="${TAP_REPO:-vincentchyu/homebrew-tap}"

BUILD_ONLY=false
SKIP_BUILD=false
SKIP_GITHUB_RELEASE=false
SKIP_TAP=false

usage() {
  cat <<'USAGE'
用法: bash scripts/release.sh [选项]

选项:
  --build-only           仅执行本地多架构构建与打包，不发布 GitHub Release 与 Tap
  --skip-build           复用现有 dist/ 产物跳过编译打包，直接发布 Release 与同步 Tap
  --skip-github-release  跳过 Git Tag 推送与 GitHub Release 上传
  --skip-tap             跳过更新 Homebrew Tap 仓库
  -h, --help             显示帮助信息

环境变量:
  VERSION   发布版本号（默认: v0.1.0）
  REPO      源码 GitHub 仓库（默认: vincentchyu/locmock）
  TAP_REPO  Homebrew Tap 仓库（默认: vincentchyu/homebrew-tap）
USAGE
}

while [ $# -gt 0 ]; do
  case "$1" in
    --build-only)
      BUILD_ONLY=true
      SKIP_GITHUB_RELEASE=true
      SKIP_TAP=true
      shift
      ;;
    --skip-build)
      SKIP_BUILD=true
      shift
      ;;
    --skip-github-release)
      SKIP_GITHUB_RELEASE=true
      shift
      ;;
    --skip-tap)
      SKIP_TAP=true
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "❌ 未知参数: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

SEMVER="${VERSION#v}"
TAG="v${SEMVER}"

resolve_go_bin() {
  if command -v go >/dev/null 2>&1; then
    command -v go
    return 0
  fi
  if [ -x "$HOME/.asdf/installs/golang/1.27.1/go/bin/go" ]; then
    echo "$HOME/.asdf/installs/golang/1.27.1/go/bin/go"
    return 0
  fi
  if [ -x "$HOME/.asdf/shims/go" ]; then
    echo "$HOME/.asdf/shims/go"
    return 0
  fi
  echo "❌ 未找到可用的 Go 编译器" >&2
  exit 1
}

GO_BIN="$(resolve_go_bin)"

verify_universal() {
  local bin_path="$1"
  local info
  info="$(lipo -info "$bin_path")"
  if [[ "$info" != *"x86_64"* ]] || [[ "$info" != *"arm64"* ]]; then
    echo "❌ 二进制并非 Universal (arm64 + x86_64): $bin_path ($info)" >&2
    exit 1
  fi
}

echo "=========================================="
echo "🚀 LocMock 发布流水线启动 (${TAG})"
echo "   - Repo: ${REPO}"
echo "   - Tap : ${TAP_REPO}"
echo "   - Go  : ${GO_BIN}"
echo "=========================================="

DMG_FILE="LocMock-macOS-${TAG}.dmg"
ZIP_FILE="LocMock-macOS-${TAG}.zip"
ARM64_CLI="locmock-darwin-arm64"
AMD64_CLI="locmock-darwin-amd64"

if [ "$SKIP_BUILD" = false ]; then
  # ------------------------------------------------------------------------------
  # 阶段 1: Go 跨架构交叉编译并合成 Universal 二进制
  # ------------------------------------------------------------------------------
  echo "📦 [1/4] 交叉编译 darwin/arm64 与 darwin/amd64 并合成 Universal 二进制..."
  rm -rf "$DIST_DIR" "$BIN_STAGE_DIR"
  mkdir -p "$DIST_DIR" "$BUILD_DIR" "$BIN_STAGE_DIR"

  LDFLAGS="-s -w -X main.version=${SEMVER} -X github.com/vincentchyu/locmock/internal/api.Version=${SEMVER}"

  (
    cd "$ROOT_DIR"
    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 "$GO_BIN" build -ldflags "$LDFLAGS" -o "$DIST_DIR/$ARM64_CLI" ./cmd/locmock
    CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 "$GO_BIN" build -ldflags "$LDFLAGS" -o "$DIST_DIR/$AMD64_CLI" ./cmd/locmock

    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 "$GO_BIN" build -ldflags "$LDFLAGS" -o "$BIN_STAGE_DIR/locmockd-darwin-arm64" ./cmd/locmockd
    CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 "$GO_BIN" build -ldflags "$LDFLAGS" -o "$BIN_STAGE_DIR/locmockd-darwin-amd64" ./cmd/locmockd
  )

  lipo -create -output "$BUILD_DIR/locmock" \
    "$DIST_DIR/$ARM64_CLI" \
    "$DIST_DIR/$AMD64_CLI"

  lipo -create -output "$BUILD_DIR/locmockd" \
    "$BIN_STAGE_DIR/locmockd-darwin-arm64" \
    "$BIN_STAGE_DIR/locmockd-darwin-amd64"

  chmod +x "$BUILD_DIR/locmock" "$BUILD_DIR/locmockd" \
    "$DIST_DIR/$ARM64_CLI" "$DIST_DIR/$AMD64_CLI"

  # lipo 合成后的 Universal 二进制及交叉编译产物需补充 ad-hoc 签名，避免 Xcode 嵌套签名校验失败
  codesign --force --sign - "$BUILD_DIR/locmock"
  codesign --force --sign - "$BUILD_DIR/locmockd"
  codesign --force --sign - "$DIST_DIR/$ARM64_CLI"
  codesign --force --sign - "$DIST_DIR/$AMD64_CLI"

  verify_universal "$BUILD_DIR/locmock"
  verify_universal "$BUILD_DIR/locmockd"
  echo "✅ Universal Go 核心构建校验通过"

  # ------------------------------------------------------------------------------
  # 阶段 2: 打包 Universal macOS .app / .dmg / .zip 与校验和
  # ------------------------------------------------------------------------------
  echo "🍏 [2/4] 打包 macOS Release 应用与分发镜像..."
  VERSION="${TAG}" bash "$ROOT_DIR/macos/LocMockApp/scripts/package_macos.sh"

  APP_BUNDLE="$DIST_DIR/LocMock.app"
  if [ ! -f "$APP_BUNDLE/Contents/Resources/AppIcon.icns" ]; then
    echo "❌ 缺失应用图标资源: $APP_BUNDLE/Contents/Resources/AppIcon.icns" >&2
    exit 1
  fi
  verify_universal "$APP_BUNDLE/Contents/MacOS/LocMockApp"
  verify_universal "$APP_BUNDLE/Contents/Helpers/locmock"
  verify_universal "$APP_BUNDLE/Contents/Helpers/locmockd"

  (
    cd "$DIST_DIR"
    shasum -a 256 "$DMG_FILE" "$ZIP_FILE" "$ARM64_CLI" "$AMD64_CLI" > checksums.txt
  )

  echo "✅ 分发产物校验和 (dist/checksums.txt):"
  cat "$DIST_DIR/checksums.txt"
else
  echo "⏭️  [1/4 & 2/4] 已跳过编译打包，复用现有 dist/ 产物"
  for f in "$DMG_FILE" "$ZIP_FILE" "$ARM64_CLI" "$AMD64_CLI" "checksums.txt"; do
    if [ ! -f "$DIST_DIR/$f" ]; then
      echo "❌ 缺少复用产物: $DIST_DIR/$f" >&2
      exit 1
    fi
  done
fi

if [ "$BUILD_ONLY" = true ]; then
  echo "=========================================="
  echo "🎉 本地多架构打包完成 (--build-only): $DIST_DIR"
  echo "=========================================="
  exit 0
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

# ------------------------------------------------------------------------------
# 阶段 3: 推送 Git Tag 并发布 GitHub Release
# ------------------------------------------------------------------------------
if [ "$SKIP_GITHUB_RELEASE" = false ]; then
  echo "🏷️  [3/4] 创建 Tag ${TAG} 并发布 GitHub Release..."
  (
    cd "$ROOT_DIR"
    if ! git rev-parse "${TAG}" >/dev/null 2>&1; then
      git tag -a "${TAG}" -m "Release ${TAG}"
    fi
    git push origin "${TAG}"
  )

  NOTES_FILE="$TMP_DIR/release_notes.md"
  cat > "$NOTES_FILE" <<EOF
## LocMock ${TAG}

免越狱 iOS USB 虚拟定位桌面应用与命令行工具集（原生 macOS SwiftUI + 纯 Go \`go-ios\` 核心驱动，Universal Binary 支持 Apple Silicon & Intel）。

*Jailbreak-free iOS USB location simulation app & CLI suite for macOS (Apple Silicon & Intel Universal).*

### Homebrew 安装 / Install via Homebrew

\`\`\`bash
# 桌面应用 + 内置 CLI（推荐 / Recommended）
brew install --cask vincentchyu/tap/locmock

# 仅安装 CLI / CLI only
brew install vincentchyu/tap/locmock
\`\`\`

> **首次打开提示 / Gatekeeper Note**：如遇自签名安全拦截（或系统设置一直提示「仍要打开」），可执行以下指令清除隔离属性后重开「系统设置」：
> \`xattr -dr com.apple.quarantine /Applications/LocMock.app\`

### iOS 兼容矩阵 / Compatibility
- **iOS ≤ 16**：静态 DDI + \`simlocation\`（免 sudo）
- **iOS 17.0 – 17.3**：内置管理员授权 \`utun\` 隧道代理（App 内一键授权或 \`sudo locmock tunnel\`）
- **iOS 17.4+ / 18+**：免 sudo 用户态隧道（\`CoreDeviceProxy\` + \`dtservicehub\`）
EOF

  ASSETS=(
    "$DIST_DIR/$DMG_FILE"
    "$DIST_DIR/$ZIP_FILE"
    "$DIST_DIR/$ARM64_CLI"
    "$DIST_DIR/$AMD64_CLI"
    "$DIST_DIR/checksums.txt"
  )

  if gh release view "${TAG}" --repo "${REPO}" >/dev/null 2>&1; then
    gh release edit "${TAG}" --repo "${REPO}" --title "LocMock ${TAG}" --notes-file "$NOTES_FILE"
  else
    gh release create "${TAG}" --repo "${REPO}" --title "LocMock ${TAG}" --notes-file "$NOTES_FILE"
  fi
  for asset in "${ASSETS[@]}"; do
    echo "  ⬆️  上传资产: $(basename "$asset")"
    gh release upload "${TAG}" "$asset" --repo "${REPO}" --clobber
  done
  echo "✅ GitHub Release 发布成功: https://github.com/${REPO}/releases/tag/${TAG}"
else
  echo "⏭️  [3/4] 已跳过 GitHub Release"
fi

# ------------------------------------------------------------------------------
# 阶段 4: 同步 Casks/locmock.rb 与 Formula/locmock.rb 至 Homebrew Tap
# ------------------------------------------------------------------------------
if [ "$SKIP_TAP" = false ]; then
  echo "🍺 [4/4] 同步更新 ${TAP_REPO} (Cask + Formula)..."

  DMG_SHA256="$(shasum -a 256 "$DIST_DIR/$DMG_FILE" | awk '{print $1}')"
  ARM64_SHA256="$(shasum -a 256 "$DIST_DIR/$ARM64_CLI" | awk '{print $1}')"
  AMD64_SHA256="$(shasum -a 256 "$DIST_DIR/$AMD64_CLI" | awk '{print $1}')"

  TAP_DIR="$TMP_DIR/homebrew-tap"
  gh repo clone "${TAP_REPO}" "$TAP_DIR"
  mkdir -p "$TAP_DIR/Casks" "$TAP_DIR/Formula"

  cat > "$TAP_DIR/Casks/locmock.rb" <<EOF
cask "locmock" do
  version "${SEMVER}"
  sha256 "${DMG_SHA256}"

  url "https://github.com/${REPO}/releases/download/v#{version}/LocMock-macOS-v#{version}.dmg"
  name "LocMock"
  desc "Jailbreak-free iOS USB location simulation app for macOS"
  homepage "https://github.com/${REPO}"

  depends_on macos: :sonoma

  app "LocMock.app"
  binary "#{appdir}/LocMock.app/Contents/Helpers/locmock"

  zap trash: [
    "~/.locmock",
  ]

  caveats <<~EOS
    📍 LocMock 桌面应用与内嵌 CLI 已安装完成！

    提示：
    1. 本应用使用本地自签名（Ad-hoc），如首次启动被 macOS 拦截（或系统设置一直滞留「仍要打开」）：
       请执行以下命令清除隔离属性，然后重开「系统设置」即可：
         xattr -dr com.apple.quarantine /Applications/LocMock.app "\$(brew --prefix)/Caskroom/locmock"
    2. 请使用支持数据传输的 USB 线连接 iPhone 并点击「信任此电脑」。
    3. 如仅需在终端使用命令行，也可直接使用 \`locmock devices\` 等指令。
  EOS
end
EOF

  cat > "$TAP_DIR/Formula/locmock.rb" <<EOF
class Locmock < Formula
  desc "Jailbreak-free iOS USB location simulation CLI for macOS"
  homepage "https://github.com/${REPO}"
  version "${SEMVER}"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/${REPO}/releases/download/v#{version}/locmock-darwin-arm64"
      sha256 "${ARM64_SHA256}"
    else
      url "https://github.com/${REPO}/releases/download/v#{version}/locmock-darwin-amd64"
      sha256 "${AMD64_SHA256}"
    end
  end

  def install
    if Hardware::CPU.arm?
      bin.install "locmock-darwin-arm64" => "locmock"
    else
      bin.install "locmock-darwin-amd64" => "locmock"
    end

    chmod 0555, bin/"locmock"
  end

  def caveats
    <<~EOS
      📍 locmock CLI 已安装完成！

      常用命令：
        locmock devices
        locmock prepare
        locmock set --lat 39.915017 --lng 116.444587 --crs mapkit --name "北京" --hold
        locmock reset

      如需安装完整 macOS 图形桌面客户端，请运行：
        brew install --cask vincentchyu/tap/locmock
    EOS
  end

  test do
    assert_match "locmock", shell_output("#{bin}/locmock --help 2>&1", 2)
    assert_match "v#{version}", shell_output("#{bin}/locmock version")
  end
end
EOF

  (
    cd "$TAP_DIR"
    if [ -n "$(git status --short)" ]; then
      git add Casks/locmock.rb Formula/locmock.rb
      git commit -m "chore(locmock): release ${TAG}"
      git push origin HEAD:main
      echo "✅ Homebrew Tap 更新并推送成功: https://github.com/${TAP_REPO}"
    else
      echo "ℹ️  Homebrew Tap 无变更，跳过提交"
    fi
  )
else
  echo "⏭️  [4/4] 已跳过 Homebrew Tap 同步"
fi

echo "=========================================="
echo "🎉 LocMock ${TAG} 发布流程全部完成！"
echo "=========================================="
