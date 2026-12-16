#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
exec podman compose exec -T simulator /repasse-fixture demo "${1:-success}"
