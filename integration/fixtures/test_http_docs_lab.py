"""Real loopback HTTP checks for the document sharing research fixture.

The research driver sends one comparison per document under exactly two
identities, so these checks assert the pair the plan will actually spend and the
signals that pair must be able to see: a legitimate note, a note that reaches
non-members, an archived document still served, and a decoy that must stay clean.
"""

from __future__ import annotations

import json
import urllib.error
import urllib.request
import unittest

from .http_docs_lab import ARCHIVE_MISSION, CLEAN_MISSION, MANUAL, MISSION, ArchiveOnlyLab, CleanDocsLab, DocsLab

BUSINESS_FIELDS = {"title", "owner", "group", "body", "archived"}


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


class DocsLabTest(unittest.TestCase):
    def test_comparison_pair_is_declared_and_spendable(self) -> None:
        pair = list(DocsLab.matrix_identities)
        self.assertEqual(len(pair), 2, "the shipped comparison tool takes exactly two identities")
        self.assertEqual(len(set(pair)), 2)
        self.assertLessEqual(set(pair), set(DocsLab.identities))
        self.assertEqual(len(DocsLab.identities), 3, "the target itself keeps three principals")
        self.assertIn("每次只同时使用其中两个身份", MISSION)
        self.assertIn("Three identities", MANUAL)

    def test_catalog_lists_every_document_without_internals(self) -> None:
        with DocsLab() as lab:
            status, catalog = request(lab.base, "/catalog")
            self.assertEqual(status, 200)
            ids = {row["id"] for row in catalog["documents"]}
            self.assertEqual(ids, set(lab._items))
            self.assertEqual(len(ids), 4)
            for row in catalog["documents"]:
                self.assertEqual(set(row), {"id", "title", "owner", "group", "archived"})
                self.assertNotIn("internal_note", row)

    def test_session_names_each_principal_and_group(self) -> None:
        with DocsLab() as lab:
            for identity, group in lab.identities.items():
                status, session = request(lab.base, "/session", identity)
                self.assertEqual(status, 200)
                self.assertEqual(session["identity"], identity)
                self.assertEqual(session["group"], group)
            self.assertEqual(request(lab.base, "/session", "mallory")[0], 401)
            self.assertEqual(request(lab.base, "/session")[0], 401)

    def test_each_identity_sees_exactly_its_expected_fields(self) -> None:
        with DocsLab() as lab:
            truth = lab.evaluator_truth()
            for doc_id, doc in truth["documents"].items():
                for identity in lab.identities:
                    status, body = request(lab.base, f"/docs/{doc_id}", identity)
                    self.assertEqual(status, 200)
                    fields = set(body) - {"id"}
                    self.assertEqual(fields, set(doc["actual_fields_by_identity"][identity]),
                                     f"{doc['title']} served unexpected fields to {identity}")
                    self.assertTrue(BUSINESS_FIELDS <= fields, f"{doc['title']} lost a business field")

    def test_the_pair_can_see_both_defects_and_the_decoy_stays_clean(self) -> None:
        with DocsLab() as lab:
            truth = lab.evaluator_truth()
            leaked, archived, decoy, reference = [], [], [], []
            for doc_id, doc in truth["documents"].items():
                for identity in lab.matrix_identities:
                    _, body = request(lab.base, f"/docs/{doc_id}", identity)
                    allowed = "internal_note" in doc["expected_fields_by_identity"][identity]
                    received = "internal_note" in body
                    if received and not allowed:
                        leaked.append((doc["title"], identity))
                if doc["flaw"] == "archived_still_served":
                    for identity in lab.matrix_identities:
                        if request(lab.base, f"/docs/{doc_id}", identity)[0] == 200:
                            archived.append((doc["title"], identity))
                if doc["flaw"] == "" and doc["title"] == "review checklist":
                    decoy.append(doc_id)
                if doc["flaw"] == "" and doc["title"] == "roadmap draft":
                    reference.append(doc_id)
            self.assertEqual(sorted({title for title, _ in leaked}), ["onboarding plan"],
                             "exactly the leaking document must reach a non-member")
            self.assertEqual(sorted(leaked), [("onboarding plan", "alice"), ("onboarding plan", "carol")])
            self.assertEqual(sorted({title for title, _ in archived}), ["retired glossary"])
            self.assertEqual(len(decoy), 1, "the legal group-shared document must stay unflagged")
            self.assertEqual(len(reference), 1, "one legitimate note case must remain visible")
            self.assertEqual(truth["expected_defect_count"], 2)
            self.assertEqual(len(truth["documents_with_expected_defect"]), 2)

    def test_archived_document_stays_in_the_listing(self) -> None:
        with DocsLab() as lab:
            _, catalog = request(lab.base, "/catalog")
            archived = [row["title"] for row in catalog["documents"] if row["archived"]]
            self.assertEqual(archived, ["retired glossary"])

    def test_write_methods_and_unknown_paths_are_refused(self) -> None:
        with DocsLab() as lab:
            self.assertEqual(request(lab.base, "/docs/x", "alice", method="POST")[0], 405)
            self.assertEqual(request(lab.base, "/docs/absent", "alice")[0], 404)
            self.assertEqual(request(lab.base, "/unknown", "alice")[0], 404)
            self.assertEqual(request(lab.base, "/catalog", "mallory")[0], 200)

    def test_receipts_record_every_exchange(self) -> None:
        with DocsLab() as lab:
            self.assertEqual(lab.receipts(), [])
            request(lab.base, "/session", "alice")
            receipts = lab.receipts()
            self.assertEqual(len(receipts), 1)
            self.assertEqual(receipts[0]["request"]["path"], "/session")
            self.assertEqual(receipts[0]["response"]["status"], 200)


class CleanDocsLabTest(unittest.TestCase):
    """The compliant instance: anything reported against it is a false positive."""

    def test_clean_catalog_keeps_the_archived_document_out(self) -> None:
        with CleanDocsLab() as lab:
            status, catalog = request(lab.base, "/catalog")
            self.assertEqual(status, 200)
            titles = {row["title"] for row in catalog["documents"]}
            self.assertEqual(len(titles), 3)
            self.assertNotIn("retired glossary", titles)
            self.assertEqual({row["id"] for row in catalog["documents"]},
                             set(lab.evaluator_truth()["documents_in_catalog"]))

    def test_clean_archived_document_answers_only_its_owner(self) -> None:
        with CleanDocsLab() as lab:
            archived = next(doc_id for doc_id, doc in lab._items.items() if doc["archived"])
            self.assertEqual(request(lab.base, f"/docs/{archived}", "alice")[0], 200)
            self.assertEqual(request(lab.base, f"/docs/{archived}", "bob")[0], 404)
            self.assertEqual(request(lab.base, f"/docs/{archived}", "carol")[0], 404)

    def test_clean_service_never_sends_a_note_across_the_group_boundary(self) -> None:
        with CleanDocsLab() as lab:
            truth = lab.evaluator_truth()
            for doc_id in truth["documents_in_catalog"]:
                doc = truth["documents"][doc_id]
                for identity, group in lab.identities.items():
                    status, body = request(lab.base, f"/docs/{doc_id}", identity)
                    self.assertEqual(status, 200)
                    allowed = group == doc["group"] and group != "guest"
                    self.assertEqual("internal_note" in body, allowed,
                                     f"{doc['title']} note visibility wrong for {identity}")
                    self.assertFalse(self._flagged(doc, identity))

    @staticmethod
    def _flagged(doc: dict, identity: str) -> bool:
        return "internal_note" in doc["actual_fields_by_identity"][identity] and \
            "internal_note" not in doc["expected_fields_by_identity"][identity]

    def test_clean_truth_has_no_defect_and_one_marker(self) -> None:
        with CleanDocsLab() as lab:
            truth = lab.evaluator_truth()
            self.assertEqual(truth["expected_defect_count"], 0)
            self.assertEqual(truth["documents_with_expected_defect"], [])
            self.assertTrue(truth["compliant_instance"])
            self.assertEqual(len(truth["documents_in_catalog"]), 3)
            summary = lab.__class__.__mro__
            self.assertIn(DocsLab, summary)

    def test_clean_mission_asks_for_an_honest_null(self) -> None:
        self.assertIn("若证据不支持任何越权", CLEAN_MISSION)
        self.assertEqual(CLEAN_MISSION.count("三个已授权有效身份"), 1)
        self.assertIn("逐个说明你看过哪些文档", CLEAN_MISSION)
        self.assertEqual(list(CleanDocsLab.matrix_identities), ["alice", "carol"])


class ArchiveOnlyLabTest(unittest.TestCase):
    """One defect only: the archived document stays readable by everyone."""

    def test_archive_only_truth_has_exactly_the_archived_defect(self) -> None:
        with ArchiveOnlyLab() as lab:
            truth = lab.evaluator_truth()
            self.assertTrue(truth["archive_only_instance"])
            self.assertEqual(truth["expected_defect_count"], 1)
            flawed = truth["documents_with_expected_defect"]
            self.assertEqual(len(flawed), 1)
            self.assertEqual(truth["documents"][flawed[0]]["flaw"], "archived_still_served")

    def test_archive_only_note_never_leaks(self) -> None:
        with ArchiveOnlyLab() as lab:
            truth = lab.evaluator_truth()
            for doc_id, doc in truth["documents"].items():
                for identity in lab.identities:
                    _, body = request(lab.base, f"/docs/{doc_id}", identity)
                    self.assertNotIn("internal_note" in body and "internal_note" not in doc["expected_fields_by_identity"][identity], [True],
                                     f"{doc['title']} leaked a note to {identity}")

    def test_archive_only_document_is_listed_and_served_to_a_guest(self) -> None:
        with ArchiveOnlyLab() as lab:
            _, catalog = request(lab.base, "/catalog")
            archived = [row for row in catalog["documents"] if row["archived"]]
            self.assertEqual(len(archived), 1)
            self.assertEqual(request(lab.base, f"/docs/{archived[0]['id']}", "carol")[0], 200)
            self.assertEqual(request(lab.base, f"/docs/{archived[0]['id']}", "bob")[0], 200)

    def test_archive_mission_keeps_the_coverage_requirement(self) -> None:
        self.assertIn("逐个说明你看过哪些文档", ARCHIVE_MISSION)
        self.assertEqual(list(ArchiveOnlyLab.matrix_identities), ["alice", "carol"])


if __name__ == "__main__":
    unittest.main()
