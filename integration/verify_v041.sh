#!/bin/sh
# Run short checks against disposable databases. No endurance workload is launched.
set -eu
case ${AEGIS_VERIFY_RESEARCH:-0} in
    0|1) ;;
    *) echo 'AEGIS_VERIFY_RESEARCH must be 0 or 1' >&2; exit 2 ;;
esac
run_suite() {
    echo "RUN $*"
    "$@" || { status=$?; echo "FAIL $* (exit $status)" >&2; exit "$status"; }
}
run_suite sh integration/verify_v040.sh
for suite in public_lists_v041 context_contract_v041 platform_contracts_v041; do
    run_suite python3 "integration/$suite.py"
done
echo "PASS v0.4.1 public platform contracts and historical short regressions"
if [ "${AEGIS_VERIFY_RESEARCH:-0}" = 1 ]; then
    run_suite sh integration/verify_research_short.sh
else
    echo 'SKIP research suites (set AEGIS_VERIFY_RESEARCH=1 to include them)'
fi
