#!/usr/bin/env python3
"""Prepare, start, seed, and verify the isolated WordPress 7.1.5 Docker lab.

Loopback-only (127.0.0.1:<port>) with WP_HTTP_BLOCK_EXTERNAL=true.
Verifies the pinned WordPress 7.1.5 source-snapshot.zip SHA-256 before unpacking.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import pathlib
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request
import zipfile

EXPECTED_WP715_SHA256 = "ec65ce08fb647c1531e6a8c54a6952b328401f6f6ae77f94882609564df08c31"
LAB_DIR = pathlib.Path(__file__).resolve().parent
RUNTIME_DIR = LAB_DIR / ".runtime" / "wordpress"
FIXTURE_SRC_DIR = LAB_DIR / "fixtures" / "acme-editorial-notes"
GATEWAY_SRC_DIR = LAB_DIR / "fixtures" / "acme-audit-gateway"
FIXTURE_ZIP_PATH = LAB_DIR / ".runtime" / "wordpress-with-fixture.zip"
IDENTITIES_PATH = LAB_DIR / ".lab-identities.json"


def sha256_file(path: pathlib.Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def safe_extract_wordpress(zip_path: pathlib.Path, dest: pathlib.Path) -> None:
    if dest.exists():
        shutil.rmtree(dest)
    dest.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(zip_path, "r") as zf:
        names = [info.filename for info in zf.infolist() if not info.is_dir()]
        if not names:
            raise RuntimeError("archive contains no files")
        strip_prefix = ""
        if all(n.startswith("wordpress/") for n in names):
            strip_prefix = "wordpress/"
        root = dest.resolve()
        for info in zf.infolist():
            if info.is_dir():
                continue
            rel = info.filename[len(strip_prefix):] if strip_prefix else info.filename
            if not rel or rel.startswith("/") or "\\" in rel or ".." in pathlib.PurePosixPath(rel).parts:
                raise RuntimeError(f"refusing unsafe zip entry: {info.filename!r}")
            target = (root / rel).resolve()
            if root not in target.parents:
                raise RuntimeError(f"zip entry escaped runtime root: {info.filename!r}")
            target.parent.mkdir(parents=True, exist_ok=True)
            with zf.open(info, "r") as src, target.open("wb") as dst:
                shutil.copyfileobj(src, dst)
    if not (dest / "wp-settings.php").is_file():
        raise RuntimeError(f"extracted archive missing wp-settings.php in {dest}")


def install_vuln_fixture(base_zip: pathlib.Path, runtime_dest: pathlib.Path, out_zip: pathlib.Path) -> str:
    plugin_file = FIXTURE_SRC_DIR / "acme-editorial-notes.php"
    if not plugin_file.is_file():
        raise RuntimeError(f"missing vuln fixture plugin source: {plugin_file}")
    plugin_dirs = [("acme-editorial-notes", FIXTURE_SRC_DIR)]
    if (GATEWAY_SRC_DIR / "acme-audit-gateway.php").is_file():
        plugin_dirs.append(("acme-audit-gateway", GATEWAY_SRC_DIR))
    extra_entries: list[tuple[str, bytes]] = []
    for slug, src_dir in plugin_dirs:
        plugin_dest = runtime_dest / "wp-content" / "plugins" / slug
        if plugin_dest.exists():
            shutil.rmtree(plugin_dest)
        shutil.copytree(src_dir, plugin_dest)
        for p in sorted(src_dir.rglob("*")):
            if p.is_file():
                rel = p.relative_to(src_dir).as_posix()
                extra_entries.append((f"wp-content/plugins/{slug}/{rel}", p.read_bytes()))

    # Build an ephemeral combined ZIP (base core + fixture plugins) without modifying base_zip.
    out_zip.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(base_zip, "r") as src_zf:
        names = [info.filename for info in src_zf.infolist() if not info.is_dir()]
        prefix = "wordpress/" if names and all(n.startswith("wordpress/") for n in names) else ""
        replace_set = {f"{prefix}{rel}" for rel, _ in extra_entries}
        with zipfile.ZipFile(out_zip, "w", compression=zipfile.ZIP_DEFLATED) as dst_zf:
            for info in src_zf.infolist():
                if info.filename in replace_set:
                    continue
                dst_zf.writestr(info, src_zf.read(info.filename))
            for rel, raw in extra_entries:
                zi = zipfile.ZipInfo(f"{prefix}{rel}", date_time=(2026, 12, 22, 0, 0, 0))
                zi.create_system = 3
                zi.compress_type = zipfile.ZIP_DEFLATED
                zi.external_attr = 0o100644 << 16
                dst_zf.writestr(zi, raw)
    return sha256_file(out_zip)


def write_wp_config(dest: pathlib.Path, port: int) -> None:
    content = f"""<?php
define('DB_NAME', 'wp_lab');
define('DB_USER', 'wp_lab_user');
define('DB_PASSWORD', 'wp_lab_local_only_pass');
define('DB_HOST', 'db');
define('DB_CHARSET', 'utf8mb4');
define('DB_COLLATE', '');

define('AUTH_KEY',         'aegis-wp-lab-local-only-auth-key-715-01');
define('SECURE_AUTH_KEY',  'aegis-wp-lab-local-only-secure-auth-key-715-02');
define('LOGGED_IN_KEY',    'aegis-wp-lab-local-only-logged-in-key-715-03');
define('NONCE_KEY',        'aegis-wp-lab-local-only-nonce-key-715-04');
define('AUTH_SALT',        'aegis-wp-lab-local-only-auth-salt-715-05');
define('SECURE_AUTH_SALT', 'aegis-wp-lab-local-only-secure-auth-salt-715-06');
define('LOGGED_IN_SALT',   'aegis-wp-lab-local-only-logged-in-salt-715-07');
define('NONCE_SALT',       'aegis-wp-lab-local-only-nonce-salt-715-08');

$table_prefix = 'wp_';

define('WP_HOME', 'http://127.0.0.1:{port}');
define('WP_SITEURL', 'http://127.0.0.1:{port}');
define('WP_HTTP_BLOCK_EXTERNAL', true);
define('DISALLOW_FILE_MODS', true);
define('WP_DEBUG', true);
define('WP_DEBUG_LOG', true);
define('WP_DEBUG_DISPLAY', false);

if (!defined('ABSPATH')) {{
    define('ABSPATH', __DIR__ . '/');
}}
require_once ABSPATH . 'wp-settings.php';
"""
    (dest / "wp-config.php").write_text(content, encoding="utf-8")


def image_exists(tag: str) -> bool:
    res = subprocess.run(["docker", "image", "inspect", tag], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    return res.returncode == 0


def run_compose(args: list[str], port: int, capture: bool = False) -> subprocess.CompletedProcess[str]:
    env = os.environ.copy()
    env["WP_LAB_PORT"] = str(port)
    cmd = ["docker", "compose", "-f", str(LAB_DIR / "docker-compose.yml"), *args]
    return subprocess.run(cmd, cwd=LAB_DIR, env=env, check=True, text=True, capture_output=capture)


def wait_for_http(url: str, timeout_s: int = 90) -> None:
    class _NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, req, fp, code, msg, headers, newurl):
            return None

    opener = urllib.request.build_opener(_NoRedirect())
    deadline = time.time() + timeout_s
    last_err = ""
    while time.time() < deadline:
        try:
            with opener.open(url, timeout=15) as resp:
                if resp.status < 500:
                    return
        except urllib.error.HTTPError as e:
            if e.code < 500:
                return
            last_err = f"HTTP {e.code}"
        except Exception as e:
            last_err = str(e)
        time.sleep(1.5)
    raise RuntimeError(f"WordPress container not reachable at {url} after {timeout_s}s ({last_err})")


def verify_identities(data: dict) -> dict[str, dict]:
    site_url = data["site_url"]
    checks: dict[str, dict] = {}
    for name, info in data["identities"].items():
        headers = dict(info.get("headers") or {})
        req = urllib.request.Request(f"{site_url}/wp-json/wp/v2/users/me", headers=headers)
        try:
            with urllib.request.urlopen(req, timeout=20) as resp:
                status = resp.status
                body = json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as e:
            status = e.code
            body = json.loads(e.read().decode("utf-8", errors="replace") or "{}")
        checks[name] = {"status": status, "slug": body.get("slug", ""), "id": body.get("id", 0)}
        if name == "anon" and status != 401:
            raise RuntimeError(f"expected 401 for anon /users/me, got {status}")
        if name != "anon" and (status != 200 or body.get("id") != info["user_id"]):
            raise RuntimeError(f"identity {name} verification failed: status={status} body={body}")
    return checks


def main() -> int:
    parser = argparse.ArgumentParser(description="Isolated WordPress 7.1.5 Docker lab manager")
    parser.add_argument("--zip", dest="zip_path", help="Path to pinned WordPress 7.1.5 source-snapshot.zip")
    parser.add_argument("--port", type=int, default=18080, help="Loopback host port (default: 18080)")
    parser.add_argument("--allow-any-sha", action="store_true", help="Skip pinned WordPress 7.1.5 SHA-256 check")
    parser.add_argument("--with-vuln-fixture", action="store_true", help="Install local opt-in QA test plugin fixture into .runtime and build combined .runtime/wordpress-with-fixture.zip")
    parser.add_argument("--verify-only", action="store_true", help="Verify already-running lab identities")
    parser.add_argument("--debug-log", type=int, default=0, metavar="LINES", help="Read tail N lines of isolated wp-content/debug.log (read-only)")
    parser.add_argument("--rebuild", action="store_true", help="Force rebuilding the WordPress container image")
    parser.add_argument("--down", action="store_true", help="Stop and remove lab containers and volumes")
    args = parser.parse_args()

    if args.down:
        run_compose(["down", "-v"], args.port)
        if IDENTITIES_PATH.exists():
            IDENTITIES_PATH.unlink()
        print("WordPress lab stopped and volumes removed.")
        return 0

    if args.debug_log > 0:
        log_path = RUNTIME_DIR / "wp-content" / "debug.log"
        lines = []
        if log_path.is_file():
            raw_lines = log_path.read_text(encoding="utf-8", errors="replace").splitlines()
            lines = raw_lines[-min(args.debug_log, 200):]
        print(json.dumps({"debug_log_exists": log_path.is_file(), "lines": lines}, ensure_ascii=False, indent=2))
        return 0

    if args.verify_only:
        data = json.loads(IDENTITIES_PATH.read_text(encoding="utf-8"))
        checks = verify_identities(data)
        print(json.dumps({"verified": True, "wp_version": data.get("wp_version"), "checks": checks}, indent=2))
        return 0

    if not args.zip_path:
        parser.error("--zip is required unless --down or --verify-only is set")

    zip_path = pathlib.Path(args.zip_path).resolve()
    if not zip_path.is_file():
        raise SystemExit(f"Archive not found: {zip_path}")
    actual_sha = sha256_file(zip_path)
    if not args.allow_any_sha and actual_sha != EXPECTED_WP715_SHA256:
        raise SystemExit(f"Archive SHA-256 mismatch: got {actual_sha}, expected {EXPECTED_WP715_SHA256}")

    print(f"Verified archive SHA-256: {actual_sha}")
    safe_extract_wordpress(zip_path, RUNTIME_DIR)
    fixture_zip_sha = ""
    if args.with_vuln_fixture:
        fixture_zip_sha = install_vuln_fixture(zip_path, RUNTIME_DIR, FIXTURE_ZIP_PATH)
        print(f"Installed opt-in QA fixture plugin; combined ZIP SHA-256: {fixture_zip_sha}")
    write_wp_config(RUNTIME_DIR, args.port)

    up_args = ["up", "-d", "--force-recreate"]
    if args.rebuild or not image_exists("wordpress-lab-wordpress:latest"):
        up_args.append("--build")
    run_compose(up_args, args.port)
    wait_for_http(f"http://127.0.0.1:{args.port}/wp-login.php")

    run_compose(["exec", "-T", "wordpress", "php", "/usr/local/share/aegis/seed-lab.php", "--install"], args.port, capture=True)
    seed_cmd = ["exec", "-T", "wordpress", "php", "/usr/local/share/aegis/seed-lab.php", "--identities"]
    if args.with_vuln_fixture:
        seed_cmd.append("--activate-fixture")
    seeded = run_compose(seed_cmd, args.port, capture=True)
    data = json.loads(seeded.stdout)
    data["archive_sha256"] = actual_sha
    data["vuln_fixture_enabled"] = bool(args.with_vuln_fixture)
    if args.with_vuln_fixture:
        data["fixture_zip_path"] = str(FIXTURE_ZIP_PATH)
        data["fixture_zip_sha256"] = fixture_zip_sha
    IDENTITIES_PATH.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8")

    checks = verify_identities(data)
    summary = {
        "ready": True,
        "site_url": data["site_url"],
        "wp_version": data["wp_version"],
        "vuln_fixture_active": data.get("vuln_fixture_active", False),
        "identities_file": str(IDENTITIES_PATH),
        "sample_posts": data["sample_posts"],
        "rest_identity_checks": checks,
    }
    if args.with_vuln_fixture:
        summary["fixture_zip_path"] = str(FIXTURE_ZIP_PATH)
        summary["fixture_zip_sha256"] = fixture_zip_sha
    print(json.dumps(summary, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
