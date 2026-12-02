"""One bounded research run against a separate shared-report business object.

Reuses the existing identity driver, provider, tool registration, execution,
evidence collection and budgets. Importing this file starts no services.
"""
import argparse
import os
import json
from pathlib import Path

from acceptance import ROOT
import http_identity_deepseek as identity
from fixtures.http_shared_reports_lab import MANUAL, MISSION, NARROW_MISSION, SharedReportsLab


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--prepare", action="store_true")
    mode.add_argument("--execute", action="store_true")
    parser.add_argument("--out", type=lambda value: Path(value).resolve(), required=True)
    args = parser.parse_args()
    credential = "unused-preflight-key" if args.prepare else identity.ds.obtain_credential()[0]
    result = identity.execute(
        args.out, credential, prepare_only=args.prepare, mission=(NARROW_MISSION if os.getenv('AEGIS_NARROW') else MISSION), manual=MANUAL,
        lab_factory=SharedReportsLab, item_path="/reports/{resource_id}",
        plan_doc=ROOT / "docs/development/SHARED_REPORTS_LIVE_PLAN.md",
        target_source=ROOT / "integration/fixtures/http_shared_reports_lab.py",
        entrypoint_source=Path(__file__).resolve(), batch="shared-reports-live@1",
    )
    print(json.dumps({key: result.get(key) for key in (
        "status", "run_state", "run_reason", "model_calls", "tool_executions",
        "error", "ledger_error", "collection_error",
    )}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
