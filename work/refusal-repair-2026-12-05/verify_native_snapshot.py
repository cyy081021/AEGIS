"""Task-local verification copy; no product files or archived results are rewritten."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import shlex
import subprocess
import tempfile

repo = Path(__file__).resolve().parents[2]
out = Path(__file__).resolve().parent
snapshot = Path(tempfile.mkdtemp(prefix="aegis-round-repair-2026-12-05-")) / "source"
snapshot.mkdir()
# The required suite uses backend code, integration fixtures and ops scripts.
# Archived evidence and frontend dependencies are not inputs to this suite.
for directory in ("cmd", "internal", "integration", "ops"):
    shutil.copytree(repo / directory, snapshot / directory,
                    ignore=shutil.ignore_patterns("__pycache__"), copy_function=shutil.copyfile)
for name in ("go.mod", "go.sum", "AGENTS.md", "README.md"):
    shutil.copyfile(repo / name, snapshot / name)
fixtures = [
    "docs/verification/context-selector/security-devset/live/remote/SEC-08-selector.receipt.json",
    "docs/verification/context-selector/a01-working-history/comparison.json",
    "docs/verification/codex-specialist/deepseek-material-001/rounds/round-04.json",
    "docs/verification/codex-specialist/deepseek-contract-repair-001/rounds/round-05.json",
    "docs/verification/codex-specialist/live-002/rounds/round-01.json",
    "work/shared-reports-live-002/rounds/round-08.json",
    "work/shared-reports-live-007/rounds/round-01.json",
] + [f"docs/verification/context-experiment-a04/{name}.json" for name in
     ("export-capacity-8192", "export-native-final", "counter-formal", "counter-followup", "counter-followup-variant")]
for name in fixtures:
    (snapshot / name).parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(repo / name, snapshot / name)
# Historical migrations must still build the real frozen Git revisions. Route
# only their archive reads to the original object database; leave the source
# copy without .git so Go cannot scan the huge Windows work tree for VCS stamps.
bin_dir = snapshot.parent / "bin"
bin_dir.mkdir()
git_adapter = bin_dir / "git"
git_adapter.write_text("#!/bin/sh\nif [ \"$1\" = archive ]; then\n  exec /usr/bin/git --git-dir=" +
                       shlex.quote(str(repo / ".git")) + " \"$@\"\nfi\nexec /usr/bin/git \"$@\"\n")
git_adapter.chmod(0o700)
test_env = dict(os.environ, PATH=str(bin_dir) + os.pathsep + os.environ["PATH"])
identities = {}
for root, dirs, files in os.walk(snapshot):
    for name in files:
        target = Path(root) / name
        relative = target.relative_to(snapshot)
        original = repo / relative
        source_hash = hashlib.sha256(original.read_bytes()).hexdigest()
        copied_hash = hashlib.sha256(target.read_bytes()).hexdigest()
        if source_hash != copied_hash:
            raise AssertionError(f"Copy mismatch: {relative}")
        identities[str(relative)] = source_hash
metadata = {"source": str(repo), "snapshot": str(snapshot), "files": identities,
            "files_verified": len(identities),
            "included_trees": ["cmd", "internal", "integration", "ops"],
            "additional_replay_fixtures": fixtures,
            "historical_git_archive_source": str(repo / ".git"),
            "excluded": [".git", "work except listed fixtures", "docs except listed fixtures", "frontend", "__pycache__"],
            "command": ["sh", "integration/verify_v041.sh"]}
(out / "native-snapshot-archive.json").write_text(json.dumps(metadata, indent=2) + "\n")
print(f"Verified {len(identities)} copied files in {snapshot}", flush=True)
with (out / "verify-v041-native-archive.log").open("w") as log:
    result = subprocess.run(metadata["command"], cwd=snapshot, env=test_env, stdout=log, stderr=subprocess.STDOUT)
metadata["exit_code"] = result.returncode
changed = [name for name, digest in identities.items()
           if hashlib.sha256((repo / name).read_bytes()).hexdigest() != digest]
metadata["source_files_changed_during_verification"] = changed
(out / "native-snapshot-archive.json").write_text(json.dumps(metadata, indent=2) + "\n")
print("\n".join((out / "verify-v041-native-archive.log").read_text().splitlines()[-45:]))
if changed:
    raise AssertionError(f"Source changed during verification: {changed}")
raise SystemExit(result.returncode)
