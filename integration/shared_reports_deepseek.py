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
    mission = NARROW_MISSION if os.getenv("AEGIS_NARROW") else MISSION
    manual, lab_factory, item_path = MANUAL, SharedReportsLab, "/reports/{resource_id}"
    target_source, batch = ROOT / "integration/fixtures/http_shared_reports_lab.py", "shared-reports-live@1"
    plan_doc = ROOT / "docs/development/SHARED_REPORTS_LIVE_PLAN.md"
    # A target may replace the tool builder, the deployment registry and the plan
    # builder. Everything else is one execution path, so no branch can set up a
    # target and then forget to run it.
    builders = {}
    if os.getenv("AEGIS_TARGET") in {"docs", "clean", "archive", "cover", "rules"}:
        from fixtures.http_docs_lab import (
            ARCHIVE_MISSION, CLEAN_MISSION, COVERAGE_MISSION, MANUAL as DOCS_MANUAL,
            MISSION as DOCS_MISSION, RULES_MISSION, ArchiveOnlyLab, CleanDocsLab, DocsLab)
        target = os.getenv("AEGIS_TARGET")
        mission = {"clean": CLEAN_MISSION, "archive": ARCHIVE_MISSION,
                   "cover": COVERAGE_MISSION, "rules": RULES_MISSION}.get(target, DOCS_MISSION)
        manual = DOCS_MANUAL
        lab_factory = {"clean": CleanDocsLab, "archive": ArchiveOnlyLab}.get(target, DocsLab)
        item_path, target_source = "/docs/{resource_id}", ROOT / "integration/fixtures/http_docs_lab.py"
        batch = {"clean": "docs-clean@1", "archive": "docs-archive@1",
                 "cover": "docs-cover@1", "rules": "docs-rules@1"}.get(target, "docs-live@1")
    elif os.getenv("AEGIS_TARGET") in {"transfer", "transfer-clean", "transfer-split",
                                      "transfer-divided", "transfer-divided-class"}:
        from fixtures.http_transfer_lab import (
            MANUAL as TRANSFER_MANUAL, MISSION as TRANSFER_MISSION,
            ClassDividedTransferLab, CompliantTransferLab, DividedTransferLab, SplitTransferLab, TransferLab)
        target = os.getenv("AEGIS_TARGET")
        mission, manual = TRANSFER_MISSION, TRANSFER_MANUAL
        lab_factory = {"transfer-clean": CompliantTransferLab,
                       "transfer-split": SplitTransferLab,
                       "transfer-divided": DividedTransferLab,
                       "transfer-divided-class": ClassDividedTransferLab}.get(target, TransferLab)
        item_path, target_source = "/requests/{resource_id}", ROOT / "integration/fixtures/http_transfer_lab.py"
        batch = {"transfer-clean": "transfer-clean@1",
                 "transfer-split": "transfer-split@1",
                 "transfer-divided": "transfer-divided@1",
                 "transfer-divided-class": "transfer-divided-class@1"}.get(target, "transfer@1")
    elif os.getenv("AEGIS_TARGET") in {"source", "source-multi"}:
        if os.getenv("AEGIS_TARGET") == "source-multi":
            from fixtures.source_multi_lab import MANUAL as SRC_MANUAL, MISSION as SRC_MISSION, MultiSourceLab
            lab_factory = MultiSourceLab
            batch = "source-multi@1"
        else:
            from fixtures.source_lab import MANUAL as SRC_MANUAL, MISSION as SRC_MISSION, SourceLab
            lab_factory = SourceLab
            batch = "source-mechanism@1"
        mission, manual = SRC_MISSION, SRC_MANUAL
        item_path = None
        target_source = ROOT / ("integration/fixtures/source_multi_lab.py"
                                if batch == "source-multi@1" else "integration/fixtures/source_lab.py")
        plan_doc = ROOT / "docs/development/SOURCE-MECHANISM-PLAN.md"
        builders = {"tools_builder": identity.build_source_tools,
                    "registry_builder": identity.source_registry_for,
                    "plan_builder": identity.create_source_plan}
    result = identity.execute(
        args.out, credential, prepare_only=args.prepare, mission=mission, manual=manual,
        lab_factory=lab_factory, item_path=item_path, plan_doc=plan_doc,
        target_source=target_source,
        entrypoint_source=Path(__file__).resolve(), batch=batch, **builders,
    )
    print(json.dumps({key: result.get(key) for key in (
        "status", "run_state", "run_reason", "model_calls", "tool_executions",
        "error", "ledger_error", "collection_error",
    )}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
