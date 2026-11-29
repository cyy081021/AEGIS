"""P08: compare actual HTTP observations with the persisted signed T1 receipt."""
import argparse
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database, run
from b12_aud016_pair import OLD, build, fixture_env, ledger, old_serve_must_reject, receiver
from b12_authorization import KEY
from b12_reference_baseline import frozen_inputs, save, setup_reference
from b12_signed_dispatch import create, pin_snapshot, prepare_manifests, set_grant, wait_for
from core_c1_joint import pin
from core_c1_tokenizer import sha
from core_r1_faults import Service
from http_fixture import Client, must
from migration_v4 import blob_backup
from research_acceptance import environment


LIMIT = 65536
CASES = {
    "legal": ("succeeded", 200, "complete"),
    "schema": ("invalid_output", 200, "complete"),
    "json_error": ("provider_error", 503, "complete"),
    "unread": ("provider_error", 503, "not_read"),
    "empty": ("invalid_output", 200, "complete"),
    "truncated": ("provider_error", 200, "transport_incomplete"),
    "limit": ("invalid_output", 200, "receive_limit"),
    "unknown": ("unknown", None, None),
}


def response_for(messages, valid):
    label = next(name for name in CASES if any(f"Receipt fixture: {name}." in m["content"] for m in messages))
    status = CASES[label][1]
    body = {"schema": b"{}", "unread": b"response text not read", "empty": b"", "truncated": b"partial response",
            "limit": b"X" * (LIMIT + 32), "unknown": b""}.get(label, valid)
    return status, "text/plain" if label == "unread" else "application/json", body, len(body) + (20 if label == "truncated" else 0)


def verify_case(api, query, project, manifests, snapshot, question, calls, label):
    expected_state, status, body_status = CASES[label]
    before = len(calls)
    inv = create(api, project, manifests, "signed", snapshot, f"p08-{label}", f"Receipt fixture: {label}. {question}")["invocation_id"]
    private = wait_for(api, project, inv)
    entry = ledger(query, inv)
    assert private["state"] == expected_state and len(calls) == before + 1, (private, entry)
    event = calls[-1]
    assert event["invocation_id"] == str(inv) and event["status"] == status
    assert event["request_sha256"] == entry["invocation"]["wire_request_sha256"]
    if status is None:
        assert entry["receipt"] is None and entry["publication"] is None and not entry["assistant"]
    else:
        receipt = entry["receipt"]
        observed = receipt["signed_http"]
        assert receipt["signed_request_sha256"] == event["request_sha256"]
        assert observed["http_status"] == status and observed["body_status"] == body_status
        if body_status == "not_read":
            assert receipt["sha256"] is None and receipt["signed_body_bytes"] == observed["bytes_seen"] == 0
            assert "body_sha256" not in observed and entry["invocation"]["raw_result"] is None
        else:
            sent = event["response_utf8"].encode()
            captured = sent[:LIMIT]
            assert observed["bytes_seen"] == min(len(sent), LIMIT+1)
            assert receipt["signed_body_bytes"] == observed["body_bytes"] == len(captured)
            assert observed["body_sha256"] == sha(captured) == receipt["sha256"].removeprefix("\\x")
            assert bytes.fromhex(entry["invocation"]["raw_result"].removeprefix("\\x")) == captured
        assert entry["publication"]["decision"] == ("published" if label == "legal" else "not_published")
        assert bool(entry["assistant"]) == (label == "legal")
    return dict(case=label, ledger=entry, private=private, request=event)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--candidate-commit", required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    commit = run(["git", "rev-parse", f"{args.candidate_commit}^{{commit}}"], cwd=ROOT).stdout.strip()
    args.out.mkdir(parents=True, exist_ok=False)
    protocol, source = frozen_inputs()
    with TemporaryDirectory(prefix="aegis-aud017-receipts-", dir="/tmp") as folder:
        root = Path(folder)
        old, new = build(root, OLD), build(root, commit)
        save(args.out, "builds", dict(old_source=OLD, old_sha256=blob_backup.digest(old),
                                     candidate_source=commit, candidate_sha256=blob_backup.digest(new)))
        with database(root) as (dsn, query, _), receiver(root, response_for) as (endpoint, capacity, calls, release):
            _, env, tokens = environment(root, dsn, new)
            env = dict(fixture_env(env, root / "blobs", endpoint, capacity), AEGIS_BLOB_MAX_BYTES=str(LIMIT))
            old_serve_must_reject(old, env, 14, args.out, "before-t1")
            assert not calls
            app = Service(new, env)
            try:
                api = Client(app.start(), tokens)
                project, aid, rid, statement = setup_reference(api, root, source)
                save(args.out, "signed-release", dict(statement=statement, reference=source.decode(),
                     public=must(api, "owner", "GET", f"{project}/skill-releases/{rid}")))
                manifests = prepare_manifests(api, project)
                for key in (manifests["signed"]["effective"]["capability"], "model.invoke@1", KEY):
                    set_grant(api, project, key, True)
                ref = pin("artifact", aid, "reference", source)
                ref["signed_reference"] = dict(contract_version=1, release_id=str(rid), version=statement["version"], revision=1)
                snapshot = pin_snapshot(api, project, ref)
                release.set()
                for label in CASES:
                    save(args.out, label, verify_case(api, query, project, manifests, snapshot, protocol["question"], calls, label))
            finally:
                app.kill()
                save(args.out, "all-http", calls)
    print("PASS P08 eight deterministic HTTP cases; actual status, byte prefixes and publication recorded")


if __name__ == "__main__":
    main()
