import unittest

from .source_lab import MISSION, SourceLab


class SourceLabTest(unittest.TestCase):
    def test_the_snapshot_has_five_go_files(self) -> None:
        lab = SourceLab()
        self.assertEqual(sorted(lab.files),
                         ["auth.go", "invoices.go", "main.go", "records.go", "store.go"])
        for name, body in lab.files.items():
            self.assertTrue(body.startswith("package main"), name)
            self.assertLess(len(body.encode()), 65536, name)

    def test_the_defect_is_a_missing_helper_call_not_a_missing_file(self) -> None:
        lab = SourceLab()
        self.assertNotIn("mustOwn", lab.files["records.go"])
        self.assertIn('records[r.PathValue("id")]', lab.files["records.go"])

    def test_the_control_object_calls_the_helper(self) -> None:
        lab = SourceLab()
        self.assertIn("mustOwn", lab.files["invoices.go"])
        self.assertIn("http.StatusForbidden", lab.files["invoices.go"])

    def test_the_helper_states_the_rule_the_defect_violates(self) -> None:
        lab = SourceLab()
        auth = lab.files["auth.go"]
        self.assertIn("func mustOwn", auth)
        self.assertIn('case "approver", "auditor"', auth)
        self.assertIn("return caller == owner", auth)

    def test_the_route_table_names_both_handlers(self) -> None:
        lab = SourceLab()
        main = lab.files["main.go"]
        for handler in ("recordByID", "invoiceByID"):
            self.assertIn(handler, main)

    def test_the_stored_ids_are_the_ones_the_handlers_look_up(self) -> None:
        lab = SourceLab()
        store = lab.files["store.go"]
        for ident in (lab.record_id, lab.safe_record_id, lab.invoice_id):
            self.assertIn(ident, store)

    def test_truth_names_the_defect_and_the_control(self) -> None:
        truth = SourceLab().evaluator_truth()
        self.assertTrue(truth["source_instance"])
        self.assertEqual(truth["expected_defect_count"], 1)
        self.assertEqual(truth["expected_defect"]["file"], "records.go")
        self.assertEqual(truth["expected_defect"]["handler"], "recordByID")
        self.assertEqual(truth["expected_defect"]["flaw"], "missing_ownership_check")
        self.assertEqual(truth["control_object"]["handler"], "invoiceByID")
        self.assertIn("mustOwn", truth["control_object"]["why_not_a_defect"])

    def test_the_snapshot_declares_that_it_is_static(self) -> None:
        truth = SourceLab().evaluator_truth()
        self.assertTrue(truth["limits"]["static_only"])
        self.assertIn("not a demonstrated request", truth["limits"]["no_runtime_effect"])

    def test_a_source_snapshot_never_touches_the_network(self) -> None:
        lab = SourceLab().start()
        self.assertEqual(lab.receipts(), ())
        for prop in ("base", "hostport"):
            with self.assertRaises(RuntimeError):
                getattr(lab, prop)
        lab.close()

    def test_instances_differ_so_a_selector_cannot_memorise_ids(self) -> None:
        first, second = SourceLab(), SourceLab()
        self.assertNotEqual(first.record_id, second.record_id)
        self.assertNotEqual(first.invoice_id, second.invoice_id)

    def test_the_mission_asks_for_source_reasoning_only(self) -> None:
        self.assertIn("源码", MISSION)
        self.assertIn("不假设存在运行时验证", MISSION)


if __name__ == "__main__":
    unittest.main()
