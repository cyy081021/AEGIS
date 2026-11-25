#!/bin/sh
# Run short checks against disposable databases. No endurance workload is launched.
set -eu
sh integration/verify_v040.sh
for suite in public_lists_v041 context_contract_v041 platform_contracts_v041; do
    echo "RUN python3 integration/$suite.py"
    python3 "integration/$suite.py"
done
echo "PASS v0.4.1 public platform contracts and historical short regressions"
