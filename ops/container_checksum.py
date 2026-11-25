"""Local Docker adapter for one typed checksum experiment and its in-container isolation probe."""
import argparse
from contextlib import contextmanager
from pathlib import Path
import os
import re
import subprocess
import sys
import tempfile
import uuid

ROOT = Path(__file__).resolve().parents[1]
DOCKER = ["docker", "--host", "unix:///var/run/docker.sock"]


@contextmanager
def image():
    with tempfile.TemporaryDirectory(prefix="aegis-image-") as folder:
        build_dir = Path(folder)
        for name, package in (("aegis-checksum","./cmd/aegis-checksum"),("isolation-probe","./integration/container_probe")):
            subprocess.run(["go","build","-trimpath","-o",build_dir/name,package],cwd=ROOT,check=True,
                           env=dict(os.environ,CGO_ENABLED="0",GOFLAGS=""))
        tag="aegis-local-check:"+uuid.uuid4().hex
        subprocess.run([*DOCKER,"build","--network=none","--tag",tag,"-f",ROOT/"integration/container_v030.Dockerfile",build_dir],
                       check=True,stdout=sys.stderr)
        try:
            yield tag
        finally:
            subprocess.run([*DOCKER,"image","rm",tag],check=True,stdout=sys.stderr)


def invoke(tag, data=None, expected="", probe=False):
    if expected and not re.fullmatch("[a-f0-9]{64}",expected):
        raise ValueError("expected a lowercase SHA-256")
    name="aegis-local-run-"+uuid.uuid4().hex
    args=[*DOCKER,"run","--name",name,"--rm","--network=none","--read-only","--cap-drop=ALL",
          "--security-opt=no-new-privileges","--user=65532:65532","--memory=96m","--memory-swap=96m",
          "--cpus=0.25","--pids-limit=32","--entrypoint","/isolation-probe" if probe else "/aegis-checksum","-i",tag]
    if not probe:
        args.extend(["--expected",expected,"--pace-ms","0"])
    try:
        return subprocess.run(args,stdin=data or subprocess.DEVNULL,capture_output=True,timeout=30)
    finally:
        # A forced client timeout can leave the daemon-owned container alive.
        listing=subprocess.check_output([*DOCKER,"ps","-aq","--filter",f"name=^/{name}$"],text=True).strip()
        if listing:
            subprocess.run([*DOCKER,"rm","-f",name],check=True,stdout=sys.stderr)
        if subprocess.check_output([*DOCKER,"ps","-aq","--filter",f"name=^/{name}$"]).strip():
            raise RuntimeError("test container survived cleanup")


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--expected",default="")
    args=parser.parse_args()
    with image() as tag:
        invoke(tag,probe=True).check_returncode()
        replay=invoke(tag,sys.stdin.buffer,args.expected)
    sys.stdout.buffer.write(replay.stdout)
    sys.stderr.buffer.write(replay.stderr)
    raise SystemExit(replay.returncode)
