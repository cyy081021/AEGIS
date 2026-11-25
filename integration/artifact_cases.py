"""Focused HTTP assertions for binary artifact storage and version semantics."""
from base64 import b64encode
from concurrent.futures import ThreadPoolExecutor
import hashlib


def check(actual, expected):
    if actual != expected:
        raise AssertionError((actual, expected))


def run(request, project, material):
    root = project + "/artifacts"
    raw = b"\x00\xff\x80artifact\nbytes"
    malicious = "../../outside/looks-like-a-path.bin"
    created = request("editor", "POST", root, {
        "material_id": material, "name": "binary-fixture", "filename": malicious,
        "content_base64": b64encode(raw).decode("ascii")}, 201)
    check(created["filename"], malicious)
    check(created["sha256"], hashlib.sha256(raw).hexdigest())
    check(created["byte_length"], len(raw))
    read = request("viewer", "GET", f'{root}/{created["id"]}/versions/1')
    check(read["filename"], malicious)
    check(read["content_base64"], b64encode(raw).decode("ascii"))
    fixture = {"material_id": material, "name": "bounded-file", "filename": "boundary.bin"}
    check(request("editor", "POST", root, fixture, None), 400)
    check(request("editor", "POST", root, dict(fixture, content_base64="!!"), None), 400)
    oversize = b64encode(bytes(1048577)).decode("ascii")
    check(request("editor", "POST", root, dict(fixture, content_base64=oversize), None), 400)

    def append(suffix):
        payload = ("version-" + suffix).encode()
        status = request("editor", "POST", f'{root}/{created["id"]}/versions', {
            "expected_revision": 1, "filename": "race-" + suffix + ".bin",
            "content_base64": b64encode(payload).decode("ascii")}, None)
        return status, payload

    with ThreadPoolExecutor(max_workers=2) as pool:
        outcomes = list(pool.map(append, ("a", "b")))
    check(sorted(status for status, _ in outcomes), [201, 409])
    winning_payload = next(payload for status, payload in outcomes if status == 201)
    latest = request("viewer", "GET", f'{root}/{created["id"]}/versions/2')
    check(latest["sha256"], hashlib.sha256(winning_payload).hexdigest())
    check(latest["content_base64"], b64encode(winning_payload).decode("ascii"))
    old = request("viewer", "GET", f'{root}/{created["id"]}/versions/1')
    check(old["content_base64"], b64encode(raw).decode("ascii"))

    for suffix in ("page-two", "page-three"):
        request("editor", "POST", root, {
            "material_id": material, "name": suffix, "filename": suffix + ".bin",
            "content_base64": ""}, 201)
    first = request("viewer", "GET", root + f'?after={created["id"] - 1}&limit=2')
    second = request("viewer", "GET", root + f'?after={first[-1]["id"]}&limit=2')
    check(len(first), 2)
    check(len(second), 1)
    check(first[0]["id"] < first[1]["id"] < second[0]["id"], True)
    boundary = bytes(1048576)
    saved = request("editor", "POST", root, dict(fixture, content_base64=b64encode(boundary).decode("ascii")), 201)
    check((saved["byte_length"], saved["sha256"]), (len(boundary), hashlib.sha256(boundary).hexdigest()))
    print("PASS artifact binary hashes, inert filenames, immutable versions, stale revision race and metadata paging")
