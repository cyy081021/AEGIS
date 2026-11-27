"""Send one sealed text-only OpenAI request through the host network."""
import json
import sys
import time
from urllib import error, request

from core_c3_flash import NoRedirect, encode

ENDPOINT = "https://api.openai.com/v1/chat/completions"


def worker_result(stdout, returncode):
    """Return outcome based on the worker's flushed external-dispatch marker."""
    marker = b"AEGIS_EXTERNAL_DISPATCH"
    if isinstance(stdout, str):
        stdout = stdout.encode()
    if not stdout or marker not in stdout:
        return dict(outcome="input_rejected", http=None,
                    response={"error":{"type":"host_worker_not_dispatched"}})
    if returncode != 0:
        return dict(outcome="transport_unknown", http=None,
                    response={"error":{"type":"host_worker_failed_after_dispatch"}})
    try:
        lines = stdout.splitlines()
        return json.loads(lines[-1])
    except (ValueError, IndexError):
        return dict(outcome="transport_unknown", http=None,
                    response={"error":{"type":"host_receipt_unparseable"}})


def send(key, upstream):
    # Serialization and local shape checks happen before the network boundary.
    if not isinstance(upstream, dict) or upstream.get("stream") is not False or not isinstance(upstream.get("messages"), list):
        return dict(outcome="input_rejected", http=None,
                    response={"error": {"type": "invalid_local_request"}}, elapsed_ms=0)
    payload = encode(upstream)
    start = time.monotonic()
    post = request.Request(ENDPOINT, data=payload, headers={
        "Authorization": "Bearer "+key, "Content-Type": "application/json"})
    opener = request.build_opener(NoRedirect())
    headers = {}
    try:
        with opener.open(post, timeout=85) as res:
            status, raw = res.status, res.read()
            headers = res.headers
    except error.HTTPError as exc:
        status, raw = exc.code, exc.read()
        headers = exc.headers
    except (OSError, TimeoutError) as exc:
        root = getattr(exc, "reason", exc)
        return dict(outcome="transport_unknown", http=None, response={"error": {"type": type(exc).__name__,
                    "transport_cause": type(root).__name__, "errno": getattr(root, "errno", None)}},
                    elapsed_ms=round(1000*(time.monotonic()-start), 3))
    raw = raw.replace(key.encode(), b"[redacted]")
    try:
        body = json.loads(raw)
    except ValueError:
        body = {"error": {"type": "non_json_response"}}
    return dict(outcome="response_received", http=status, response=body, response_utf8=raw.decode(errors="replace"),
                request_id=headers.get("x-request-id"), elapsed_ms=round(1000*(time.monotonic()-start), 3))


def transport_worker():
    # WSL uses the host's Python/TLS and network route. Credentials enter this
    # subprocess via a private pipe and are kept separate from the request body.
    key = sys.stdin.readline().strip()
    upstream = json.loads(sys.stdin.readline())
    if not key.startswith("sk-proj-") or any(c.isspace() for c in key):
        result = dict(outcome="input_rejected", http=None,
                      response={"error":{"type":"invalid_local_credential_shape"}}, elapsed_ms=0)
        sys.stdout.buffer.write(encode(result)+b"\n")
        return
    if not isinstance(upstream, dict) or upstream.get("stream") is not False or not isinstance(upstream.get("messages"), list):
        result = dict(outcome="input_rejected", http=None,
                      response={"error":{"type":"invalid_local_request"}}, elapsed_ms=0)
        sys.stdout.buffer.write(encode(result)+b"\n")
        return
    # A parent can distinguish worker startup/validation failure from any
    # failure after the external dispatch boundary, including worker timeout.
    sys.stdout.buffer.write(b"AEGIS_EXTERNAL_DISPATCH\n")
    sys.stdout.buffer.flush()
    result = send(key, upstream)
    sys.stdout.buffer.write(encode(result)+b"\n")


if __name__ == "__main__":
    transport_worker()
