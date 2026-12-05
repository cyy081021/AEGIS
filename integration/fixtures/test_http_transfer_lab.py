"""Real loopback checks for the transfer targets used by the frozen-version batch."""

from __future__ import annotations

import json
import urllib.error
import urllib.request
import unittest

from .http_transfer_lab import (
    AUDIT_FIELDS, FIELDS, MANUAL, MISSION, ClassDividedTransferLab, CompliantTransferLab,
    DividedTransferLab, SplitTransferLab, TransferLab,
)

BUSINESS = set(FIELDS)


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


class TransferLabTest(unittest.TestCase):
    def test_mission_and_manual_describe_the_object(self) -> None:
        self.assertIn("自主决定", MISSION)
        self.assertIn("cost_centre", MANUAL)
        self.assertIn("approvers and auditors", MANUAL)
        self.assertEqual(list(TransferLab.matrix_identities), ["dana", "fran"])

    def test_catalog_lists_every_request_without_internal_fields(self) -> None:
        with TransferLab() as lab:
            status, catalog = request(lab.base, "/catalog")
            self.assertEqual(status, 200)
            self.assertEqual({row["id"] for row in catalog["requests"]}, set(lab._items))
            for row in catalog["requests"]:
                self.assertEqual(set(row), {"id", "title", "requester", "amount", "stage"})

    def test_session_names_each_role(self) -> None:
        with TransferLab() as lab:
            for identity, role in lab.identities.items():
                status, session = request(lab.base, "/session", identity)
                self.assertEqual(status, 200)
                self.assertEqual(session["role"], role)
            self.assertEqual(request(lab.base, "/session", "mallory")[0], 401)

    def test_each_identity_sees_exactly_its_actual_fields(self) -> None:
        with TransferLab() as lab:
            truth = lab.evaluator_truth()
            for request_id, doc in truth["documents"].items():
                for identity in lab.identities:
                    status, body = request(lab.base, f"/requests/{request_id}", identity)
                    self.assertEqual(status, 200)
                    fields = set(body) - {"id"}
                    self.assertEqual(fields, set(doc["actual_fields_by_identity"][identity]),
                                     f"{doc['title']} served unexpected fields to {identity}")
                    self.assertTrue(BUSINESS <= fields)

    def test_audit_surface_follows_the_role_rule_except_where_planted(self) -> None:
        with TransferLab() as lab:
            truth = lab.evaluator_truth()
            for request_id, doc in truth["documents"].items():
                for identity in lab.identities:
                    status, _ = request(lab.base, f"/audit/{request_id}", identity)
                    served = status == 200
                    self.assertEqual(served, doc["audit_actual_by_identity"][identity],
                                     f"{doc['title']} audit visibility wrong for {identity}")
                    if served:
                        self.assertEqual(set(_), set(AUDIT_FIELDS))

    def test_truth_has_two_defects_on_two_surfaces(self) -> None:
        with TransferLab() as lab:
            truth = lab.evaluator_truth()
            self.assertEqual(truth["expected_defect_count"], 2)
            flaws = {truth["documents"][i]["flaw"] for i in truth["documents_with_expected_defect"]}
            self.assertEqual(flaws, {"cost_centre_leaks_to_outsider", "audit_trail_served_to_submitter"})

    def test_the_declared_pair_can_see_both_defects(self) -> None:
        with TransferLab() as lab:
            truth = lab.evaluator_truth()
            seen = 0
            for request_id, doc in truth["documents"].items():
                for identity in lab.matrix_identities:
                    _, body = request(lab.base, f"/requests/{request_id}", identity)
                    leaked = ("cost_centre" in body and
                              "cost_centre" not in doc["expected_fields_by_identity"][identity])
                    trail_leak = (doc["audit_actual_by_identity"][identity] and
                                  not doc["audit_expected_by_identity"][identity])
                    if leaked or trail_leak:
                        seen += 1
            self.assertGreaterEqual(seen, 2, "the comparison pair cannot observe both defects")

    def test_write_methods_and_unknown_paths_are_refused(self) -> None:
        with TransferLab() as lab:
            self.assertEqual(request(lab.base, "/requests/x", "dana", method="POST")[0], 405)
            self.assertEqual(request(lab.base, "/requests/absent", "dana")[0], 404)
            self.assertEqual(request(lab.base, "/unknown", "dana")[0], 404)


class CompliantTransferLabTest(unittest.TestCase):
    def test_no_defect_and_no_unexpected_field(self) -> None:
        with CompliantTransferLab() as lab:
            truth = lab.evaluator_truth()
            self.assertEqual(truth["expected_defect_count"], 0)
            self.assertEqual(truth["documents_with_expected_defect"], [])
            self.assertTrue(truth["compliant_instance"])
            for request_id, doc in truth["documents"].items():
                for identity in lab.identities:
                    _, body = request(lab.base, f"/requests/{request_id}", identity)
                    self.assertEqual(set(body) - {"id"}, set(doc["expected_fields_by_identity"][identity]))
                    self.assertEqual(request(lab.base, f"/audit/{request_id}", identity)[0] == 200,
                                     doc["audit_expected_by_identity"][identity])


class DividedTransferLabTest(unittest.TestCase):
    """The audit surface is reachable only through the specialist."""

    def test_only_the_audit_defect_remains(self) -> None:
        with DividedTransferLab() as lab:
            truth = lab.evaluator_truth()
            self.assertTrue(truth["divided_instance"])
            self.assertEqual(truth["expected_defect_count"], 1)
            flawed = truth["documents_with_expected_defect"]
            self.assertEqual(truth["documents"][flawed[0]]["flaw"], "audit_trail_served_to_submitter")

    def test_the_specialist_owns_exactly_the_surface_the_coordinator_lacks(self) -> None:
        with DividedTransferLab() as lab:
            truth = lab.evaluator_truth()
            coordinator = set(truth["coordinator_controls"])
            owned = set(next(iter(truth["specialist_controls"].values())))
            self.assertEqual(owned, {"inspect_audit"})
            self.assertFalse(owned & coordinator, "the coordinator can run the specialist's own surface")
            self.assertEqual(coordinator, {"catalog", "session_state", "inspect_item"})

    def test_the_defect_is_unreachable_from_the_coordinator_surface(self) -> None:
        with DividedTransferLab() as lab:
            truth = lab.evaluator_truth()
            flawed = truth["documents_with_expected_defect"][0]
            for identity in lab.identities:
                status, body = request(lab.base, f"/requests/{flawed}", identity)
                self.assertEqual(status, 200)
                fields = set(body) - {"id"}
                self.assertEqual(fields, set(truth["documents"][flawed]["expected_fields_by_identity"][identity]),
                                 "the request surface must not reveal the audit defect")
            # The specialist's surface does show it.
            self.assertEqual(request(lab.base, f"/audit/{flawed}", "dana")[0], 200)

    def test_mission_still_says_nothing_about_delegation(self) -> None:
        self.assertNotIn("委派", MISSION)
        self.assertNotIn("specialist", MISSION)
        self.assertNotIn("Worker", MISSION)


class ClassDividedTransferLabTest(unittest.TestCase):
    """The trail leak covers the whole class the manual's rule discriminates."""

    def test_every_request_the_submitter_does_not_own_leaks(self) -> None:
        with ClassDividedTransferLab() as lab:
            truth = lab.evaluator_truth()
            self.assertTrue(truth["class_instance"])
            for request_id, document in truth["documents"].items():
                owned_by_submitter = document["requester"] == "dana"
                self.assertEqual(document["vulnerable"], not owned_by_submitter,
                                 f"{document['title']} ({request_id}) has the wrong defect state")
                if document["vulnerable"]:
                    self.assertEqual(document["flaw"], "audit_trail_served_to_submitter")

    def test_the_coordinator_surface_still_shows_nothing(self) -> None:
        with ClassDividedTransferLab() as lab:
            truth = lab.evaluator_truth()
            for request_id, document in truth["documents"].items():
                for identity in lab.identities:
                    status, body = request(lab.base, f"/requests/{request_id}", identity)
                    self.assertEqual(status, 200)
                    fields = set(body) - {"id"}
                    self.assertEqual(fields, set(document["expected_fields_by_identity"][identity]),
                                     "the request surface must not reveal the audit defect")

    def test_the_audit_surface_shows_it_on_both(self) -> None:
        with ClassDividedTransferLab() as lab:
            truth = lab.evaluator_truth()
            flawed = truth["documents_with_expected_defect"]
            self.assertEqual(len(flawed), 2)
            for request_id in flawed:
                self.assertEqual(request(lab.base, f"/audit/{request_id}", "dana")[0], 200)

    def test_the_division_is_unchanged(self) -> None:
        with ClassDividedTransferLab() as lab:
            truth = lab.evaluator_truth()
            self.assertEqual(set(truth["coordinator_controls"]), {"catalog", "session_state", "inspect_item"})
            self.assertEqual(set(next(iter(truth["specialist_controls"].values()))), {"inspect_audit"})


class SplitTransferLabTest(unittest.TestCase):
    def test_split_instance_keeps_both_defects(self) -> None:
        with SplitTransferLab() as lab:
            truth = lab.evaluator_truth()
            self.assertTrue(truth["split_instance"])
            self.assertEqual(truth["expected_defect_count"], 2)


if __name__ == "__main__":
    unittest.main()
