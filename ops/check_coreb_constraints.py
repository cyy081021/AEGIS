#!/usr/bin/env python3
"""Read-only check of the capacity constraints a database actually enforces.

The source raises several numeric ceilings (message length, invocation source
count, fixed-source array length, provider request bytes). A fresh install
creates them with the current constants, but an existing database is not
re-checked against those numbers: Core-B returns early when its marker exists
and C.3.1 only re-applies its SQL while fixed_context_schema is still at
version 3. This tool reads the live definitions and compares them with the
constants the current source would create.

It never writes. It needs psql and a DSN with read access.

    AEGIS_DSN='dbname=... host=/var/run/postgresql sslmode=disable' \
        python3 ops/check_coreb_constraints.py [--json]

Exit codes: 0 every checked ceiling matches the source, 1 a ceiling is lower,
missing or unreadable, 2 the database or the source constants could not be read.
"""
import argparse
import json
import os
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent

# Every expectation is derived from the file that creates the constraint, so a
# constant change in the source is picked up without editing this script.
SOURCES = {
    "message_content": ("internal/coreb/schema.go", r"length\(content\) BETWEEN 1 AND (\d+)"),
    "invocation_source_count": ("internal/coreb/schema.go", r"source_count BETWEEN 1 AND (\d+)"),
    "c31_invocation_source_count": ("internal/coreb/c31_document.sql", r"source_count BETWEEN 0 AND (\d+)"),
    "fixed_sources": ("internal/coreb/c31_document.sql", r"jsonb_array_length\(sources\) BETWEEN 0 AND (\d+)"),
}

# The provider ledger ceiling is computed from two constants.
CLOUD_DEPLOYMENT = ("internal/agentruntime/cloud.go", r"maxCloudDeploymentInputBytes\s*=\s*1\s*<<\s*(\d+)")
CLOUD_REQUEST_EXTRA = ("internal/agentruntime/cloud.go", r"MaxCloudRequestBytes\s*=\s*maxCloudDeploymentInputBytes\s*\+\s*(\d+)")

CHECKS = [
    # name, table, regex that identifies the constraint definition, expected key
    ("message_content", "coreb_messages", r"length\(content\)", "message_content"),
    ("invocation_source_count", "coreb_invocations", r"source_count", "invocation_source_count"),
    ("fixed_sources", "fixed_context_snapshots", r"jsonb_array_length\(sources\)", "fixed_sources"),
    ("provider_request_bytes", "coreb_provider_dispatches", r"octet_length\(request_body\)", "provider_request_bytes"),
]

VERSION_QUERY = """
SELECT 'aegis_version', (SELECT max(version)::text FROM aegis_version) WHERE to_regclass('aegis_version') IS NOT NULL
UNION ALL SELECT 'coreb_schema_marker', (SELECT max(version)::text FROM coreb_schema_marker) WHERE to_regclass('coreb_schema_marker') IS NOT NULL
UNION ALL SELECT 'fixed_context_schema', (SELECT max(version)::text FROM fixed_context_schema) WHERE to_regclass('fixed_context_schema') IS NOT NULL
UNION ALL SELECT 'fixed_research_action_schema', (SELECT max(version)::text FROM fixed_research_action_schema) WHERE to_regclass('fixed_research_action_schema') IS NOT NULL
ORDER BY 1
"""

CONSTRAINT_QUERY = """
SELECT c.relname, con.conname, pg_get_constraintdef(con.oid)
FROM pg_constraint con JOIN pg_class c ON c.oid = con.conrelid
WHERE c.relnamespace = current_schema()::regnamespace
  AND c.relname IN ('coreb_messages','coreb_invocations','fixed_context_snapshots','coreb_provider_dispatches')
  AND con.contype = 'c' AND con.convalidated
ORDER BY 1, 2
"""


def expected_from_source():
    values, notes = {}, {}
    for key, (rel, pattern) in SOURCES.items():
        text = (ROOT / rel).read_text(encoding="utf-8")
        found = re.search(pattern, text)
        if found:
            values[key] = int(found.group(1))
            notes[key] = f"{rel}:{text[:found.start()].count(chr(10)) + 1}"
        else:
            notes[key] = f"{rel}: pattern not found"
    try:
        cloud = (ROOT / CLOUD_DEPLOYMENT[0]).read_text(encoding="utf-8")
        shift = re.search(CLOUD_DEPLOYMENT[1], cloud)
        extra = re.search(CLOUD_REQUEST_EXTRA[1], cloud)
        if shift and extra:
            values["provider_request_bytes"] = (1 << int(shift.group(1))) + int(extra.group(1))
            notes["provider_request_bytes"] = f"{CLOUD_DEPLOYMENT[0]}: derived from maxCloudDeploymentInputBytes + {extra.group(1)}"
        else:
            notes["provider_request_bytes"] = f"{CLOUD_DEPLOYMENT[0]}: pattern not found"
    except OSError as err:
        notes["provider_request_bytes"] = f"{CLOUD_DEPLOYMENT[0]}: {err}"
    return values, notes


def psql(dsn, query):
    proc = subprocess.run(
        ["psql", "-XAt", "-w", "-v", "ON_ERROR_STOP=1", dsn, "-c", query],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
    )
    if proc.returncode != 0:
        raise RuntimeError(proc.stderr.strip() or f"psql exited {proc.returncode}")
    return [line for line in proc.stdout.splitlines() if line.strip()]


def numbers(definition):
    return [int(n) for n in re.findall(r"\d+", definition)]


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--dsn", default=os.environ.get("AEGIS_DSN"), help="libpq connection string (default: $AEGIS_DSN)")
    parser.add_argument("--json", action="store_true", help="print machine-readable output")
    args = parser.parse_args()
    if not args.dsn:
        print("set AEGIS_DSN or pass --dsn", file=sys.stderr)
        return 2

    expected, notes = expected_from_source()
    try:
        versions = dict(line.split("|", 1) for line in psql(args.dsn, VERSION_QUERY))
        constraints = [line.split("|", 2) for line in psql(args.dsn, CONSTRAINT_QUERY)]
    except (RuntimeError, OSError) as err:
        print(f"cannot read the database: {err}", file=sys.stderr)
        return 2

    report, failed = [], False
    for name, table, pattern, key in CHECKS:
        want = expected.get(key)
        matching = [(con, definition) for rel, con, definition in constraints if rel == table and re.search(pattern, definition)]
        if want is None:
            report.append({"check": name, "table": table, "status": "unknown", "reason": "source constant not derived", "source": notes.get(key), "constraints": matching})
            failed = True
            continue
        if not matching:
            report.append({"check": name, "table": table, "status": "missing", "expected_max": want, "source": notes.get(key), "constraints": []})
            failed = True
            continue
        # The effective ceiling is the smallest upper bound any validated check
        # enforces on the same expression.
        caps = []
        for con, definition in matching:
            bounds = numbers(definition)
            if bounds:
                caps.append((max(bounds), con, definition))
        effective = min(caps) if caps else (None, None, None)
        status = "match" if effective[0] is not None and effective[0] == want else ("lower" if effective[0] is not None and effective[0] < want else "unexpected")
        if status != "match":
            failed = True
        report.append({
            "check": name, "table": table, "status": status, "expected_max": want,
            "effective_max": effective[0], "effective_constraint": effective[1],
            "source": notes.get(key),
            "constraints": [{"name": con, "definition": definition} for con, definition in matching],
        })

    result = {"dsn_given": True, "versions": versions, "checks": report, "passed": not failed}
    if args.json:
        print(json.dumps(result, ensure_ascii=False, indent=2))
    else:
        print("versions: " + ", ".join(f"{k}={v}" for k, v in sorted(versions.items())))
        for item in report:
            print(f"[{item['status']}] {item['check']} on {item['table']}: expected <= {item.get('expected_max')} "
                  f"(source {item.get('source')}), effective <= {item.get('effective_max')} via {item.get('effective_constraint')}")
            for con in item["constraints"]:
                print(f"    {con['name']}: {con['definition']}")
        print("result: " + ("all checked ceilings match the source" if not failed else "at least one ceiling differs from the source"))
    return 0 if not failed else 1


if __name__ == "__main__":
    sys.exit(main())
