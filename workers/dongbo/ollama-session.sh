#!/usr/bin/env bash
set -Eeuo pipefail

export OLLAMA_KEEP_ALIVE=0
/data/dongbo/bin/ollama-serve.sh &
ollama_pid=$!

stop_ollama() {
  trap - EXIT HUP INT TERM
  if kill -0 "$ollama_pid" 2>/dev/null; then
    kill -TERM "$ollama_pid" 2>/dev/null || true
  fi
  wait "$ollama_pid" 2>/dev/null || true
}
trap stop_ollama EXIT HUP INT TERM

while kill -0 "$ollama_pid" 2>/dev/null; do
  read_status=0
  IFS= read -r -t 1 _line || read_status=$?
  case "$read_status" in
    0) ;;
    1) break ;;
    *) if [ "$read_status" -le 128 ]; then break; fi ;;
  esac
done
