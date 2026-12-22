#!/usr/bin/env bash
# 被控守卫 · Windows 版 一键构建脚本
# 用法: ./build.sh
# 依赖: Go 1.23+、goversioninfo、python3（用于清理产物目录与生成 zip）
# 本地开发默认使用 ../dev 下的便携工具链与 ../dev 之外的输出目录可用环境变量覆盖:
#   UUG_DEV   含 toolchain/go 与 gopath/bin 的开发目录（默认 ../dev）
#   UUG_DIST  产物输出目录（默认 ./dist）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
DEV="${UUG_DEV:-$ROOT/../dev}"
DIST="${UUG_DIST:-$ROOT/dist}"
VER="1.3.0"
export GO111MODULE=on
export CGO_ENABLED=0

if [ -x "$DEV/toolchain/go/bin/go.exe" ]; then
  export GOROOT="$DEV/toolchain/go"
  export GOPATH="${GOPATH:-$DEV/gopath}"
  export GOCACHE="${GOCACHE:-$DEV/gocache}"
  export GOPROXY="${GOPROXY:-off}"
  GO="$GOROOT/bin/go.exe"
elif [ -x "$DEV/toolchain/go/bin/go" ]; then
  export GOROOT="$DEV/toolchain/go"
  export GOPATH="${GOPATH:-$DEV/gopath}"
  export GOCACHE="${GOCACHE:-$DEV/gocache}"
  export GOPROXY="${GOPROXY:-off}"
  GO="$GOROOT/bin/go"
else
  GO="$(command -v go || true)"
fi
if [ -x "$DEV/gopath/bin/goversioninfo.exe" ]; then
  VI="$DEV/gopath/bin/goversioninfo.exe"
elif [ -x "$DEV/gopath/bin/goversioninfo" ]; then
  VI="$DEV/gopath/bin/goversioninfo"
else
  VI="$(command -v goversioninfo || true)"
fi

cd "$ROOT"
[ -n "$GO" ] && [ -x "$GO" ] || { echo "go not found (install Go 1.23+ or set UUG_DEV)"; exit 1; }
[ -n "$VI" ] && [ -x "$VI" ] || { echo "goversioninfo not found (go install github.com/josephspurrier/goversioninfo/cmd/goversioninfo@latest)"; exit 1; }
if ! command -v python3 >/dev/null 2>&1; then
  python3() { python "$@"; }
fi

python3 - "$DIST" <<'PYCLEAN' || true
import os, shutil, sys
p = sys.argv[1]
if os.path.isdir(p):
    for n in os.listdir(p):
        fp = os.path.join(p, n)
        try:
            shutil.rmtree(fp) if os.path.isdir(fp) else os.remove(fp)
        except Exception as e:
            print("skip", n, e)
PYCLEAN
mkdir -p "$DIST"

echo "[1/6] 生成应用图标 (multi-size .ico)"
"$GO" run ./tools/icongen -out packaging/app.ico

echo "[2/6] 生成程序资源 (图标 + 版本信息 + manifest)"
"$VI" -64 -icon packaging/app.ico -manifest packaging/app.manifest -o rsrc.syso packaging/versioninfo.json

echo "[3/6] 编译 被控守卫.exe (GUI, 单文件绿色版)"
"$GO" build -trimpath -ldflags "-H=windowsgui -s -w" -o "$DIST/被控守卫.exe" .

echo "[4/6] 编译 信号探针.exe (控制台, 校准用)"
"$GO" build -trimpath -ldflags "-s -w" -o "$DIST/信号探针.exe" .

echo "[5/6] 编译安装包 被控守卫-Setup-$VER.exe"
mkdir -p payload
cp -f "$DIST/被控守卫.exe" payload/app.exe
"$VI" -64 -icon packaging/app.ico -manifest packaging/app.manifest -o rsrc.syso packaging/versioninfo-setup.json
"$GO" build -tags setup -trimpath -ldflags "-H=windowsgui -s -w" -o "$DIST/被控守卫-Setup-$VER.exe" .
# restore app resources so the default build stays the app
"$VI" -64 -icon packaging/app.ico -manifest packaging/app.manifest -o rsrc.syso packaging/versioninfo.json
rm -f payload/app.exe

echo "[6/6] 打包绿色版 zip + 说明文档"
cp -f packaging/使用说明.txt "$DIST/使用说明.txt"
python3 - "$DIST" "$ROOT" "$VER" <<'PY'
import os, sys, zipfile
dist, root, ver = sys.argv[1], sys.argv[2], sys.argv[3]
zpath = os.path.join(dist, f"被控守卫-绿色版-{ver}.zip")
with zipfile.ZipFile(zpath, "w", zipfile.ZIP_DEFLATED) as z:
    z.write(os.path.join(dist, "被控守卫.exe"), "被控守卫/被控守卫.exe")
    z.write(os.path.join(dist, "信号探针.exe"), "被控守卫/信号探针.exe")
    z.write(os.path.join(root, "packaging", "使用说明.txt"), "被控守卫/使用说明.txt")
    z.writestr("被控守卫/运行信号探针.bat",
               "@echo off\r\nchcp 65001 >nul\r\ntitle 被控守卫 - 信号探针\r\ncd /d \"%~dp0\"\r\n信号探针.exe --probe\r\npause\r\n")
print("zip:", zpath)
PY

echo
echo "构建完成，产物位于: $DIST"
ls -la "$DIST"
