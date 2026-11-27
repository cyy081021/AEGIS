"""Exercise capability management through an authenticated browser."""
import argparse
from pathlib import Path

from http_fixture import must
from workbench_browser_v06 import exercise


def grants(api, seed):
    route = "/" + seed["project"] + "/agent-capability-grants"
    for enabled in (True, False):
        must(api, "owner", "PUT", route, {
            "actor": "editor", "key": "digest@1", "enabled": enabled,
        }, 204)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--windows-browser", action="store_true")
    args = parser.parse_args()
    exercise(args.out, args.windows_browser, extra_script="e2e/capability-b02.mjs", after_seed=grants)
