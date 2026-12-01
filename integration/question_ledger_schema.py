"""Schema check for the research question ledger.

Starting the service applies every migration, so this is the cheapest way to see
the question and evidence migrations run on a real PostgreSQL instance.
"""
import os
import json
import subprocess
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run, service
from counter_research_b04 import install


class QuestionLedgerSchema(unittest.TestCase):
    def test_v16_labels_survive_failed_and_successful_upgrade(self):
        migrations = ROOT / "internal/bootstrap/migrations"
        with TemporaryDirectory(prefix="ledger-upgrade-", dir="/tmp") as folder:
            root = Path(folder)
            binary = root / "aegis"
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT)
            with database(root) as (dsn, sql, restart):
                for path in sorted(migrations.glob("[0-9][0-9][0-9]*.sql")):
                    if int(path.name[:3]) <= 16:
                        sql(path.read_text())
                self.assertEqual(sql("SELECT version FROM aegis_version"), "16")
                sql("""INSERT INTO projects(name) VALUES('Synthetic ledger upgrade');
                    INSERT INTO r1_questions(project,run_id,key,statement,origin,raised_by,checks,state)
                    VALUES(1,7,'old','Recorded sample','script','obs:5','[]','unresolved');
                    INSERT INTO r1_question_events(project,run_id,seq,kind,question_key,caused_by)
                    VALUES(1,7,1,'raised','old','obs:5')""")
                query = """SELECT jsonb_build_array(
                    (SELECT to_jsonb(q)-'raised_ref' FROM r1_questions q WHERE key='old'),
                    (SELECT to_jsonb(e)-'evidence_ref' FROM r1_question_events e WHERE seq=1))"""
                history = sql(query)
                before = {"version": 16, "rows": history,
                          "raised_ref_column": sql("SELECT count(*) FROM information_schema.columns WHERE table_name='r1_questions' AND column_name='raised_ref'"),
                          "evidence_ref_column": sql("SELECT count(*) FROM information_schema.columns WHERE table_name='r1_question_events' AND column_name='evidence_ref'")}
                # Cause the second ALTER in v17 to fail after the first was issued.
                sql("ALTER TABLE r1_question_events ADD COLUMN evidence_ref jsonb")
                env = dict(os.environ, AEGIS_DSN=dsn)
                failed = subprocess.run([binary, "migrate"], env=env, capture_output=True, text=True)
                self.assertNotEqual(failed.returncode, 0)
                self.assertIn("evidence_ref", failed.stderr)
                self.assertEqual(sql("SELECT version FROM aegis_version"), "16")
                self.assertEqual(sql("SELECT count(*) FROM information_schema.columns "
                                     "WHERE table_name='r1_questions' AND column_name='raised_ref'"), "0")
                self.assertEqual(sql(query), history)
                after_failure = {"version": 16, "rows_unchanged": sql(query) == history,
                                 "raised_ref_column": sql("SELECT count(*) FROM information_schema.columns WHERE table_name='r1_questions' AND column_name='raised_ref'"),
                                 "evidence_ref_column": sql("SELECT count(*) FROM information_schema.columns WHERE table_name='r1_question_events' AND column_name='evidence_ref'")}
                sql("ALTER TABLE r1_question_events DROP COLUMN evidence_ref")
                run([binary, "migrate"], env=env)
                run([binary, "migrate"], env=env)
                restart()
                self.assertEqual(sql("SELECT version FROM aegis_version"), "17")
                self.assertEqual(sql(query), history)
                self.assertEqual(sql("SELECT raised_ref IS NULL FROM r1_questions WHERE key='old'"), "t")
                self.assertEqual(sql("SELECT evidence_ref IS NULL FROM r1_question_events WHERE seq=1"), "t")
                report_path = os.environ.get("AEGIS_LEDGER_SCHEMA_REPORT")
                if report_path:
                    Path(report_path).write_text(json.dumps({
                        "status": "PASS", "test": "test_v16_labels_survive_failed_and_successful_upgrade",
                        "initial": before,
                        "failure_trigger": "The test pre-created question_events.evidence_ref to make migration 017's second ADD COLUMN fail after its first ADD COLUMN was attempted.",
                        "failed_migration": {"exit_code_nonzero": True, **after_failure},
                        "final": {"version": sql("SELECT version FROM aegis_version"),
                                  "rows_unchanged": sql(query) == history,
                                  "raised_ref_null": sql("SELECT raised_ref IS NULL FROM r1_questions WHERE key='old'"),
                                  "evidence_ref_null": sql("SELECT evidence_ref IS NULL FROM r1_question_events WHERE seq=1"),
                                  "raised_ref_column_count": sql("SELECT count(*) FROM information_schema.columns WHERE table_name='r1_questions' AND column_name='raised_ref'"),
                                  "evidence_ref_column_count": sql("SELECT count(*) FROM information_schema.columns WHERE table_name='r1_question_events' AND column_name='evidence_ref'")}
                    }, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

    def test_migration_creates_the_ledger_tables(self):
        with TemporaryDirectory(prefix="qledger-pg-", dir="/tmp") as pg:
            with TemporaryDirectory(prefix="qledger-app-", dir="/tmp") as app:
                with database(Path(pg)) as (dsn, sql, _):
                    binary, env, _, _ = install(Path(app), dsn, False)
                    with service(binary, env) as _url:
                        version = int(sql("SELECT version FROM aegis_version"))
                        self.assertEqual(version, 17, "the schema version did not advance")
                        for table in ("r1_questions", "r1_question_events"):
                            self.assertEqual(
                                sql(f"SELECT to_regclass('{table}') IS NOT NULL"), "t",
                                f"{table} was not created")
                        columns = sql(
                            "SELECT string_agg(column_name, ',' ORDER BY column_name) "
                            "FROM information_schema.columns WHERE table_name='r1_questions'")
                        for want in ("checks", "key", "lenses", "origin", "raised_by", "raised_ref", "run_id", "state"):
                            self.assertIn(want, columns.split(","), f"{want} is missing")
                        event_columns = sql(
                            "SELECT string_agg(column_name, ',' ORDER BY column_name) "
                            "FROM information_schema.columns WHERE table_name='r1_question_events'")
                        self.assertIn("run_id", event_columns.split(","), "events are not scoped to a run")
                        self.assertIn("evidence_ref", event_columns.split(","))
                        constraint = sql(
                            "SELECT string_agg(constraint_name, ',') FROM information_schema.table_constraints "
                            "WHERE table_name='r1_question_events'")
                        self.assertIn("r1_question_events_pkey", constraint, "the run-scoped sequence is not the key")
                        self.assertEqual(sql("SELECT to_regclass('fixed_research_action_schema') IS NOT NULL"), "t",
                                         "the extension schema was not installed")
                        self.assertEqual(int(sql("SELECT version FROM fixed_research_action_schema")), 4,
                                         "the extension schema did not reach v3")
                        definition = sql(
                            "SELECT pg_get_constraintdef(oid) FROM pg_constraint "
                            "WHERE conrelid='coreb_manifests'::regclass AND conname='coreb_manifest_contract_shape'")
                        for want in ("question-proposal", "question-check", "research-step"):
                            self.assertIn(want, definition, f"{want} is not an accepted result profile")


if __name__ == "__main__":
    unittest.main()
