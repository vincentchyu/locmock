#!/bin/bash
set -euo pipefail

VERSION="${VERSION:-v0.1.0}"
SEMVER="${VERSION#v}"
BUILD_NUMBER="${BUILD_NUMBER:-$(date +%Y%m%d%H%M)}"
APP_NAME="LocMock"
PROJECT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
ROOT_DIR="$(cd "$PROJECT_DIR/../.." && pwd)"
DIST_DIR="$ROOT_DIR/dist"
BUILD_DIR="$ROOT_DIR/.derivedData/macOS_release"
SIDE_CAR_BIN="$ROOT_DIR/build/locmockd"
CLI_BIN="$ROOT_DIR/build/locmock"

echo "=========================================="
echo "🚀 开始打包 $APP_NAME $VERSION for macOS..."
echo "=========================================="

if [ ! -x "$SIDE_CAR_BIN" ] || [ ! -x "$CLI_BIN" ]; then
  echo "❌ 未找到可执行的 Go 核心二进制: $SIDE_CAR_BIN / $CLI_BIN"
  echo "请先在项目根目录执行: make build-go"
  exit 1
fi

mkdir -p "$DIST_DIR"
rm -rf "$BUILD_DIR"

echo "1. 正在同步 Xcode 工程 (xcodegen)..."
(cd "$PROJECT_DIR" && /opt/homebrew/bin/xcodegen generate)

echo "2. 正在使用 xcodebuild 编译 Release 模式..."
xcodebuild \
  -project "$PROJECT_DIR/LocMockApp.xcodeproj" \
  -scheme LocMockApp \
  -configuration Release \
  -destination 'generic/platform=macOS' \
  -derivedDataPath "$BUILD_DIR" \
  MARKETING_VERSION="$SEMVER" \
  CURRENT_PROJECT_VERSION="$BUILD_NUMBER" \
  CODE_SIGN_IDENTITY="-" \
  CODE_SIGNING_REQUIRED=NO \
  build -quiet

BUILT_APP="$BUILD_DIR/Build/Products/Release/LocMockApp.app"

if [ ! -d "$BUILT_APP" ]; then
  echo "❌ 编译失败，未找到构建产物: $BUILT_APP"
  exit 1
fi

echo "3. 正在提取并校验 $APP_NAME.app 与内嵌二进制..."
TARGET_APP="$DIST_DIR/$APP_NAME.app"
rm -rf "$TARGET_APP"
cp -R "$BUILT_APP" "$TARGET_APP"

HELPERS_DIR="$TARGET_APP/Contents/Helpers"
mkdir -p "$HELPERS_DIR"
for BIN_NAME in locmockd locmock; do
  if [ ! -x "$HELPERS_DIR/$BIN_NAME" ]; then
    cp -f "$ROOT_DIR/build/$BIN_NAME" "$HELPERS_DIR/$BIN_NAME"
    chmod +x "$HELPERS_DIR/$BIN_NAME"
  fi
  if [ ! -x "$HELPERS_DIR/$BIN_NAME" ]; then
    echo "❌ 内嵌组件缺失或不可执行: $HELPERS_DIR/$BIN_NAME"
    exit 1
  fi
done

ICNS_PATH="$TARGET_APP/Contents/Resources/AppIcon.icns"
if [ ! -f "$ICNS_PATH" ]; then
  echo "❌ 缺失应用图标资源: $ICNS_PATH" >&2
  exit 1
fi
ICNS_SIZE="$(wc -c < "$ICNS_PATH" | tr -d ' ')"
if [ "$ICNS_SIZE" -le 204800 ]; then
  echo "❌ AppIcon.icns 体积异常过小 (${ICNS_SIZE} bytes): $ICNS_PATH" >&2
  exit 1
fi

codesign --force --deep --sign - "$TARGET_APP"
codesign --verify --deep --strict "$TARGET_APP"
touch "$TARGET_APP"

if [ "${1:-}" = "--app-only" ]; then
  echo "=========================================="
  echo "🎉 App 构建完成（跳过 DMG/ZIP 制作）: $TARGET_APP"
  echo "=========================================="
  exit 0
fi

echo "4. 正在制作 .dmg 安装镜像..."
DMG_NAME="LocMock-macOS-$VERSION.dmg"
DMG_PATH="$DIST_DIR/$DMG_NAME"
rm -f "$DMG_PATH"

TMP_DMG_DIR="$DIST_DIR/_tmp_dmg"
rm -rf "$TMP_DMG_DIR"
mkdir -p "$TMP_DMG_DIR"
cp -R "$TARGET_APP" "$TMP_DMG_DIR/"
ln -s /Applications "$TMP_DMG_DIR/Applications"

hdiutil create \
  -volname "$APP_NAME" \
  -srcfolder "$TMP_DMG_DIR" \
  -ov \
  -format UDZO \
  "$DMG_PATH" -quiet

rm -rf "$TMP_DMG_DIR"

echo "5. 正在制作便携式 .zip 压缩包..."
ZIP_NAME="LocMock-macOS-$VERSION.zip"
ZIP_PATH="$DIST_DIR/$ZIP_NAME"
rm -f "$ZIP_PATH"

cd "$DIST_DIR"
ditto -c -k --sequesterRsrc --keepParent "$APP_NAME.app" "$ZIP_NAME"

echo "6. 正在计算产物校验和 (SHA-256)..."
shasum -a 256 "$DMG_NAME" "$ZIP_NAME" > "$DIST_DIR/checksums.txt"

echo "=========================================="
echo "🎉 打包完成！发布产物位于: $DIST_DIR"
echo "  - APP: $TARGET_APP"
echo "  - DMG: $DMG_PATH"
echo "  - ZIP: $ZIP_PATH"
echo "  - Checksums: $DIST_DIR/checksums.txt"
echo "=========================================="
