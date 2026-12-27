#!/bin/sh
# Install on Asuswrt-Merlin after verifying the release digest independently.
set -eu
umask 077
REPO=amorphobia/tv-shuttle
APP_DIR=/opt/tv-shuttle
INIT_FILE=/opt/etc/init.d/S99tv-shuttle
PROXY=${1:-}
VERSION=${2:-}
fail() { echo "[TV Shuttle] $*" >&2; exit 1; }

[ -d /opt/etc/init.d ] || fail "请先安装 Entware"
for tool in curl unzip sha256sum install mktemp; do
    command -v "$tool" >/dev/null || fail "缺少 $tool"
done
case "$(uname -m)" in
    aarch64) ARCH=linux-arm64 ;;
    armv7l|armv8l) ARCH=linux-armv7 ;;
    armv6*) ARCH=linux-armv6 ;;
    armv5*) ARCH=linux-armv5 ;;
    *) fail "请手动选择与设备匹配的发行包" ;;
esac
case "$PROXY" in
    '') ;;
    https://*) PROXY="${PROXY%/}/" ;;
    *) fail "加速前缀必须使用 HTTPS" ;;
esac
if [ -z "$VERSION" ]; then
    VERSION=$(curl -fsSL --max-time 60 "https://api.github.com/repos/$REPO/releases/latest" |
        sed -n 's/.*"tag_name" *: *"\([^"]*\)".*/\1/p' | head -1)
fi
printf '%s\n' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || fail "没有可用的正式版或版本号无效"
FILE="tv-shuttle-$ARCH.zip"
URL="https://github.com/$REPO/releases/download/$VERSION/$FILE"
TMP=$(mktemp -d /tmp/tv-shuttle.XXXXXX)
trap 'rm -rf "$TMP"' EXIT
curl -fsSL --proto '=https' --proto-redir '=https' --max-time 300 -o "$TMP/pkg.zip" "$PROXY$URL"
# Never trust the mirror to supply its own checksum.
curl -fsSL --proto '=https' --proto-redir '=https' --max-time 60 -o "$TMP/digest" "$URL.dgst"
EXPECTED=$(awk '/^SHA2-256= /{print $2}' "$TMP/digest")
[ "$(sha256sum "$TMP/pkg.zip" | cut -d' ' -f1)" = "$EXPECTED" ] || fail "包摘要不匹配"
[ "$(unzip -p "$TMP/pkg.zip" RELEASE)" = "$ARCH $VERSION" ] || fail "包平台或版本不匹配"
unzip -p "$TMP/pkg.zip" tv-shuttle > "$TMP/tv-shuttle"
[ -s "$TMP/tv-shuttle" ] || fail "程序缺失"
mkdir -p "$APP_DIR/log"
if [ -f "$APP_DIR/tv-shuttle.pid" ] && kill -0 "$(cat "$APP_DIR/tv-shuttle.pid")" 2>/dev/null; then
    fail "请先停止正在运行的 TV Shuttle"
fi
install -m 0755 "$TMP/tv-shuttle" "$APP_DIR/tv-shuttle"
cat > "$INIT_FILE" <<'EOF'
#!/bin/sh
cd /opt/tv-shuttle || exit 1
umask 077
PIDF="$PWD/tv-shuttle.pid"
BIN="$PWD/tv-shuttle"
running() {
    [ -r "$PIDF" ] || return 1
    pid=$(cat "$PIDF")
    case "$pid" in ''|*[!0-9]*) return 1 ;; esac
    [ "$(readlink "/proc/$pid/exe")" = "$BIN" ]
}
start() {
    if running; then return 0; fi
    "$BIN" -config "$PWD/config.yaml" >> "$PWD/log/stdout.log" 2>&1 &
    echo $! > "$PIDF"
    sleep 1
    running || { echo "TV Shuttle 启动失败，请检查日志"; return 1; }
}
stop() {
    if ! running; then return 0; fi
    kill "$pid" || return 1
    n=0
    while running && [ "$n" -lt 10 ]; do sleep 1; n=$((n+1)); done
    if running; then return 1; fi
    rm -f "$PIDF"
}
case "${1:-}" in
    start) start ;;
    stop) stop ;;
    restart) stop && start ;;
    status) if running; then echo "TV Shuttle running ($pid)"; else echo "TV Shuttle stopped"; fi ;;
    *) exit 1 ;;
esac
EOF
chmod 755 "$INIT_FILE"
mkdir -p /jffs/scripts
for hook in services-start unmount; do
    path="/jffs/scripts/$hook"
    if [ ! -f "$path" ]; then printf '#!/bin/sh\n' > "$path"; fi
    chmod +x "$path"
done
grep -q 'rc.unslung start' /jffs/scripts/services-start || printf '\n/opt/etc/init.d/rc.unslung start\n' >> /jffs/scripts/services-start
grep -q 'S99tv-shuttle stop' /jffs/scripts/unmount || printf '\n%s stop\n' "$INIT_FILE" >> /jffs/scripts/unmount
"$INIT_FILE" start
echo "TV Shuttle 已安装。初始凭据见 $APP_DIR/web-initial-password.txt，已有配置会保留。"
