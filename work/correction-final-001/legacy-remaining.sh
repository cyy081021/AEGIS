#!/bin/sh
set -eu
export GORACE=halt_on_error=1
run() {
    echo "RUN $*"
    "$@"
}
# verify_v041.sh already completed its Go prerequisites. Resume its 16
# independent integration suites after the host VCS-stamping build stalled.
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
run python3 integration/agent_config_v040.py
run python3 integration/agent_v040.py
run python3 integration/migration_v5.py
run python3 integration/public_lists_v041.py
run python3 integration/context_contract_v041.py
run python3 integration/platform_contracts_v041.py
echo "PASS all 16 remaining legacy suites"
