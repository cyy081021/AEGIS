#!/usr/bin/env python3
"""Measure same-checkpoint A04/A05 inputs with the pinned local tokenizer."""
import argparse
from collections import defaultdict
import hashlib
import json
import os
from pathlib import Path
import struct
import subprocess
import tempfile

from agent_local_model import local_server
from context_capacity_a04 import raw_member, raw_values, sha, size
from core_c1_tokenizer import tokenized, write_contract

ROOT = Path(__file__).resolve().parents[1]
A04 = ROOT / "docs/verification/context-experiment-a04"
CASES = ("export-capacity-8192", "export-native-final", "counter-formal",
         "counter-followup", "counter-followup-variant")


def outer_bytes(raw):
    return size(json.dumps(raw, ensure_ascii=False)[1:-1])


def field_census(value):
    """Count raw occurrences and bytes after escaping the state as a message."""
    totals = defaultdict(lambda: [0, 0])

    def visit(raw, path=""):
        if raw.startswith("{"):
            for key in json.loads(raw):
                field = f"{path}.{key}" if path else key
                member = raw_member(raw, key)
                row = totals[field]
                row[0] += 1
                row[1] += outer_bytes(json.dumps(key) + ":" + member)
                visit(member, field)
        elif raw.startswith("["):
            for _, entry in raw_values(raw, 1, "]"):
                visit(entry, path + "[]")

    visit(value)
    return dict(totals)


def count(endpoint, messages):
    prompt, tokens = tokenized(endpoint, messages)
    return {"tokens": len(tokens), "rendered_sha256": sha(prompt),
            "token_ids_sha256": hashlib.sha256(b"".join(struct.pack(">I", token) for token in tokens)).hexdigest()}


def audit(endpoint, out, replay, contract):
    results, census, capture = [], None, []
    for key in CASES:
        archived = A04 / f"{key}.json"
        old = json.loads(archived.read_bytes())["invocation_ledgers"]
        new = list(raw_values((replay / archived.name).read_text(encoding="utf-8"), 1, "]"))
        for index, (ledger, (messages, exact_new)) in enumerate(zip(old, new, strict=True), 1):
            exact_old = ledger["effective_messages_utf8"]
            old_messages = json.loads(exact_old)
            pos = len(messages) - len(ledger["source_refs"]) - 2
            assert old_messages[:pos] == messages[:pos] and old_messages[pos + 1:] == messages[pos + 1:]
            assert sha(exact_old) == ledger["input_sha256"]
            archived_count, compact_count = count(endpoint, old_messages), count(endpoint, messages)
            old_report = ledger["capacity"]
            assert archived_count["tokens"] == old_report["input_tokens"]
            assert archived_count["rendered_sha256"] == old_report["rendered_sha256"]
            assert archived_count["token_ids_sha256"] == old_report["token_ids_sha256"]
            assert contract["model_sha256"] == old_report["model_sha256"]
            assert contract["template_sha256"] == old_report["template_sha256"]
            old_part = list(raw_values(exact_old, 1, "]"))[pos][1]
            new_part = list(raw_values(exact_new, 1, "]"))[pos][1]
            assert size(exact_old) - size(exact_new) == size(old_part) - size(new_part)
            old_state, new_state = old_messages[pos]["content"], messages[pos]["content"]
            row = {"archive": archived.name, "archive_sha256": hashlib.sha256(archived.read_bytes()).hexdigest(),
                   "round": index, "a04": archived_count, "a05": compact_count,
                   "a04_state_message_bytes": size(old_part), "a05_state_message_bytes": size(new_part),
                   "a04_full_messages_bytes": size(exact_old), "a05_full_messages_bytes": size(exact_new),
                   "a04_input_sha256": ledger["input_sha256"], "a05_input_sha256": sha(exact_new),
                   "retained_current_sources": len(ledger["source_refs"]),
                   "state_sha256": json.loads(new_state)["state_sha256"]}
            results.append(row)
            if key == "export-capacity-8192" and index == 3:
                assert size(old_part) == 10145 and archived_count["tokens"] == 7994
                assert old_report["available_input_tokens"] == 7428
                census = {"whole_a04_state_message_bytes": size(old_part),
                          "body_a04_bytes": size(old_state), "body_a05_bytes": size(new_state),
                          "a04": field_census(old_state), "a05": field_census(new_state)}
            if index == len(old) or key in ("export-native-final", "counter-followup", "counter-followup-variant"):
                capture.append({"archive": key, "round": index, "a05_effective_messages_utf8": exact_new,
                                "a05_input_sha256": sha(exact_new)})
    assert census
    def save(name, value):
        (out / name).write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8", newline="\n")
    save("sealed-capacity-pairs.json", {"mode": "sealed messages, native template/tokenizer, zero generations",
                                      "context_window": 8192, "input_limit": 7428, "pairs": results})
    save("field-census.json", census)
    save("sealed-compact-inputs.json", capture)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("server", type=Path)
    parser.add_argument("model", type=Path)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="aegis-a05-replay-") as directory:
        temp = Path(directory)
        subprocess.run(["go", "test", "-count=1", "-run", "^TestCompactSealedResearchContext$", "./internal/contextmanager"],
                       cwd=ROOT, env={**os.environ, "AEGIS_A05_REPLAY_DIR": directory}, check=True)
        with local_server(args.server.resolve(), args.model.resolve(), 8192) as endpoint:
            config = write_contract(temp / "capacity.json", endpoint, args.server, args.model,
                                    reserve=700, margin=64, context_window=8192)
            audit(endpoint, args.out, temp, json.loads(config.read_bytes()))
