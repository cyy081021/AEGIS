import json
import unittest

from context_selection_openai_transport import send, worker_result


class ProviderTransportOutcomeTest(unittest.TestCase):
    def test_invalid_local_request_is_rejected_before_network(self):
        result = send("sk-proj-fixture", {"stream": True, "messages": []})
        self.assertEqual(result["outcome"], "input_rejected")
        self.assertIsNone(result["http"])

    def test_worker_failure_before_dispatch_marker_is_local_rejection(self):
        result = worker_result(b"", 1)
        self.assertEqual(result["outcome"], "input_rejected")

    def test_worker_failure_after_dispatch_marker_is_unknown(self):
        result = worker_result(b"AEGIS_EXTERNAL_DISPATCH\n", 1)
        self.assertEqual(result["outcome"], "transport_unknown")

    def test_receipt_after_dispatch_marker_is_preserved(self):
        receipt = {"outcome": "response_received", "http": 200, "response": {"id": "synthetic"}}
        result = worker_result(b"AEGIS_EXTERNAL_DISPATCH\n" + json.dumps(receipt).encode(), 0)
        self.assertEqual(result, receipt)


if __name__ == "__main__":
    unittest.main()
