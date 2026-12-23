#!/bin/zsh
# 编译 + 打包（+ 可选安装并注册 LaunchAgent）
#   ./build.sh              编译并安装到 ~/Applications、注册登录自启、启动
#   ./build.sh --no-install 只编译出 build/被控守卫.app（供 package-dmg.sh 打包用）
set -euo pipefail

ROOT="${0:A:h}"
APP_NAME="被控守卫"
EXE="UURemoteGuard"
VERSION="1.4.1"
BUILD_NUM="141"
BUILD="$ROOT/build"
APP="$BUILD/$APP_NAME.app"
INSTALL_DIR="$HOME/Applications"
INSTALLED="$INSTALL_DIR/$APP_NAME.app"
BUNDLE_ID="com.local.uuremoteguard"
PLIST="$HOME/Library/LaunchAgents/$BUNDLE_ID.plist"
UID_NUM="$(id -u)"

NO_INSTALL=0
for arg in "$@"; do
    case "$arg" in
        --no-install) NO_INSTALL=1 ;;
        -h|--help)
            echo "用法: ./build.sh [--no-install]"
            echo "  (无参数)       编译、安装到 ~/Applications、注册 LaunchAgent 并启动"
            echo "  --no-install   只编译出 build/被控守卫.app，不改动本机安装"
            exit 0
            ;;
        *)
            echo "未知参数: $arg（可用: --no-install / --help）" >&2
            exit 2
            ;;
    esac
done

echo "== 1/7 编译主程序 =="
mkdir -p "$BUILD"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
swiftc -O -swift-version 5 \
    -framework Cocoa -framework AVFoundation -framework UserNotifications -framework CoreGraphics -framework QuartzCore -framework IOKit -framework Carbon \
    "$ROOT/Sources/main.swift" -o "$APP/Contents/MacOS/$EXE"

echo "== 2/7 生成图标 =="
swiftc -O "$ROOT/Sources/icon.swift" -o "$BUILD/makeicon"
rm -rf "$BUILD/AppIcon.iconset" "$BUILD/AppIcon.icns"
"$BUILD/makeicon" "$BUILD" >/dev/null
iconutil -c icns "$BUILD/AppIcon.iconset" -o "$APP/Contents/Resources/AppIcon.icns"

echo "== 3/7 写入 Info.plist =="
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleIdentifier</key><string>$BUNDLE_ID</string>
    <key>CFBundleName</key><string>$APP_NAME</string>
    <key>CFBundleDisplayName</key><string>$APP_NAME</string>
    <key>CFBundleExecutable</key><string>$EXE</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleShortVersionString</key><string>$VERSION</string>
    <key>CFBundleVersion</key><string>$BUILD_NUM</string>
    <key>CFBundleIconFile</key><string>AppIcon</string>
    <key>LSMinimumSystemVersion</key><string>11.0</string>
    <key>LSUIElement</key><true/>
    <key>NSHighResolutionCapable</key><true/>
    <key>LSApplicationCategoryType</key><string>public.app-category.utilities</string>
</dict>
</plist>
PLIST
printf 'APPL????' > "$APP/Contents/PkgInfo"

echo "== 4/7 临时签名 =="
codesign --force --deep --sign - "$APP" 2>/dev/null || true

if [[ "$NO_INSTALL" == "1" ]]; then
    echo "== --no-install：跳过安装、LaunchAgent 与启动 =="
    echo "构建产物: $APP"
    exit 0
fi

echo "== 5/7 停止旧实例并安装到 ~/Applications =="
launchctl bootout "gui/$UID_NUM" "$PLIST" 2>/dev/null || true
pkill -f "被控守卫.app/Contents/MacOS/$EXE" 2>/dev/null || true
sleep 0.6
mkdir -p "$INSTALL_DIR"
rm -rf "$INSTALLED"
cp -R "$APP" "$INSTALLED"
xattr -dr com.apple.quarantine "$INSTALLED" 2>/dev/null || true

echo "== 6/7 注册登录自启动 LaunchAgent =="
cat > "$PLIST" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key><string>$BUNDLE_ID</string>
    <key>ProgramArguments</key>
    <array>
        <string>$INSTALLED/Contents/MacOS/$EXE</string>
        <string>--daemon</string>
    </array>
    <key>RunAtLoad</key><true/>
    <key>KeepAlive</key><true/>
    <key>ThrottleInterval</key><integer>5</integer>
    <key>LimitLoadToSessionType</key><string>Aqua</string>
    <key>StandardOutPath</key><string>$HOME/Library/Logs/UURemoteGuard/stdout.log</string>
    <key>StandardErrorPath</key><string>$HOME/Library/Logs/UURemoteGuard/stderr.log</string>
</dict>
</plist>
PLIST
mkdir -p "$HOME/Library/Logs/UURemoteGuard"
plutil -lint "$PLIST" >/dev/null

echo "== 7/7 启动并验证 =="
# 当前会话直接用 LaunchServices 拉起（部分环境 launchctl bootstrap 受限，登录时 launchd 会自动加载上面的 LaunchAgent）
launchctl bootstrap "gui/$UID_NUM" "$PLIST" 2>/dev/null || open -g "$INSTALLED"
sleep 1.5

if pgrep -f "被控守卫.app/Contents/MacOS/$EXE" >/dev/null; then
    echo "OK: 守护进程已启动 (pid $(pgrep -f "被控守卫.app/Contents/MacOS/$EXE" | tr '\n' ' '))"
else
    echo "WARN: 未检测到进程，请查看 $HOME/Library/Logs/UURemoteGuard/stderr.log"
fi
echo "安装位置: $INSTALLED"
echo "日志文件: $HOME/Library/Logs/UURemoteGuard/guard.log"
