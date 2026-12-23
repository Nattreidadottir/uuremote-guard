#!/bin/zsh
# 构建 macOS 安装包（.dmg），不安装到本机、不改动 LaunchAgent
#   ./package-dmg.sh           生成 macos/dist/UURemoteGuard-<版本>-macOS.dmg
#   ./package-dmg.sh --plain   强制使用纯 hdiutil 打包（无图标排版/背景，离线可用）
# 产物：被控守卫.app + Applications 快捷方式 + 安装说明.txt + 背景图 + 图标排版 + 卷图标
# 说明：排版与背景依赖 dmgbuild（pip 包），首次运行会自动在 build/.dmgvenv 安装；失败则回退纯 hdiutil。
set -euo pipefail

ROOT="${0:A:h}"
APP_NAME="被控守卫"
EXE="UURemoteGuard"
BUILD="$ROOT/build"
DIST="$ROOT/dist"
APP="$BUILD/$APP_NAME.app"
WORK="$BUILD/dmgbuild"
STAGING="$BUILD/dmg-staging"
MOUNT="$BUILD/dmg-verify-mnt"
VOL_ICON_MOUNT="$BUILD/dmg-icon-mnt"
PLAIN=0

for arg in "$@"; do
    case "$arg" in
        --plain) PLAIN=1 ;;
        -h|--help)
            echo "用法: ./package-dmg.sh [--plain]"
            echo "  (无参数)   使用 dmgbuild 生成带背景图与图标排版的 DMG（缺失时自动 pip 安装）"
            echo "  --plain    纯 hdiutil 打包（无背景/排版，不依赖 dmgbuild）"
            exit 0
            ;;
        *) echo "未知参数: $arg" >&2; exit 2 ;;
    esac
done

cleanup() {
    hdiutil detach "$MOUNT" >/dev/null 2>&1 || true
    hdiutil detach "$VOL_ICON_MOUNT" >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "== 1/6 构建 App（--no-install，不安装到本机） =="
"$ROOT/build.sh" --no-install >/dev/null
VERSION="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$APP/Contents/Info.plist")"
VOL_NAME="$APP_NAME $VERSION"
DMG="$DIST/${EXE}-${VERSION}-macOS.dmg"
ICON="$APP/Contents/Resources/AppIcon.icns"

echo "== 2/6 准备安装包素材（版本 $VERSION） =="
rm -rf "$WORK" "$STAGING" "$MOUNT" "$VOL_ICON_MOUNT" "$BUILD"/UURemoteGuard-rw.dmg
mkdir -p "$WORK" "$DIST"

# 背景图（1x + @2x，dmgbuild 会自动合成 HiDPI tiff）
swiftc -O "$ROOT/Sources/dmgbg.swift" -o "$BUILD/makedmgbg"
"$BUILD/makedmgbg" "$WORK"

# 安装说明
cat > "$WORK/安装说明.txt" <<TXT
被控守卫（UURemoteGuard）macOS 版 v$VERSION
================================================

【安装】
1. 把「被控守卫」拖到右侧的 Applications 文件夹（即 /Applications）。
2. 首次打开：本安装包为临时签名（ad-hoc，未使用 Apple 开发者证书，也未公证），
   从网络下载后系统可能提示“无法打开”或“无法验证开发者”。任选一种方式放行：
   · 图形界面：打开「系统设置 → 隐私与安全性」，在页面下方找到被拦截提示，点「仍要打开」，再确认一次；
   · 终端命令：xattr -dr com.apple.quarantine "/Applications/被控守卫.app"
3. 启动后菜单栏出现「盾牌」图标即开始守护（无 Dock 图标、无主窗口）。
   首次启动约 6 秒学习本机空闲基线，之后自动进入监控。

【使用】
· 点菜单栏盾牌图标：查看状态/信号、测试提醒、选择提醒样式（全屏 / 屏幕边缘 / 屏幕角落红点）、
  提醒时长、角落红点、暂停守护、登录时自动启动、导出历史记录等。
· 全局热键 ⌃⌥G：收起或重新弹出提醒。
· 被控时默认弹出全屏红屏（纯视觉静音，不发声、不改系统音量）；点「我知道了」/ Esc 后，
  本次被控期间不再自动弹窗，顶部保留红色 HUD 胶囊 + 角落红点，可点胶囊或按 ⌃⌥G 重新打开。
· 「立即断开远控」会结束 UU远程 被控端 helper 进程（守护进程约 3 秒后自动重启，不影响后续使用）。

【卸载】
· 菜单栏盾牌图标 → 取消勾选「登录时自动启动」→ 点「退出被控守卫（停止守护）」；
· 再把 /Applications/被控守卫.app 拖到废纸篓即可。

【系统要求】
macOS 11 Big Sur 或更高版本（Apple Silicon）。

项目主页 / 源码 / 问题反馈：
https://github.com/Nattreidadottir/uuremote-guard
本工具为第三方开源辅助工具，与网易 / UU远程 官方无关。
TXT

echo "== 3/6 查找 dmgbuild =="
PY=""
if [[ "$PLAIN" == "0" ]]; then
    for cand in "$BUILD/.dmgvenv/bin/python" "$(command -v python3 2>/dev/null || true)"; do
        if [[ -n "$cand" && -x "$cand" ]] && "$cand" -c 'import dmgbuild' >/dev/null 2>&1; then
            PY="$cand"; break
        fi
    done
    if [[ -z "$PY" ]]; then
        BASE_PY="$(command -v python3 2>/dev/null || true)"
        if [[ -n "$BASE_PY" ]] && "$BASE_PY" -m venv "$BUILD/.dmgvenv" >/dev/null 2>&1; then
            echo "   未找到 dmgbuild，正在临时虚拟环境安装（需要网络）…"
            if "$BUILD/.dmgvenv/bin/pip" install -q dmgbuild >/dev/null 2>&1; then
                if "$BUILD/.dmgvenv/bin/python" -c 'import dmgbuild' >/dev/null 2>&1; then
                    PY="$BUILD/.dmgvenv/bin/python"
                fi
            fi
        fi
    fi
fi

echo "== 4/6 生成 DMG =="
if [[ -n "$PY" ]]; then
    echo "   使用 dmgbuild：$PY"
    cat > "$WORK/settings.py" <<'PYEOF'
# 由 package-dmg.sh 生成（dmgbuild 设置）
import os
app_path = defines['app']
readme_path = defines['readme']
background_path = defines['background']
icon_path = defines['icon']

files = [app_path, readme_path]
symlinks = {'Applications': '/Applications'}
background = background_path
icon = icon_path

# 窗口 (x, y), (宽, 高)：660x472（含 32pt 标题栏；内容区 660x440 与背景图一致）
window_rect = ((120, 120), (660, 472))
default_view = 'icon-view'
icon_size = 96
text_size = 13
label_pos = 'bottom'
arrange_by = None
show_status_bar = False
show_tab_view = False
show_toolbar = False
show_pathbar = False
show_sidebar = False
show_icon_preview = False

# 图标位置（内容区左上角为原点的坐标）
icon_locations = {
    '被控守卫.app': (170, 230),
    'Applications': (490, 230),
    '安装说明.txt': (330, 356),
}

format = 'UDZO'
filesystem = 'HFS+'
compression_level = 9
PYEOF
    rm -f "$DMG"
    if "$PY" -m dmgbuild -s "$WORK/settings.py" \
        -D "app=$APP" \
        -D "readme=$WORK/安装说明.txt" \
        -D "background=$WORK/background.png" \
        -D "icon=$ICON" \
        "$VOL_NAME" "$DMG" > "$WORK/dmgbuild.log" 2>&1; then
        echo "   dmgbuild 打包完成"
    else
        echo "   WARN: dmgbuild 失败，回退纯 hdiutil（日志: $WORK/dmgbuild.log）"
        tail -3 "$WORK/dmgbuild.log" | sed 's/^/     /'
        PY=""
        rm -f "$DMG"
    fi
fi

if [[ -z "$PY" ]]; then
    echo "   使用纯 hdiutil 打包（无背景/排版）"
    mkdir -p "$STAGING/.background"
    ditto "$APP" "$STAGING/$APP_NAME.app"
    ln -s /Applications "$STAGING/Applications"
    cp "$WORK/安装说明.txt" "$STAGING/安装说明.txt"
    cp "$WORK/background.png" "$WORK/background@2x.png" "$STAGING/.background/"
    rm -f "$DMG"
    hdiutil create -volname "$VOL_NAME" -srcfolder "$STAGING" -fs HFS+ -format UDZO -imagekey zlib-level=9 -ov "$DMG" >/dev/null
    # 卷图标：挂载读写镜像后写入 .VolumeIcon.icns 再压缩（失败不影响可用性）
    if hdiutil attach "$DMG" -readwrite -noverify -noautoopen -mountpoint "$VOL_ICON_MOUNT" >/dev/null 2>&1; then
        cp "$ICON" "$VOL_ICON_MOUNT/.VolumeIcon.icns" 2>/dev/null || true
        SetFile -a C "$VOL_ICON_MOUNT" 2>/dev/null || true
        sync
        hdiutil detach "$VOL_ICON_MOUNT" >/dev/null 2>&1 || hdiutil detach "$VOL_ICON_MOUNT" -force >/dev/null 2>&1 || true
    fi
fi

echo "== 5/6 校验镜像内容 =="
hdiutil verify "$DMG" >/dev/null
mkdir -p "$MOUNT"
hdiutil attach "$DMG" -readonly -nobrowse -noverify -noautoopen -mountpoint "$MOUNT" >/dev/null
[[ -d "$MOUNT/$APP_NAME.app" ]] || { echo "ERROR: 镜像内缺少 $APP_NAME.app" >&2; exit 1; }
[[ -L "$MOUNT/Applications" ]] || { echo "ERROR: 镜像内缺少 Applications 快捷方式" >&2; exit 1; }
[[ -f "$MOUNT/安装说明.txt" ]] || { echo "ERROR: 镜像内缺少 安装说明.txt" >&2; exit 1; }
codesign --verify --deep --strict "$MOUNT/$APP_NAME.app" || { echo "ERROR: App 签名校验失败" >&2; exit 1; }
MOUNTED_VERSION="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$MOUNT/$APP_NAME.app/Contents/Info.plist")"
[[ "$MOUNTED_VERSION" == "$VERSION" ]] || { echo "ERROR: 版本不一致 ($MOUNTED_VERSION != $VERSION)" >&2; exit 1; }
[[ "$(md5 -q "$MOUNT/$APP_NAME.app/Contents/MacOS/$EXE")" == "$(md5 -q "$APP/Contents/MacOS/$EXE")" ]] || { echo "ERROR: 镜像内二进制与构建产物不一致" >&2; exit 1; }
echo "   内容: $(ls -A "$MOUNT" | tr '\n' ' ')"
[[ -f "$MOUNT/.DS_Store" ]] && echo "   排版: 已写入 .DS_Store（背景图 + 图标位置）" || echo "   排版: 无 .DS_Store（默认布局）"
hdiutil detach "$MOUNT" >/dev/null 2>&1 || hdiutil detach "$MOUNT" -force >/dev/null 2>&1 || true

echo "== 6/6 输出信息 =="
SHA="$(shasum -a 256 "$DMG" | awk '{print $1}')"
SIZE="$(stat -f%z "$DMG")"
echo "$SHA  $(basename "$DMG")" > "$DMG.sha256"
echo "DMG: $DMG"
echo "大小: $(( SIZE / 1024 )) KB"
echo "SHA-256: $SHA"
