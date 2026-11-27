"""Count sealed public complete-source requests locally. This command never dispatches."""
import argparse
from collections import defaultdict
from pathlib import Path
import json

from core_c3_packets import read, write
from core_c_final_holdout_collect import public_input
from core_c_final_holdout_freeze import usable
from document_feedback_flash_a import MODEL, TOKENIZER_PINS, load_tokenizer, sha

ROOT = Path(__file__).resolve().parents[1]
OLD = ROOT / "docs/verification/document-feedback/model-baseline-preflight.json"
SYSTEM_SHA = "3f9eb447026426a7870203a9f0ab3e6dea0c015d76c3d786ba528b89d236d445"
INPUT_LIMIT = 3648
ALLOWANCE = 512
OUTPUT_LIMIT = 384


def compact(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def preflight(public, counters, out):
    seal, documents, questions = public_input(public)
    encoder, tokenizer = load_tokenizer(counters)
    system = read(OLD)["cases"][0]["request"]["messages"][0]
    assert system["role"] == "system" and sha(system["content"].encode()) == SYSTEM_SHA
    families = defaultdict(list)
    for doc in documents:
        families[(doc["project"], doc["family"])].append(doc)
    rows = []
    for question in questions:
        sources = sorted((doc for doc in families[(question["project"], question["family"])]
                          if usable(question["scope"], doc)), key=lambda doc: doc["key"])
        assert sources, question["id"]
        messages = [system]
        for position, doc in enumerate(sources, 1):
            messages.append(dict(role="user", content=compact(dict(
                source_scope="current",
                citation_index=position,
                title=f'{doc["title"]} ({doc["edition"]})',
                content=doc["body"]))))
        messages.append(dict(role="user", content=question["query"]))
        request = dict(model=MODEL, messages=messages, max_tokens=OUTPUT_LIMIT, temperature=0,
                       stream=False, thinking={"type":"disabled"}, response_format={"type":"json_object"})
        template = encoder.encode_messages(messages, thinking_mode="chat")
        tokens = len(tokenizer.encode(template, add_special_tokens=False).ids)
        rows.append(dict(id=question["id"], sources=[doc["key"] for doc in sources],
                         request_sha256=sha(compact(request).encode()), template_sha256=sha(template.encode()),
                         input_tokens=tokens, input_tokens_with_allowance=tokens+ALLOWANCE))
    assert len(rows) == seal["questions"] == 120
    max_input = max(row["input_tokens_with_allowance"] for row in rows)
    assert 0 < max_input <= INPUT_LIMIT
    write(out, dict(public_seal=seal, system_content_sha256=SYSTEM_SHA, counting_assets=TOKENIZER_PINS,
                    counting="local pinned assets; provider receipt unavailable",
                    calls_planned=len(rows), calls_dispatched=0, spent_usd="0.00",
                    max_local_count_with_allowance=max_input,
                    input_token_sum=sum(row["input_tokens"] for row in rows),
                    input_token_sum_with_allowance=sum(row["input_tokens_with_allowance"] for row in rows),
                    output_token_limit_per_call=OUTPUT_LIMIT, per_question=rows))
    print(f"Counted {len(rows)} local requests. Maximum input with allowance: {max_input}. No dispatch.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--public", type=Path, required=True)
    parser.add_argument("--tokenizer-dir", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    preflight(args.public, args.tokenizer_dir, args.out)
