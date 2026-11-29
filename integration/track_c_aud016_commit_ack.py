"""Drop a real PostgreSQL COMMIT acknowledgement on the loopback test wire."""

import argparse
from contextlib import contextmanager, suppress
from pathlib import Path
import socket
from socketserver import BaseRequestHandler, ThreadingTCPServer
import struct
from tempfile import TemporaryDirectory
from threading import Event, Lock, Thread

from acceptance import database, run
from b12_aud016_pair import OLD, build, fixture_env, ledger, old_serve_must_reject, receiver
from b12_reference_baseline import frozen_inputs, save
from b12_signed_dispatch import wait_for
from core_c1_tokenizer import sha
from core_r1_faults import Service
from http_fixture import Client
from research_acceptance import environment
from track_c_aud016_faults import assert_views, start_signed


def receive_exact(sock, size):
    body = bytearray()
    while len(body) < size:
        part = sock.recv(size-len(body))
        if not part:
            raise EOFError
        body.extend(part)
    return bytes(body)


def frame(sock):
    header = receive_exact(sock, 5)
    length = struct.unpack("!I", header[1:])[0]
    return header, receive_exact(sock, length-4)


@contextmanager
def isolated_pg_ack_gate(directory):
    # Both legs remain inside the disposable fixture. No production credentials,
    # SQL contents or packet capture leave the loopback test server.
    target = {"action": b"", "observed": None}
    connect_lock = Lock()
    dropped = Event()

    class Proxy(BaseRequestHandler):
        def handle(self):
            frontend = self.request
            matched = None
            with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as postgres:
                postgres.connect(str(directory / ".s.PGSQL.5432"))

                def close_both():
                    for stream in (frontend, postgres):
                        with suppress(OSError):
                            stream.shutdown(socket.SHUT_RDWR)

                def to_postgres():
                    nonlocal matched
                    try:
                        header = receive_exact(frontend, 4)
                        postgres.sendall(header + receive_exact(frontend, struct.unpack("!I", header)[0]-4))
                        while True:
                            header, body = frame(frontend)
                            with connect_lock:
                                action = target["action"]
                            if header[:1] == b"B" and action and action in body:
                                matched = action
                            postgres.sendall(header + body)
                    except (EOFError, OSError):
                        close_both()

                upstream = Thread(target=to_postgres, daemon=True)
                upstream.start()
                try:
                    while True:
                        header, body = frame(postgres)
                        with connect_lock:
                            if matched and matched == target["action"] and header[:1] == b"C" and body == b"COMMIT\0":
                                target["action"] = b""
                                target["observed"] = {"action": matched.decode(), "postgres_frame": (header+body).hex(),
                                                      "command_complete_forwarded": False}
                                dropped.set()
                                break
                        frontend.sendall(header + body)
                except (EOFError, OSError):
                    pass
                finally:
                    close_both()
                    upstream.join(timeout=2)

    class Relay(ThreadingTCPServer):
        daemon_threads = True

    with Relay(("127.0.0.1", 0), Proxy) as relay:
        thread = Thread(target=relay.serve_forever, daemon=True)
        thread.start()
        try:
            yield relay.server_address[1], target, dropped
        finally:
            relay.shutdown()
            thread.join(timeout=2)


def exercise(app, api, sql, root, source, question, calls, reply, tokens, output, action_state, action, boundary):
    port, target, dropped = action_state
    assert port > 0
    p, _, inv, conv, before, _, _ = start_signed(api, root, source, question, calls, reply, "ack-"+boundary)
    dropped.clear()
    target.update(action=action.encode(), observed=None)
    reply.set()
    assert dropped.wait(15), f"PostgreSQL acknowledgement for {action} was not observed"
    committed = ledger(sql, inv)
    assert committed["receipt"] is not None and len(calls) == before + 1
    assert committed["invocation"]["state"] == ("running" if boundary == "t1" else "succeeded")
    assert bool(committed["publication"]) == (boundary == "t2")
    restored_api = api
    if boundary == "t2":
        app.kill()
        restored_api = Client(app.start(), tokens)
    assert wait_for(restored_api, p, inv)["state"] == "succeeded"
    final = ledger(sql, inv)
    assert final["receipt"] == committed["receipt"] and len(final["assistant"]) == 1
    if boundary == "t2":
        assert final == committed
    assert len(calls) == before + 1
    save(output, "commit-ack-"+boundary, dict(proxy=target["observed"], after_ack_loss=committed, after_reconciliation=final,
         restarted=boundary == "t2", receiver=calls[-1], views=assert_views(restored_api, p, inv, conv, True), additional_sends=0))
    return restored_api


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--candidate-commit", required=True)
    parser.add_argument("--approved-schema", type=int, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    protocol, source = frozen_inputs()
    with TemporaryDirectory(prefix="tc-aud016-commit-ack-", dir="/tmp") as folder:
        root = Path(folder)
        old, new = build(root, OLD), build(root, args.candidate_commit)
        with database(root) as (dsn, sql, _), receiver(root) as (endpoint, capacity, calls, reply), isolated_pg_ack_gate(root) as gate:
            _, env, tokens = environment(root, dsn, old)
            assert sql("SELECT version FROM aegis_version") == "13"
            env = fixture_env(env, root / "source-blobs", endpoint, capacity)
            run([new, "migrate"], env=env)
            assert sql("SELECT version FROM aegis_version") == str(args.approved_schema)
            old_serve_must_reject(old, env, args.approved_schema, args.out, "before-t1")
            assert not calls
            transport = dict(env, AEGIS_DSN=f"host=127.0.0.1 port={gate[0]} dbname=postgres user=fixture sslmode=disable")
            app = Service(new, transport)
            try:
                api = Client(app.start(), tokens)
                api = exercise(app, api, sql, root, source, protocol["question"], calls, reply, tokens, args.out,
                               gate, "coreb.invocation.result_use_receipt", "t1")
                exercise(app, api, sql, root, source, protocol["question"], calls, reply, tokens, args.out,
                         gate, "coreb.invocation.succeeded", "t2")
            finally:
                app.kill()
            save(args.out, "source", dict(candidate=args.candidate_commit, old_commit=OLD, candidate_sha256=sha(new.read_bytes()),
                 old_sha256=sha(old.read_bytes()), schema=args.approved_schema, receiver_count=len(calls), paid_requests=0))
    print("PASS real PostgreSQL T1 and T2 COMMIT acknowledgement loss, authoritative reread, zero replays")


if __name__ == "__main__":
    main()
