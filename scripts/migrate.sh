#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
case "${1:-status}" in
  up|status) exec podman compose run --rm --no-deps app "${1:-status}" ;;
  *) echo "Use: $0 [status|up]" >&2; exit 2 ;;
esac
