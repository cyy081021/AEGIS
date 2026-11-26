"""Run the focused R1 provenance test in a disposable private PostgreSQL cluster."""
import os
from pathlib import Path
import subprocess
import tempfile

from acceptance import ROOT, database, run


def main():
    with tempfile.TemporaryDirectory(prefix="aegis-r1-lineage-") as name:
        with database(Path(name)) as (dsn, _sql, _restart):
            env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_FIXTURE_DSN=dsn)
            migrated = run(["go", "run", "./cmd/aegis", "migrate"], cwd=ROOT, env=env)
            tested = subprocess.run(
                ["go", "test", "-tags", "integration", "-run", "^TestR1ResearchLineageConstraints$", "-count=1", "./integration"],
                cwd=ROOT, env=env, text=True, capture_output=True,
            )
            status = "PASS" if tested.returncode == 0 else "FAIL"
            controls = ("Controls: raw output required; running/cancelled/interrupted and missing-output retests rejected; conforms requires a succeeded revised run while an ended old run may fail with raw output; runtime environment tuple mismatch rejected; program input at ordinal 1 accepted; protocol and other fixed inputs matched; project scope, ranges, tuple integrity, idempotent output binding, member removal/re-add, duplicate retest history checked.\n"
                        if tested.returncode == 0 else "Controls: NOT ACCEPTED because the focused test failed.\n")
            report = ("Migration: PASS\n" + migrated.stdout + migrated.stderr +
                      f"Test: TestR1ResearchLineageConstraints {status}\n" + controls +
                      tested.stdout + tested.stderr)
            log = ROOT / "docs/verification/core-r1/research-lineage.log"
            log.parent.mkdir(parents=True, exist_ok=True)
            log.write_text(report, encoding="utf-8")
            print(report, end="")
            if tested.returncode != 0:
                raise SystemExit(tested.returncode)


if __name__ == "__main__":
    main()
