#!/bin/sh
# Run from the repository root in Linux/WSL. Optional arguments name ongoing soak checkpoints.
set -eu
if [ "$#" -gt 0 ]; then
    python3 integration/endurance_status.py "$@"
fi
race_dir=$(mktemp -d)
export GORACE="halt_on_error=1 log_path=$race_dir/race"
run() {
    echo "RUN $*"
    "$@"
}
run go mod verify
run go vet ./...
run go vet -tags integration ./integration
run go test -race -count=1 ./...
run go run ./cmd/aegis version
run env GOFLAGS=-race python3 integration/acceptance.py
run env GOFLAGS=-race python3 integration/research_acceptance.py
run python3 integration/migration.py
run python3 integration/migration_v3.py
run python3 integration/migration_v4.py
run python3 integration/multireview_v030.py
run env GOFLAGS=-race python3 integration/runtime_v030.py
run python3 integration/blob_v030.py
run python3 integration/large_blob_v030.py
run python3 integration/container_v030.py
if [ -n "$(ls -A "$race_dir")" ]; then
    echo "Race detector output in $race_dir" >&2
    exit 1
fi
rmdir "$race_dir"
echo "PASS full short regression suite"
