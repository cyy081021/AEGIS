"""Transfer a 64 MiB synthetic document with bounded client memory and fault a real upload filesystem."""
import hashlib
import http.client
import json
import os
from pathlib import Path
import tempfile
from urllib.parse import urlsplit

from acceptance import database
from http_fixture import Client
from research_acceptance import prepare, check
from runtime_v030 import setup, running_service


def upload(url, token, resource, block, count):
    loc = urlsplit(url)
    conn = http.client.HTTPConnection(loc.hostname, loc.port, timeout=60)
    try:
        conn.putrequest("POST", loc.path + resource)
        conn.putheader("Authorization", "Bearer " + token)
        conn.putheader("Content-Length", str(len(block) * count))
        conn.endheaders()
        for _ in range(count):
            conn.send(block)
        response = conn.getresponse()
        return response.status, json.loads(response.read())
    finally:
        conn.close()


def exercise(tmp, dsn, sql):
    binary, env, tokens = setup(tmp, dsn)
    blob_dir = env["AEGIS_BLOB_DIR"]
    block = b"widget source and ordinary release data\n".ljust(65536, b"x")
    # A separate mount namespace avoids filling any host filesystem.
    mount = ["unshare", "--user", "--map-root-user", "--mount", "--propagation", "private",
             "sh", "-ec", 'mount -t tmpfs -o size=512k,mode=0700 tmpfs "$1"; shift; exec "$@"', "sh", blob_dir]
    with running_service(binary, env, mount) as (url, _):
        project, material, _ = prepare(Client(url, tokens))
        resource = project + f"/artifact-streams?material_id={material}&name=capacity&filename=doc.txt"
        before = sql("SELECT count(*) FROM artifacts")
        # Send a small single write so the client already supplied its body when staging fails.
        status, _ = upload(url, tokens["editor"], resource, block * 16, 1)
        check(status, 500)
        check(sql("SELECT count(*) FROM artifacts"), before)
        check(sql("SELECT count(*) FROM artifact_blob_versions WHERE backend='file_sha256'"), "0")
    with running_service(binary, env) as (url, _):
        expected = hashlib.sha256()
        for _ in range(1024):
            expected.update(block)
        status, meta = upload(url, tokens["editor"], resource, block, 1024)
        check((status, meta["byte_length"], meta["sha256"]), (201, 64 << 20, expected.hexdigest()))
        loc = urlsplit(url)
        conn = http.client.HTTPConnection(loc.hostname, loc.port, timeout=60)
        try:
            conn.request("GET", loc.path + project + f"/artifacts/{meta['id']}/versions/1/content",
                         headers={"Authorization": "Bearer " + tokens["viewer"]})
            resp = conn.getresponse()
            check((resp.status, int(resp.getheader("Content-Length"))), (200, 64 << 20))
            actual = hashlib.sha256()
            size = 0
            while chunk := resp.read(65536):
                actual.update(chunk)
                size += len(chunk)
            check((size, actual.digest()), (64 << 20, expected.digest()))
        finally:
            conn.close()
        check(sql("SELECT count(*) FROM artifact_versions WHERE content IS NULL"), "1")
        check(list(Path(blob_dir).rglob(".aegis-blob-tmp-*")), [])
    print("PASS 64 MiB streaming upload/readback in 64 KiB blocks; real 512 KiB tmpfs exhaustion rolls back registration")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="aegis-large-blob-", dir=os.getenv("AEGIS_TEST_TMPDIR", "/tmp")) as folder:
        tmp = Path(folder)
        with database(tmp) as (dsn, sql, _):
            exercise(tmp, dsn, sql)
