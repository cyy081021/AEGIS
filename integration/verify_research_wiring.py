"""Check the optional short-suite switch, failure propagation and report paths without starting a service."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


SCRIPTS = Path(__file__).resolve().parent
PUBLIC = ["public_lists_v041", "context_contract_v041", "platform_contracts_v041"]
RESEARCH = ["track_c_research_review_brief", "counter_research_b04", "export_check_faults_b03"]


class ResearchWiring(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        directory = self.root / "integration"
        directory.mkdir()
        for name in ("verify_v041.sh", "verify_research_short.sh"):
            shutil.copyfile(SCRIPTS / name, directory / name)
        (directory / "verify_v040.sh").write_text("exit 0\n")
        runner = self.root / "python3"
        runner.write_text("""#!/bin/sh
suite=$(basename "$1" .py)
echo "$suite" >> "$TRACE"
if [ "$suite" = "$FAIL_CASE" ]; then exit 23; fi
while [ "$#" -gt 0 ]; do
    if [ "$1" = --out ] && [ "$suite" != "$MISSING_REPORT" ]; then echo '{}' > "$2"; fi
    shift
done
""")
        runner.chmod(0o700)
        self.trace = self.root / "trace"
        self.env = dict(PATH=str(self.root) + os.pathsep + os.defpath, TRACE=str(self.trace),
                        AEGIS_RESEARCH_REPORT_DIR=str(self.root),
                        AEGIS_RESEARCH_SERVER=str(runner), AEGIS_RESEARCH_MODEL=str(runner))

    def launch(self, **overrides):
        self.trace.write_text("")
        return subprocess.run(["sh", "integration/verify_v041.sh"], cwd=self.root,
                              env={**self.env, **overrides}, capture_output=True, text=True)

    def test_default_and_invalid_switch(self):
        result = self.launch(AEGIS_RESEARCH_MODEL="")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.trace.read_text().splitlines(), PUBLIC)
        self.assertFalse(list(self.root.glob("aegis-research.*")))
        self.assertEqual(self.launch(AEGIS_VERIFY_RESEARCH="yes").returncode, 2)
        self.assertEqual(self.trace.read_text(), "")

    def test_opt_in_runs_once_and_preserves_previous_reports(self):
        for _ in range(2):
            result = self.launch(AEGIS_VERIFY_RESEARCH="1")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(self.trace.read_text().splitlines(), PUBLIC + RESEARCH)
        folders = list(self.root.glob("aegis-research.*"))
        self.assertEqual(len(folders), 2)
        for path in folders:
            self.assertEqual({p.stem for p in path.glob("*.json")}, set(RESEARCH))

    def test_failure_names_the_suite_and_stops(self):
        result = self.launch(AEGIS_VERIFY_RESEARCH="1", FAIL_CASE=RESEARCH[1])
        self.assertEqual(result.returncode, 23)
        self.assertIn("FAIL " + RESEARCH[1], result.stderr)
        self.assertEqual(self.trace.read_text().splitlines(), PUBLIC + RESEARCH[:2])

    def test_missing_asset_or_report_cannot_pass(self):
        result = self.launch(AEGIS_VERIFY_RESEARCH="1", AEGIS_RESEARCH_MODEL="")
        self.assertEqual(result.returncode, 2)
        self.assertIn("AEGIS_RESEARCH_MODEL", result.stderr)
        self.assertEqual(self.trace.read_text().splitlines(), PUBLIC)
        result = self.launch(AEGIS_VERIFY_RESEARCH="1", MISSING_REPORT=RESEARCH[0])
        self.assertEqual(result.returncode, 1)
        self.assertIn("FAIL " + RESEARCH[0] + " (missing report)", result.stderr)


if __name__ == "__main__":
    unittest.main(verbosity=2)
