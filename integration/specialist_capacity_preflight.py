"""Offline check of the two archived capacity refusals; no services or sends.

Reads immutable effective messages without reassembling, trimming or rewriting
them. Production CloudDeployment tests separately check admission/preparation.
"""
import argparse
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
ARCHIVE = ROOT / "docs/verification/codex-specialist/deepseek-role-evidence-001"


def check():
    rows = []
    for number, expected in ((6, 38380), (7, 33445)):
        path = ARCHIVE / "rounds" / f"round-{number:02d}.json"
        record = json.loads(path.read_text(encoding="utf-8"))
        receipt = record["invocation_receipt"]
        raw = receipt["effective_messages_utf8"].encode("utf-8")
        digest = hashlib.sha256(raw).hexdigest()
        assert digest == receipt["input_sha256"] == receipt["capacity"]["messages_sha256"]
        assert json.loads(raw) == receipt["effective_messages"]
        assert len(raw) == expected == receipt["capacity"]["input_bytes"]
        assert receipt["state"] == "input_rejected" and "provider_dispatch" not in receipt
        assert receipt["capacity"]["max_input_bytes"] == 32768
        assert 32768 < len(raw) <= 49152
        rows.append({"path": path.relative_to(ROOT).as_posix(), "invocation_id": receipt["id"],
                     "messages_sha256": digest, "bytes": len(raw),
                     "unchanged_32k_rejects": True, "explicit_48k_fits": True,
                     "headroom_48k": 49152 - len(raw), "messages_modified": False})
    peak_cny = 8 * ((49152 + 1024) * 2 + 2048 * 8) / 1_000_000
    assert peak_cny < 1
    return {"status": "PASS", "nature": "offline archived-message byte and identity check",
            "rows": rows, "planned_peak_cny": peak_cny, "model_calls": 0,
            "tool_executions": 0, "services_started": 0,
            "limitation": "Does not predict future model messages or demonstrate model quality."}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    result = check()
    args.out.parent.mkdir(parents=True, exist_ok=True)
    with args.out.open("x", encoding="utf-8") as output:
        output.write(json.dumps(result, indent=2) + "\n")
    print(json.dumps(result, indent=2))
