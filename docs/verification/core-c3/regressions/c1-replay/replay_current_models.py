"""Replay the unchanged C.1 model assertions on the current component version."""
import argparse
import sys
import tempfile
from pathlib import Path


repository = Path(__file__).resolve().parents[5]
sys.path.insert(0, str(repository / "integration"))

from acceptance import database, run
from core_c1_joint import models
from migration_core_c1 import readback, setup_old


def main():
    parser = argparse.ArgumentParser()
    for name in ("model", "server", "out"):
        parser.add_argument("--" + name, type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir="/tmp") as directory:
        tmp = Path(directory)
        with database(tmp) as (dsn, sql, _):
            _, env, tokens, data = setup_old(tmp, dsn)
            binary = tmp / "current-aegis"
            run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=repository)
            assert sql("SELECT version FROM fixed_context_schema") == "1"
            run([binary, "migrate"], env=env)
            assert sql("SELECT version FROM fixed_context_schema") == "3"
            readback(binary, env, tokens, data)
            models(binary, env, tokens, data, sql, tmp, args.model, args.server, args.out)
    print("PASS current component 3 with unmodified Core-C.1 native model suite")


if __name__ == "__main__":
    main()
