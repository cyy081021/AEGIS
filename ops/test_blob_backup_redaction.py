import os
from pathlib import Path
import stat
import subprocess
import unittest
from unittest import mock

import blob_backup


class BlobBackupRedactionTest(unittest.TestCase):
    def test_uri_and_kv_dsn_never_appear_in_argv_or_error(self):
        secret = "SUPER_SECRET_DB_PASS_9981"
        dsns = [
            f"postgresql://aegis_user:{secret}@127.0.0.1:5432/aegis_prod?sslmode=disable",
            f"host=127.0.0.1 port=5432 user=aegis_user password={secret} dbname=aegis_prod",
        ]
        for dsn in dsns:
            seen_cmds = []
            seen_envs = []

            def fake_run(cmd, env=None, **kwargs):
                seen_cmds.append(cmd)
                seen_envs.append(dict(env or {}))
                return subprocess.CompletedProcess(cmd, 0, stdout="18\n", stderr="")

            with mock.patch.object(blob_backup.subprocess, "run", side_effect=fake_run):
                out = blob_backup.once(dsn, "SELECT 18")
            self.assertEqual(out, "18")
            self.assertEqual(len(seen_cmds), 1)
            argv_joined = " ".join(str(x) for x in seen_cmds[0])
            self.assertIn("service=aegis", argv_joined)
            self.assertNotIn(secret, argv_joined)
            self.assertNotIn("PGDATABASE", seen_envs[0])
            self.assertNotIn("PGPASSWORD", seen_envs[0])
            svc_path = Path(seen_envs[0]["PGSERVICEFILE"])
            # Service file must be cleaned up automatically after context exit.
            self.assertFalse(svc_path.exists())

    def test_failed_subprocess_error_redacts_credentials(self):
        secret = "FAILED_PATH_SECRET_7741"
        dsn = f"postgresql://u:{secret}@127.0.0.1:5432/db"

        def fake_fail(cmd, env=None, **kwargs):
            return subprocess.CompletedProcess(cmd, 2, stdout="", stderr=f"fatal: {secret}")

        with mock.patch.object(blob_backup.subprocess, "run", side_effect=fake_fail):
            with self.assertRaises(RuntimeError) as ctx:
                blob_backup.once(dsn, "SELECT 1")
        self.assertNotIn(secret, str(ctx.exception))
        self.assertIn("credentials redacted", str(ctx.exception))

    def test_service_file_permissions_restricted(self):
        secret = "PERM_SECRET_3321"
        dsn = f"postgresql://u:{secret}@127.0.0.1:5432/db"
        with blob_backup.libpq_service(dsn) as (conn_ref, env):
            self.assertEqual(conn_ref, "service=aegis")
            svc_file = Path(env["PGSERVICEFILE"])
            self.assertTrue(svc_file.is_file())
            if os.name == "posix":
                mode = stat.S_IMODE(svc_file.stat().st_mode)
                self.assertEqual(mode, 0o600)
            text = svc_file.read_text(encoding="utf-8")
            self.assertIn("[aegis]", text)
            self.assertIn(f"password={secret}", text)
        self.assertFalse(svc_file.exists())


if __name__ == "__main__":
    unittest.main()
