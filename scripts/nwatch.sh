#!/bin/sh
# 在发布目录或源码根目录管理 nwatch：start、stop、restart、status、logs。
# 已安装且工作目录一致的 systemd 服务交给 systemctl；否则在本目录后台运行。
set -eu

name=nwatch
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
if [ -x "$here/$name" ]; then
  base=$here
elif [ -x "$here/../$name" ]; then
  base=$(CDPATH= cd -- "$here/.." && pwd)
else
  base=$here
fi
bin=$base/$name
pidfile=$base/run/$name.pid
logfile=$base/logs/$name.log
lockfile=$base/run/$name.lock

usage() {
  echo "用法: nwatch.sh {start|stop|restart|status|logs}"
  exit 2
}

unit_here() {
  command -v systemctl >/dev/null 2>&1 || return 1
  wd=$(systemctl show "$name.service" -p WorkingDirectory --value 2>/dev/null || true)
  [ -n "$wd" ] || return 1
  wd=$(CDPATH= cd -- "$wd" 2>/dev/null && pwd || true)
  [ "$wd" = "$base" ]
}

pid_running() {
  [ -f "$pidfile" ] || return 1
  pid=$(cat "$pidfile" 2>/dev/null || true)
  [ -n "$pid" ] || return 1
  [ -d "/proc/$pid" ] || return 1
  exe=$(readlink "/proc/$pid/exe" 2>/dev/null || true)
  [ "$exe" = "$bin" ]
}

running() {
  if unit_here; then
    systemctl is-active --quiet "$name.service"
    return
  fi
  pid_running
}

start_local() {
  mkdir -p "$base/run" "$base/logs"
  if [ ! -x "$bin" ]; then
    echo "找不到可执行文件 $bin" >&2
    exit 1
  fi
  if pid_running; then
    return 0
  fi
  rm -f "$pidfile"
  (
    cd "$base"
    nohup "$bin" >>"$logfile" 2>&1 &
    echo $! >"$pidfile"
  )
}

stop_local() {
  if ! pid_running; then
    rm -f "$pidfile"
    return 0
  fi
  pid=$(cat "$pidfile")
  kill -TERM "$pid" 2>/dev/null || true
  i=0
  while [ "$i" -lt 20 ]; do
    if ! pid_running; then
      rm -f "$pidfile"
      return 0
    fi
    i=$((i + 1))
    sleep 0.5
  done
  echo "进程 $pid 没有在限时内退出" >&2
  return 1
}

cmd=${1:-}
[ "$#" -eq 1 ] || usage
case $cmd in
  start|stop|restart|status|logs) ;;
  *) usage ;;
esac

mkdir -p "$base/run"
exec 9>"$lockfile"
if ! flock -n 9; then
  echo "另一个 nwatch.sh 正在执行" >&2
  exit 1
fi

if unit_here; then
  case $cmd in
    start) systemctl start "$name.service" ;;
    stop) systemctl stop "$name.service" ;;
    restart) systemctl restart "$name.service" ;;
    status)
      if systemctl is-active --quiet "$name.service"; then
        echo "running"
        exit 0
      fi
      echo "stopped"
      exit 3
      ;;
    logs) exec journalctl -u "$name.service" -n 100 -f ;;
  esac
  exit $?
fi

case $cmd in
  start) start_local ;;
  stop) stop_local ;;
  restart)
    stop_local
    start_local
    ;;
  status)
    if pid_running; then
      echo "running"
      exit 0
    fi
    echo "stopped"
    exit 3
    ;;
  logs)
    mkdir -p "$base/logs"
    touch "$logfile"
    exec tail -n 100 -f "$logfile"
    ;;
esac
