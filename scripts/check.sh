#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export PODMAN_COMPOSE_PROVIDER=${PODMAN_COMPOSE_PROVIDER:-podman-compose}

report_dir=${REPASSE_ARTIFACTS:-"$PWD/artifacts"}
mkdir -p "$report_dir"
report_dir=$(cd "$report_dir" && pwd)

go_tests() (
    local suite=$1
    shift
    cd app
    go test -count=1 -timeout=3m -json -coverpkg=./... \
        -coverprofile="$report_dir/$suite.cover" "$@" ./... | tee "$report_dir/$suite.json"
)

podman_socket() {
    export DOCKER_HOST=${DOCKER_HOST:-unix://${XDG_RUNTIME_DIR:?}/podman/podman.sock}
    if [[ $DOCKER_HOST != unix://* || ! -S ${DOCKER_HOST#unix://} ]]; then
        echo "Ative o socket local com systemctl --user start podman.socket" >&2
        return 1
    fi
}

race_tests() (
    cd app
    if [[ $(go env CGO_ENABLED) == 1 ]]; then
        go test -count=1 -timeout=3m -race -json -tags=integration,component ./...
        exit
    fi
    # Compile with CGO in the Go image and run Testcontainers from the host.
    go mod download
    output=$(mktemp -d)
    trap 'rm -f "$output/stack.test"; rmdir "$output"' EXIT
    podman run --rm \
        -v "$output:/out:Z" \
        -v "$PWD:/src:ro" -w /src \
        -v "$(go env GOMODCACHE):/go/pkg/mod:ro" \
        -v repasse-go-build:/root/.cache/go-build \
        docker.io/library/golang:1.27.4-bookworm /bin/sh -ec '
            go test -count=1 -timeout=3m -race -json ./...
            go test -race -c -tags=integration,component -o /out/stack.test ./tests/component
        '
    (cd tests/component && "$output/stack.test" -test.v -test.timeout 3m)
)

compose_test() (
    local project="repassecheck$$"
    export REPASSE_TAG="$project"
    GRAFANA_PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
    export GRAFANA_PORT
    compose() { podman compose -p "$project" "$@"; }
    cleanup() {
        local status=$?
        if (( status != 0 )); then
            compose logs --tail=40 postgres floci lgtm app simulator demo > "$report_dir/compose-dependencias.log" 2>&1 || true
        fi
        compose down -v
        if podman image exists "localhost/repasse:$project"; then
            podman image rm "localhost/repasse:$project" >/dev/null
        fi
        if podman image exists "localhost/repasse-fixture:$project"; then
            podman image rm "localhost/repasse-fixture:$project" >/dev/null
        fi
    }
    trap cleanup EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM

    timeout 600 podman compose -p "$project" up -d --build
    local demo="${project}_demo_1" app="${project}_app_1"
    test "$(timeout 150 podman wait --condition=exited --interval=1s "$demo")" = 0
    podman exec "$app" /repasse live
    timeout 20 podman exec "$app" /repasse ready
    podman exec "$app" /repasse status
    local result trace address
    result=$(podman logs "$demo")
    printf '%s\n' "$result"
    trace=$(sed -n 's/^OK .*trace_id=\([a-f0-9]*\)$/\1/p' <<<"$result")
    test "${#trace}" = 32
    address=$(podman port "${project}_lgtm_1" 3000/tcp)
    python3 scripts/smoke.py "http://$address" "$trace"

    local postgres="${project}_postgres_1"
    for dependency in "$postgres" "${project}_floci_1" "${project}_lgtm_1"; do
        timeout 15 podman healthcheck run "$dependency"
    done
    podman stop "$postgres"
    podman exec "$app" /repasse live
    if podman exec "$app" /repasse ready; then
        echo "Prontidão passou com PostgreSQL parado" >&2
        return 1
    fi
    podman start "$postgres"
    timeout 30 bash -c 'until podman exec "$1" /repasse ready; do sleep 1; done' health "$app"
    echo "OK liveness, readiness durante interrupção e recuperação do PostgreSQL"
)

case "${1:-all}" in
    unit) go_tests unit ;;
    integration)
        podman_socket
        go_tests integration -tags=integration -run '^(TestAllocationRelease|TestAtomicOutboxAndInbox|TestConcurrentLedger|TestLedgerIdentifiersUpgrade|TestPixDestination|TestPixStages|TestPositionAndStatement|TestProviderPaymentIdentity|TestRedeliveryAndDeadLetter|TestRefundItems|TestTraceableSplit|TestVersionedCommission)$'
        ;;
    component)
        podman_socket
        go_tests component -tags=component -run '^TestComponent$'
        ;;
    race)
        podman_socket
        race_tests 2>&1 | tee "$report_dir/race.log"
        ;;
    compose) compose_test ;;
    all)
        podman_socket
        podman compose version
        (cd app && go mod tidy -diff && go vet -tags=integration,component ./...) 2>&1 | tee "$report_dir/lint.log"
        "$0" unit
        "$0" integration
        "$0" component
        "$0" race
        compose_test 2>&1 | tee "$report_dir/compose.log"
        ;;
    *) echo "Use: $0 [unit|integration|component|race|compose|all]" >&2; exit 2 ;;
esac
