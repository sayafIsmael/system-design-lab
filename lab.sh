#!/usr/bin/env sh
# One entry point on macOS and Linux. Run "./lab.sh help" for the commands.
# It runs system 01 unless LAB_SYSTEM names another one by number or folder, for example LAB_SYSTEM=02.
# Only one system can run at a time: stop the current one with "down" first.
set -eu
cd "$(dirname "$0")"
PORT="${LAB_PORT:-8080}"

if [ -n "${LAB_SYSTEM:-}" ]; then
  SYSTEM_DIR=$(ls -d systems/"$LAB_SYSTEM"*/ 2>/dev/null | head -n 1 | sed 's:/$::')
  [ -n "$SYSTEM_DIR" ] && [ -f "$SYSTEM_DIR/compose.yaml" ] || { echo "No system matches LAB_SYSTEM=$LAB_SYSTEM. Look in the systems folder."; exit 1; }
  export COMPOSE_FILE="$SYSTEM_DIR/compose.yaml"
  echo "System: ${SYSTEM_DIR#systems/}"
fi

command -v docker >/dev/null 2>&1 || { echo "Docker is not installed."; exit 1; }
docker info >/dev/null 2>&1 || { echo "Docker is not running."; exit 1; }

up() {
  docker compose up -d --build --wait || { echo "Start failed. Run './lab.sh logs' to see why."; exit 1; }
  printf '\n  Running at http://localhost:%s\n\n' "$PORT"
}

case "${1:-}" in
  "")    up
         (command -v xdg-open >/dev/null && xdg-open "http://localhost:$PORT") || (command -v open >/dev/null && open "http://localhost:$PORT") || true
         docker compose run --rm cli ;;
  up)    up ;;
  down)  docker compose down ;;
  reset) docker compose down --volumes ;;
  cli)   docker compose run --rm cli ;;
  test)  up; docker compose run --rm --build test ;;
  logs)  shift; docker compose logs --tail=100 -f "$@" ;;
  stop)  shift; docker compose stop "$@" ;;
  start) shift; docker compose start "$@" ;;
  help)  echo "up | down | reset | cli | test | logs [service] | stop <service> | start <service> | <terminal command>" ;;
  *)     docker compose run --rm cli /app/cli "$@" ;;
esac
