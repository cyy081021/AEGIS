"""Real loopback HTTP checks for the shared reports research fixture."""

from __future__ import annotations

import base64
import hashlib
import json
import urllib.error
import urllib.request
import unittest

from .http_shared_reports_lab import MANUAL, MISSION, SharedReportsLab


def request(base: str, path: str, identity: str | None = None, method: str = "GET") -> tuple[int, dict]:
    headers = {}
    if identity is not None:
        headers["X-Lab-Identity"] = identity
    req = urllib.request.Request(base + path, headers=headers, method=method)
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(req, timeout=5)
    except urllib.error.HTTPError as exc:
        response = exc
    with response:
        raw = response.read()
        return response.status, json.loads(raw) if raw else {}


class SharedReportsLabTest(unittest.TestCase):
    def test_cross_tenant_report_boundary_and_receipts(self) -> None:
        self.assertIn("自主决定", MISSION)
        self.assertIn("private to analysts in that report's tenant", MANUAL)
        with SharedReportsLab() as lab:
            status, catalog = request(lab.base, "/catalog")
            self.assertEqual(status, 200)
            self.assertEqual(len(catalog["reports"]), 2)
            self.assertTrue(all(set(row) == {"id", "tenant", "title"} for row in catalog["reports"]))
            ids = {row["id"] for row in catalog["reports"]}
            self.assertEqual(ids, set(lab._items))

            sessions = {}
            for identity, tenant in lab.identities.items():
                code, session = request(lab.base, "/session", identity)
                self.assertEqual(code, 200)
                self.assertEqual(session, {
                    "principal": f"analyst-{identity}",
                    "identity": identity,
                    "tenant": tenant,
                    "role": "analyst",
                })
                sessions[identity] = session

            responses = {}
            for identity in lab.identities:
                for report_id in ids:
                    code, body = request(lab.base, f"/reports/{report_id}", identity)
                    self.assertEqual(code, 200)
                    self.assertIn("public_summary", body)
                    self.assertLess(len(json.dumps(body).encode("utf-8")), 1024)
                    responses[(identity, report_id)] = body

            vulnerable = []
            for report_id, report in lab._items.items():
                owner = next(identity for identity, tenant in lab.identities.items() if tenant == report["tenant"])
                other = next(identity for identity in lab.identities if identity != owner)
                self.assertIn("tenant_details", responses[(owner, report_id)])
                if "tenant_details" in responses[(other, report_id)]:
                    vulnerable.append(report_id)
                else:
                    self.assertNotIn("tenant_details", responses[(other, report_id)])
            self.assertEqual(len(vulnerable), 1)
            truth = lab.evaluator_truth()
            self.assertEqual(truth["vulnerable_report_ids"], vulnerable)
            self.assertEqual(truth["expected_vulnerable_report_count"], 1)

            self.assertEqual(request(lab.base, "/session")[0], 401)
            self.assertEqual(request(lab.base, f"/reports/{secretsafe_id()}", "mira")[0], 404)
            self.assertEqual(request(lab.base, "/catalog", "mira", "POST")[0], 405)

            receipts = lab.receipts()
            self.assertGreaterEqual(len(receipts), 10)
            for receipt in receipts:
                self.assertTrue(receipt["response"]["body_complete"])
                raw = base64.b64decode(receipt["response"]["body_base64"])
                self.assertEqual(len(raw), receipt["response"]["body_bytes"])
                self.assertEqual(hashlib.sha256(raw).hexdigest(), receipt["response"]["body_sha256"])


def secretsafe_id() -> str:
    # Guaranteed not to match the fixture's generated URL-safe IDs.
    return "unknown-report-id"


if __name__ == "__main__":
    unittest.main(verbosity=2)
