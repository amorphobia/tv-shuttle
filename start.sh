#!/usr/bin/env bash
# Run from the repository after make linux-amd64, or set APP_DIR and APP_BIN.
set -eu
umask 077
cd "${APP_DIR:-$(dirname "$(readlink -f "$0")")}"
APP_DIR=$PWD
APP_BIN=${APP_BIN:-"$APP_DIR/build/linux-amd64/tv-shuttle"}
CONFIG=${CONFIG:-"$APP_DIR/build/config.yaml"}
PID_FILE="$APP_DIR/tv-shuttle.pid"
LOG_FILE="$APP_DIR/tv-shuttle.log"

running() {
    [[ -r $PID_FILE ]] || return 1
    read -r pid < "$PID_FILE" || return 1
    [[ $pid =~ ^[1-9][0-9]*$ ]] && [[ /proc/$pid/exe -ef "$APP_BIN" ]]
}
start() {
    if running; then echo "TV Shuttle already running ($pid)"; return; fi
    [[ -x $APP_BIN ]] || { echo "Missing $APP_BIN. Run make linux-amd64." >&2; exit 1; }
    nohup "$APP_BIN" -config "$CONFIG" >> "$LOG_FILE" 2>&1 &
    echo "$!" > "$PID_FILE"
    sleep 2
    running || { echo "Start failed; see $LOG_FILE" >&2; exit 1; }
    echo "TV Shuttle running ($pid), config $CONFIG"
}
stop() {
    if ! running; then echo "No matching TV Shuttle process"; return; fi
    kill "$pid"
    for i in {1..10}; do
        if ! running; then rm -f "$PID_FILE"; return; fi
        sleep 1
    done
    echo "TV Shuttle still running" >&2
    return 1
}
case "${1:-start}" in
    start) start ;;
    stop) stop ;;
    restart) stop && start ;;
    status) if running; then echo "TV Shuttle running ($pid)"; else echo "TV Shuttle stopped"; fi ;;
    log) tail -f "$LOG_FILE" ;;
    *) echo "Usage: $0 {start|stop|restart|status|log}" >&2; exit 1 ;;
esac
