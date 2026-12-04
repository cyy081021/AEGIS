"""Storage round trip for the research question ledger.

The unit tests exercise the ledger in memory. This one runs it against a real
PostgreSQL instance, because the guarantees that matter live in SQL: saving the
same history twice must not duplicate it, a stale snapshot must not blank recorded
evidence, and a concluded question must not reopen behind the operator's back.
"""
import os
import subprocess
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, service
from counter_research_b04 import environment
from http_fixture import Client
from research_acceptance import prepare


class QuestionLedgerRoundTrip(unittest.TestCase):
    def test_store_round_trip(self):
        with TemporaryDirectory(prefix="qlrt-pg-", dir="/tmp") as pg:
            with TemporaryDirectory(prefix="qlrt-app-", dir="/tmp") as app:
                with database(Path(pg)) as (dsn, sql, _):
                    binary, env, tokens = environment(Path(app), dsn)
                    env = {k: v for k, v in env.items() if "API_KEY" not in k.upper()}
                    env.pop("AEGIS_CLOUD_PROVIDER_FILE", None)
                    with service(binary, env) as url:
                        api = Client(url, tokens)
                        project, _, _ = prepare(api)
                    project_id = project.strip("/")
                    result = subprocess.run(
                        ["go", "test", "-tags", "integration", "-count=1",
                         "-run", "TestQuestion(LedgerRoundTrip|CorrectionSurvivesStorage|SupplementSurvivesStorage)|TestExpireAcceptedIntegration", "-v", "./internal/exportcheck"],
                        cwd=str(ROOT),
                        env=dict(os.environ, AEGIS_FIXTURE_DSN=dsn, AEGIS_FIXTURE_PROJECT=project_id,
                                 GOFLAGS="-buildvcs=false", GOTOOLCHAIN="local", GOPROXY="off"),
                        capture_output=True, text=True)
                    keep = Path(os.environ.get("AEGIS_QUESTION_LEDGER_LOG", str(ROOT / "work/verify/go-test.log")))
                    keep.parent.mkdir(parents=True, exist_ok=True)
                    keep.write_text(result.stdout + result.stderr, encoding="utf-8")
                    self.assertEqual(result.returncode, 0,
                                     f"round trip failed:\n{result.stdout[-3000:]}\n{result.stderr[-3000:]}")
                    self.assertIn("PASS", result.stdout)
                    diagnostics = subprocess.run(
                        ["go", "test", "-tags", "integration", "-count=1",
                         "-run", "TestDispatch(ErrorClass|TraceRedacts|DiagnosticsIntegration)|TestProviderLedgerWireCapacityIntegration", "-v", "./internal/coreb"],
                        cwd=str(ROOT),
                        env=dict(os.environ, AEGIS_FIXTURE_DSN=dsn, AEGIS_FIXTURE_PROJECT=project_id,
                                 GOFLAGS="-buildvcs=false", GOTOOLCHAIN="local", GOPROXY="off"),
                        capture_output=True, text=True)
                    trace_log = Path(os.environ.get("AEGIS_DISPATCH_DIAGNOSTICS_LOG",
                                                    str(ROOT / "work/verify/dispatch-diagnostics-go.log")))
                    trace_log.parent.mkdir(parents=True, exist_ok=True)
                    trace_log.write_text(diagnostics.stdout + diagnostics.stderr, encoding="utf-8")
                    self.assertEqual(diagnostics.returncode, 0,
                                     f"dispatch diagnostics failed:\n{diagnostics.stdout[-3000:]}\n{diagnostics.stderr[-3000:]}")
                    self.assertIn("PASS", diagnostics.stdout)


if __name__ == "__main__":
    unittest.main()
