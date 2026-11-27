"""Authenticated Chrome regression for B01 provider dispatch on local fixtures only."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.request

from acceptance import ROOT, database, service
from http_fixture import Client, must
from provider_runtime_b01 import DEPLOYMENTS, FIXTURE_KEY, cloud_fixture, seed, start, wait
from research_acceptance import environment
from core_c3_flash import persist


def exercise(out, windows=True):
    out = out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="aegis-b01-browser-", dir="/tmp") as td:
        tmp = Path(td)
        with database(tmp) as (dsn, sql, _):
            binary, env, tokens = environment(tmp, dsn)
            deployment = dict(DEPLOYMENTS["openai"])
            config = tmp / "cloud.json"
            persist(config, dict(version=1, providers=[deployment]))
            with cloud_fixture(tmp) as (proxy, cert, frames, release):
                env.update(AEGIS_CLOUD_PROVIDER_FILE=str(config), OPENAI_API_KEY=FIXTURE_KEY,
                           HTTPS_PROXY=proxy, NO_PROXY="127.0.0.1,localhost", SSL_CERT_FILE=str(cert))
                with service(binary, env) as base:
                    api = Client(base, tokens)
                    project_path, manifest, snapshot = seed(api, "openai", "Synthetic record says blue.")
                    call, _ = start(api, project_path, manifest, snapshot, "ok")
                    ledger = wait(api, project_path, call)
                    assert ledger["state"] == "succeeded"
                    invocation = ledger["id"]
                    health = must(api, "viewer", "GET", project_path + "/agent-capabilities/health")
                    assert any(x["provider"] == "openai" and x["status"] == "configured" for x in health["deployment_providers"])
                    assert len(frames) == 1 and frames[0]["mode"] == "ok"
                    assert FIXTURE_KEY.encode() not in json.dumps(ledger).encode()
                    port = socket.socket()
                    port.bind(("127.0.0.1", 0)); webport = port.getsockname()[1]; port.close()
                    origin = f"http://127.0.0.1:{webport}"
                    node = os.environ.get("AEGIS_TEST_NODE") or shutil.which("node")
                    browser_node = shutil.which("node.exe") if windows else node
                    if not node or not browser_node:
                        raise RuntimeError("Node.js and Windows node.exe are required")
                    frontend = ROOT / "frontend"
                    with (tmp / "vite.log").open("w") as log, subprocess.Popen(
                        [node, "node_modules/vite/bin/vite.js", "preview", "--port", str(webport), "--strictPort"],
                        cwd=frontend, env=dict(os.environ, AEGIS_API_ORIGIN=base.removesuffix("/v1/projects")),
                        stdout=log, stderr=log,
                    ) as web:
                        try:
                            for _ in range(200):
                                if web.poll() is not None:
                                    raise RuntimeError((tmp / "vite.log").read_text())
                                try:
                                    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(origin, timeout=1): break
                                except OSError: time.sleep(.1)
                            else: raise RuntimeError("Vite preview unavailable")
                            probe = "fetch(process.argv[1],{signal:AbortSignal.timeout(1000)}).then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"
                            if windows:
                                for _ in range(30):
                                    if subprocess.run([browser_node, "-e", probe, origin], cwd=frontend).returncode == 0: break
                                    time.sleep(.25)
                                else: raise RuntimeError("Windows Node could not reach WSL preview")
                            target = subprocess.check_output(["wslpath", "-w", str(out)], text=True).strip() if windows else str(out)
                            # B01 invocation history is exact-call-actor scoped; the dispatched call used editor.
                            fixture = dict(origin=origin, project=project_path[1:], invocation=invocation,
                                           out=target, token=tokens["editor"], credential=FIXTURE_KEY)
                            proc = subprocess.run([browser_node, "e2e/provider-i01.mjs"], cwd=frontend,
                                                  input=json.dumps(fixture)+"\n", text=True, capture_output=True, timeout=90)
                            (out / "browser.log").write_text(proc.stdout + proc.stderr, encoding="utf-8")
                            if proc.returncode:
                                raise RuntimeError("Chrome regression failed: " + proc.stdout[-3000:] + proc.stderr[-3000:])
                        finally:
                            web.terminate(); web.wait(timeout=12)
                    assert len(frames) == 1 and frames[0]["mode"] == "ok"
                    (out / "evidence.json").write_text(json.dumps({"browser": "authenticated Chrome",
                        "backend": "Go + disposable PostgreSQL", "provider": "local deterministic B01 TLS fixture",
                        "vendor_calls": 0, "project": project_path[1:], "invocation": invocation,
                        "fixture_requests": len(frames), "state": ledger["state"]}, indent=2)+"\n", encoding="utf-8")
                    print("PASS authenticated Chrome B01 workbench dispatch regression", flush=True)


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--windows-browser", action="store_true")
    args = parser.parse_args()
    exercise(args.out, args.windows_browser)
