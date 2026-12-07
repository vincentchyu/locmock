#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APP_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
REPO_ROOT="$(cd "$APP_DIR/../.." && pwd)"
PROJECT_PATH="$APP_DIR/LocMockApp.xcodeproj"
SNAPSHOT_MAC_DIR="$REPO_ROOT/.derivedData/ui_snapshots/macos"
DIST_APP="$REPO_ROOT/dist/LocMock.app"
DEST_APP="/Applications/LocMock.app"
LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

usage() {
    cat <<'EOF'
LocMock macOS 客户端自动化验证与安装脚本

用法:
  verify_ui.sh snapshots                   生成 macOS SwiftUI 离屏多态快照至 .derivedData/ui_snapshots/macos/
  verify_ui.sh test                        运行完整 LocMockAppTests（模型、Sidecar 与快照测试）
  verify_ui.sh install [--refresh-icon]    编译 Release 版 LocMock.app，覆盖安装至 /Applications 并启动
EOF
}

sync_xcodeproj() {
    (cd "$APP_DIR" && /opt/homebrew/bin/xcodegen generate >/dev/null)
}

cmd_snapshots() {
    sync_xcodeproj
    mkdir -p "$SNAPSHOT_MAC_DIR"
    rm -f "$SNAPSHOT_MAC_DIR"/*.png
    echo "📸 生成 macOS SwiftUI 离屏快照至: $SNAPSHOT_MAC_DIR"

    TEST_RUNNER_UI_SNAPSHOT_DIR="$SNAPSHOT_MAC_DIR" \
    UI_SNAPSHOT_DIR="$SNAPSHOT_MAC_DIR" \
    xcodebuild test \
        -project "$PROJECT_PATH" \
        -scheme LocMockApp \
        -configuration Debug \
        -destination "platform=macOS,arch=$(uname -m)" \
        -derivedDataPath "$REPO_ROOT/.derivedData/macOS_test" \
        -only-testing:LocMockAppTests/MainViewSnapshotTests \
        CODE_SIGN_IDENTITY="-" \
        -quiet

    echo "✅ 快照生成完成，产出文件:"
    ls -lh "$SNAPSHOT_MAC_DIR"/*.png
}

cmd_test() {
    sync_xcodeproj
    echo "🧪 运行完整 LocMockAppTests..."
    TEST_RUNNER_UI_SNAPSHOT_DIR="$SNAPSHOT_MAC_DIR" \
    UI_SNAPSHOT_DIR="$SNAPSHOT_MAC_DIR" \
    xcodebuild test \
        -project "$PROJECT_PATH" \
        -scheme LocMockApp \
        -configuration Debug \
        -destination "platform=macOS,arch=$(uname -m)" \
        -derivedDataPath "$REPO_ROOT/.derivedData/macOS_test" \
        -only-testing:LocMockAppTests \
        CODE_SIGN_IDENTITY="-" \
        -quiet
    echo "✅ LocMockAppTests 全部通过"
}

cmd_install() {
    local refresh_icon=false
    while [[ $# -gt 0 ]]; do
        case "$1" in
            --refresh-icon)
                refresh_icon=true
                shift
                ;;
            *)
                echo "❌ 未知参数: $1" >&2
                usage >&2
                exit 1
                ;;
        esac
    done

    echo "=========================================="
    echo "🚀 开始构建并覆盖安装 LocMock macOS 客户端..."
    echo "=========================================="
    bash "$SCRIPT_DIR/package_macos.sh" --app-only

    if [[ ! -d "$DIST_APP" ]]; then
        echo "❌ 未找到构建产物: $DIST_APP" >&2
        exit 1
    fi

    echo "==> 正在优雅退出已有 LocMockApp 进程..."
    pkill -x "LocMockApp" 2>/dev/null || true
    sleep 1

    echo "==> 正在替换安装到 $DEST_APP ..."
    rm -rf "$DEST_APP"
    cp -R "$DIST_APP" "$DEST_APP"

    for STALE_APP in \
        "$REPO_ROOT/.derivedData/macOS_test/Build/Products/Debug/LocMockApp.app" \
        "$APP_DIR/.derivedData/Build/Products/Debug/LocMockApp.app" \
        "$HOME/.Trash/LocMock.app"; do
        if [[ -d "$STALE_APP" ]]; then
            "$LSREGISTER" -u "$STALE_APP" 2>/dev/null || true
            if [[ "$STALE_APP" == *".derivedData"* ]]; then
                touch "$STALE_APP" 2>/dev/null || true
            fi
        fi
    done

    touch "$DEST_APP"
    "$LSREGISTER" -f "$DEST_APP"

    if [[ "$refresh_icon" == true ]]; then
        echo "==> 正在重启 Dock 与 WindowManager 刷新图标缓存..."
        killall Dock WindowManager 2>/dev/null || true
        sleep 1
    fi

    echo "==> 正在启动 $DEST_APP ..."
    open -a "$DEST_APP"
    echo "🎉 LocMock.app 最新版本已安装并启动！"
}

SUBCOMMAND="${1:-}"
if [[ -z "$SUBCOMMAND" ]]; then
    usage
    exit 1
fi
shift

case "$SUBCOMMAND" in
    snapshots)
        cmd_snapshots "$@"
        ;;
    test)
        cmd_test "$@"
        ;;
    install)
        cmd_install "$@"
        ;;
    *)
        usage
        exit 1
        ;;
esac
