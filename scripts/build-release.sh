#!/usr/bin/env bash
# 本地构建所有平台并打包到 dist/（发布 Release 用）
#   - macOS / Linux：单二进制 lanshare + 两个相对软链接（lanshare-term / lanshare-web），体积缩减至 1/3
#   - Windows：打包 lanshare.exe / lanshare-term.exe / lanshare-web.exe（兼容无管理员权限的手动解压）
#   - 同时生成 dist/checksums.txt（SHA-256）供安装脚本完整性校验
# 用法: scripts/build-release.sh <版本号>   例如: scripts/build-release.sh v1.5.0
set -euo pipefail

VER="${1:?用法: scripts/build-release.sh <版本号，如 v1.5.0>}"
cd "$(dirname "$0")/.."
OUT="${2:-dist}"

PLATFORMS=(
  "darwin/arm64"
  "darwin/amd64"
  "windows/amd64"
  "linux/amd64"
  "linux/arm64"
)

rm -rf "$OUT"
mkdir -p "$OUT"

for p in "${PLATFORMS[@]}"; do
  GOOS="${p%/*}"
  GOARCH="${p#*/}"
  NAME="lanshare-$VER-$GOOS-$GOARCH"
  STAGE="$OUT/$NAME"
  mkdir -p "$STAGE"
  if [ "$GOOS" = "windows" ]; then
    for v in "" "-term" "-web"; do
      MODE=""; [ -n "$v" ] && MODE="${v#-}"
      LDFLAGS="-s -w -X main.version=$VER"
      [ -n "$MODE" ] && LDFLAGS="$LDFLAGS -X main.buildMode=$MODE"
      echo "==> 构建 $NAME/lanshare$v.exe"
      GOOS=$GOOS GOARCH=$GOARCH go build -trimpath -ldflags "$LDFLAGS" -o "$STAGE/lanshare$v.exe" .
    done
    (cd "$STAGE" && zip -q "../$NAME.zip" lanshare.exe lanshare-term.exe lanshare-web.exe)
  else
    LDFLAGS="-s -w -X main.version=$VER"
    echo "==> 构建 $NAME/lanshare（+ lanshare-term / lanshare-web 软链）"
    GOOS=$GOOS GOARCH=$GOARCH go build -trimpath -ldflags "$LDFLAGS" -o "$STAGE/lanshare" .
    ln -s lanshare "$STAGE/lanshare-term"
    ln -s lanshare "$STAGE/lanshare-web"
    (cd "$STAGE" && tar czf "../$NAME.tar.gz" lanshare lanshare-term lanshare-web)
  fi
  rm -rf "$STAGE"
done

# 生成 SHA-256 校验清单
(
  cd "$OUT"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum lanshare-* > checksums.txt
  else
    shasum -a 256 lanshare-* > checksums.txt
  fi
)

echo "==> 完成:"
ls -lh "$OUT"
echo "==> checksums.txt:"
cat "$OUT/checksums.txt"
