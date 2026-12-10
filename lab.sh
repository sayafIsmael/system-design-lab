#!/usr/bin/env sh
# One entry point on macOS and Linux. Run "./lab.sh help" for the commands.
set -eu
cd "$(dirname "$0")"
PORT="${LAB_PORT:-8080}"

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
  test)  up; docker compose run --rm cli node --test --test-concurrency=1 "systems/01-url-shortener/tests/*.test.ts" ;;
  logs)  shift; docker compose logs --tail=100 -f "$@" ;;
  stop)  shift; docker compose stop "$@" ;;
  start) shift; docker compose start "$@" ;;
  help)  echo "up | down | reset | cli | test | logs [service] | stop <service> | start <service> | <terminal command>" ;;
  *)     docker compose run --rm cli node platform/cli/main.ts "$@" ;;
esac
