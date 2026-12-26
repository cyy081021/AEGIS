"""Create or restore a schema 4-18 database/Blob Store bundle using PostgreSQL client tools."""
import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import tempfile
from urllib.parse import parse_qsl, unquote, urlparse
import uuid

LOCK = 88410302003
MARKER = ".aegis-blob-store-id"
SUPPORTED_SCHEMAS = range(4, 19)
INVENTORY = """SELECT coalesce(jsonb_agg(jsonb_build_object('key',storage_key,'size',byte_length)
 ORDER BY storage_key),'[]') FROM (SELECT DISTINCT storage_key,byte_length FROM {relation}
 WHERE backend='file_sha256') objects"""


def program(name):
    return str(Path(os.environ["PGBIN"]) / name) if "PGBIN" in os.environ else name


def _parse_dsn_params(dsn):
    """Parse URI or libpq keyword/value DSN into a parameter dict without logging secrets."""
    raw = (dsn or "").strip()
    if raw.startswith(("postgres://", "postgresql://")):
        parsed = urlparse(raw)
        params = {}
        if parsed.hostname:
            params["host"] = parsed.hostname
        if parsed.port:
            params["port"] = str(parsed.port)
        if parsed.username is not None:
            params["user"] = unquote(parsed.username)
        if parsed.password is not None:
            params["password"] = unquote(parsed.password)
        db = unquote(parsed.path.lstrip("/"))
        if db:
            params["dbname"] = db
        for k, v in parse_qsl(parsed.query, keep_blank_values=True):
            params[k] = v
        return params
    params = {}
    for token in shlex.split(raw):
        if "=" in token:
            k, v = token.split("=", 1)
            params[k] = v
    if not params and raw:
        params["dbname"] = raw
    return params


def _escape_service_value(val):
    return str(val).replace("\\", "\\\\").replace("\n", " ").replace("\r", " ")


@contextmanager
def libpq_service(dsn):
    """Create a 0600 temporary libpq service file so DSN credentials never appear in argv."""
    params = _parse_dsn_params(dsn)
    with tempfile.TemporaryDirectory(prefix="aegis-pgsvc-") as svc_dir:
        os.chmod(svc_dir, 0o700)
        svc_file = Path(svc_dir) / "pg_service.conf"
        lines = ["[aegis]"]
        for k, v in params.items():
            if not re.fullmatch(r"[A-Za-z0-9_]+", k):
                raise ValueError(f"unsupported DSN parameter key: {k}")
            lines.append(f"{k}={_escape_service_value(v)}")
        svc_file.write_text("\n".join(lines) + "\n", encoding="utf-8")
        svc_file.chmod(0o600)
        env = dict(os.environ, PGSERVICE="aegis", PGSERVICEFILE=str(svc_file))
        env.pop("PGDATABASE", None)
        env.pop("PGPASSWORD", None)
        yield "service=aegis", env


def _sanitized_error(tool_name, returncode):
    return RuntimeError(f"PostgreSQL client {tool_name} failed with exit code {returncode} (credentials redacted)")


def once(dsn, sql):
    with libpq_service(dsn) as (conn_ref, env):
        proc = subprocess.run(
            [program("psql"), "--dbname", conn_ref, "-XqAt", "-v", "ON_ERROR_STOP=1", "-c", sql],
            env=env, text=True, capture_output=True,
        )
        if proc.returncode != 0:
            raise _sanitized_error("psql", proc.returncode)
        return proc.stdout.strip()


@contextmanager
def maintenance_lock(dsn):
    """Serialize maintenance for this database through restore commit."""
    with libpq_service(dsn) as (conn_ref, env):
        with subprocess.Popen([program("psql"), "--dbname", conn_ref, "-XqAt", "-v", "ON_ERROR_STOP=1"],
                              env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1) as proc:
            try:
                proc.stdin.write(f"SELECT pg_advisory_lock({LOCK});\n")
                proc.stdin.flush()
                if not proc.stdout.readline():
                    raise RuntimeError("PostgreSQL maintenance-lock session closed")
                yield
            finally:
                proc.stdin.close()
                code = proc.wait()
                if code:
                    raise RuntimeError(f"PostgreSQL maintenance-lock session exited with {code}")


@contextmanager
def snapshot(dsn):
    # Lock before opening the repeatable-read transaction, so in-flight writers
    # commit before the database snapshot and file inventory are captured.
    with libpq_service(dsn) as (conn_ref, env):
        with subprocess.Popen([program("psql"), "--dbname", conn_ref, "-XqAt", "-v", "ON_ERROR_STOP=1"],
                              env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1) as proc:
            def query(sql):
                proc.stdin.write(sql + ";\n")
                proc.stdin.flush()
                line=proc.stdout.readline()
                if not line:
                    raise RuntimeError("PostgreSQL snapshot session closed")
                return line.strip()
            try:
                query(f"SELECT pg_advisory_lock({LOCK})")
                proc.stdin.write("BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n")
                yield query
            finally:
                proc.stdin.close()
                proc.wait()


def object_path(root, key):
    if not re.fullmatch("[a-f0-9]{64}", key):
        raise ValueError("invalid content address")
    path = root / key[:2] / (key + ".blob")
    if path.parent.is_symlink() or path.is_symlink():
        raise ValueError("unexpected symbolic link in store")
    return path


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def checked_copy(root, target, keys):
    for item in keys:
        key, size = item["key"], item["size"]
        if set(item) != {"key","size"} or type(size) is not int or size < 0:
            raise ValueError("invalid object in backup inventory")
        src = object_path(root, key)
        dst = object_path(target, key)
        dst.parent.mkdir(mode=0o700, exist_ok=True)
        shutil.copyfile(src, dst)
        dst.chmod(0o600)
        if dst.stat().st_size != size or digest(dst) != key:
            raise ValueError("blob integrity mismatch: " + key)


def sync_path(path):
    fd=os.open(path,os.O_RDONLY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def publish(staging, destination):
    for directory, _, files in os.walk(staging, topdown=False):
        for name in files:
            sync_path(Path(directory)/name)
        sync_path(directory)
    staging.rename(destination)
    sync_path(destination.parent)


def backup(dsn, root, output):
    root,output=root.resolve(),output.resolve()
    if output.exists() or output.is_relative_to(root):
        raise ValueError("choose a new backup location outside the store")
    with tempfile.TemporaryDirectory(dir=output.parent) as temp:
        bundle=Path(temp)/"bundle"
        bundle.mkdir(mode=0o700)
        blobs=bundle/"blobs"
        blobs.mkdir(mode=0o700,parents=True)
        with snapshot(dsn) as query:
            schema=int(query("SELECT version FROM aegis_version"))
            if schema not in SUPPORTED_SCHEMAS:
                raise ValueError("bundle command requires schema 4 through 18")
            identity=query("SELECT storage_id FROM artifact_blob_store_identity WHERE singleton")
            if (root/MARKER).read_text().strip()!=identity:
                raise ValueError("database and blob directory identity differ")
            token=query("SELECT pg_export_snapshot()")
            inventory_types=query("""SELECT concat(
                CASE WHEN to_regclass('corec2_invocation_outputs') IS NOT NULL THEN 'P' END,
                CASE WHEN to_regclass('corec2_blob_inventory') IS NOT NULL THEN 'I' END)""")
            marker_exists=query("SELECT to_regclass('fixed_context_schema') IS NOT NULL")=="t"
            context_version=int(query("SELECT version FROM fixed_context_schema")) if marker_exists else 0
            if context_version not in (0,1,2,3,4,5,6,7,8) or inventory_types!=("PI" if context_version in (3,4,5,6,7,8) else ""):
                raise ValueError("incomplete private blob inventory")
            relation="corec2_blob_inventory" if inventory_types=="PI" else "artifact_blob_versions"
            rows=query(INVENTORY.format(relation=relation))
            keys=json.loads(rows)
            with libpq_service(dsn) as (conn_ref, dump_env):
                dump_proc = subprocess.run(
                    [program("pg_dump"), "--dbname", conn_ref, "--format=custom", "--snapshot", token, "--file", bundle / "db.dump"],
                    env=dump_env,
                )
                if dump_proc.returncode != 0:
                    raise _sanitized_error("pg_dump", dump_proc.returncode)
            checked_copy(root,blobs,keys)
            marker=blobs/MARKER
            marker.write_text(identity+"\n")
            marker.chmod(0o600)
            manifest={"schema":schema,"storage_id":identity,"db_sha256":digest(bundle/"db.dump"),"objects":keys}
            (bundle/"manifest.json").write_text(json.dumps(manifest,indent=2)+"\n")
        publish(bundle,output)
    return manifest


def restore(dsn, bundle, target):
    with maintenance_lock(dsn):
        return _restore_locked(dsn, bundle, target)


def _restore_locked(dsn, bundle, target):
    manifest=json.loads((bundle/"manifest.json").read_text())
    identity=str(uuid.UUID(manifest["storage_id"]))
    schema=manifest["schema"]
    if type(schema) is not int or schema not in SUPPORTED_SCHEMAS or identity!=(bundle/"blobs"/MARKER).read_text().strip():
        raise ValueError("invalid backup manifest")
    if digest(bundle/"db.dump")!=manifest["db_sha256"]:
        raise ValueError("database archive checksum mismatch")
    if target.exists() or once(dsn,"SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relkind IN ('r','p','S','v','m','f')")!="0":
        raise ValueError("restore requires a new blob directory and an empty dedicated database")
    # Validate bytes before exposing the new directory or invoking pg_restore.
    with tempfile.TemporaryDirectory(dir=target.parent) as temp:
        staging=Path(temp)/"blobs"
        staging.mkdir(mode=0o700)
        checked_copy(bundle/"blobs",staging,manifest["objects"])
        marker=staging/MARKER
        marker.write_text(identity+"\n")
        marker.chmod(0o600)
        # Rebuild schema, data and the inventory assertion inside one transaction.
        # Use validated UUIDs, hex keys and integer lengths only in the assertion.
        sql_path=Path(temp)/"restore.sql"
        subprocess.run([program("pg_restore"),"--exit-on-error","--file",sql_path,bundle/"db.dump"],check=True)
        inventory=json.dumps(manifest["objects"],separators=(",",":"))
        verify=Path(temp)/"verify.sql"
        verify.write_text(f"""SET LOCAL search_path TO pg_catalog, public;
DO $$ DECLARE restored_objects jsonb; context_version integer := 0; BEGIN
 IF to_regclass('fixed_context_schema') IS NOT NULL THEN
   EXECUTE 'SELECT version FROM fixed_context_schema' INTO STRICT context_version;
 END IF;
 IF context_version NOT IN (0,1,2,3,4,5,6,7,8)
 OR (context_version IN (3,4,5,6,7,8)) <> (to_regclass('corec2_invocation_outputs') IS NOT NULL)
 OR (context_version IN (3,4,5,6,7,8)) <> (to_regclass('corec2_blob_inventory') IS NOT NULL) THEN
   RAISE EXCEPTION 'incomplete private blob inventory';
 END IF;
 IF to_regclass('corec2_blob_inventory') IS NOT NULL THEN
   EXECUTE $inv$ {INVENTORY.format(relation="corec2_blob_inventory")} $inv$ INTO restored_objects;
 ELSE
   SELECT ({INVENTORY.format(relation="artifact_blob_versions")}) INTO restored_objects;
 END IF;
 IF (SELECT version FROM aegis_version) IS DISTINCT FROM {schema}
 OR (SELECT storage_id FROM artifact_blob_store_identity WHERE singleton) IS DISTINCT FROM '{identity}'::uuid
 OR restored_objects IS DISTINCT FROM '{inventory}'::jsonb THEN
 RAISE EXCEPTION 'database and restored file inventory differ'; END IF; END $$;""")
        # Keep the database transaction open while publishing verified bytes.
        # EOF before COMMIT rolls back. After a lost commit reply, retain the new directory.
        ready = "verified_" + uuid.uuid4().hex
        with libpq_service(dsn) as (conn_ref, svc_env):
            cmd = [program("psql"), "--dbname", conn_ref, "-XqAt", "-v", "ON_ERROR_STOP=1"]
            sql_env = dict(svc_env, PSQLRC=os.devnull)
            with subprocess.Popen(cmd, cwd=temp, env=sql_env, stdin=subprocess.PIPE,
                                  stdout=subprocess.PIPE, text=True) as session:
                try:
                    session.stdin.write("BEGIN;\n\\i restore.sql\n\\i verify.sql\n\\echo " + ready + "\n")
                    session.stdin.flush()
                    for line in session.stdout:
                        if line.rstrip("\n") == ready:
                            break
                    else:
                        raise _sanitized_error("psql", session.wait() or 1)
                    publish(staging, target)
                    session.stdin.write("COMMIT;\n")
                    session.stdin.close()
                    session.stdout.read()
                    if session.wait():
                        raise _sanitized_error("psql", session.returncode)
                finally:
                    if not session.stdin.closed:
                        session.stdin.close()
    return manifest


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("operation",choices=("backup","restore"))
    parser.add_argument("--bundle",type=Path,required=True)
    parser.add_argument("--blobs",type=Path,required=True)
    args=parser.parse_args()
    dsn=os.environ["AEGIS_DSN"]
    if args.operation=="backup":
        result=backup(dsn,args.blobs,args.bundle)
    else:
        result=restore(dsn,args.bundle,args.blobs)
    print(json.dumps({"schema":result["schema"],"verified_objects":len(result["objects"])}))
