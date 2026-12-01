#!/bin/sh
# Opt-in, deterministic checks using the pinned local template and tokenizer.
# Run from the repository root. Each existing suite creates its own PostgreSQL cluster.
set -eu
umask 077
server=${AEGIS_RESEARCH_SERVER:-}
model=${AEGIS_RESEARCH_MODEL:-}
if [ ! -f "$server" ] || [ ! -x "$server" ]; then
    echo 'FAIL research setup: set AEGIS_RESEARCH_SERVER to the pinned llama-server executable' >&2
    exit 2
fi
if [ ! -f "$model" ] || [ ! -r "$model" ]; then
    echo 'FAIL research setup: set AEGIS_RESEARCH_MODEL to the pinned readable GGUF' >&2
    exit 2
fi
reports=$(mktemp -d "${AEGIS_RESEARCH_REPORT_DIR:-${TMPDIR:-/tmp}}/aegis-research.XXXXXXXX")
echo "Research reports: $reports"
run_suite() {
    suite=$1
    shift
    echo "RUN $suite"
    python3 "integration/$suite.py" --server "$server" --model "$model" --out "$reports/$suite.json" "$@" ||
        { status=$?; echo "FAIL $suite (exit $status); reports: $reports" >&2; exit "$status"; }
    if [ ! -s "$reports/$suite.json" ]; then
        echo "FAIL $suite (missing report); reports: $reports" >&2
        exit 1
    fi
    echo "PASS $suite"
}
run_suite track_c_research_review_brief
run_suite counter_research_b04 --a06 --context-window 12288
run_suite export_check_faults_b03
