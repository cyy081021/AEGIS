"""Run real-browser regressions into the integration evidence directory."""
import argparse
import os
from pathlib import Path

from core_a3_encoder_fixture import encoder
from workbench_browser_v06 import exercise


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--windows-browser", action="store_true")
    parser.add_argument("--history", action="store_true", help="also run Core-A, A.3 and B browser contracts")
    parser.add_argument("--out", type=Path, default=Path("docs/verification/core-c0"))
    opts = parser.parse_args()
    out = opts.out
    with encoder() as url:
        os.environ["AEGIS_EMBEDDING_URL"] = url
        exercise(out / "browser", opts.windows_browser, extra_script="e2e/fixed-context.mjs")
        if opts.history:
            exercise(out / "browser-a", opts.windows_browser, core_a=True)
            exercise(out / "browser-a3", opts.windows_browser, extra_script="e2e/semantic.mjs")
            exercise(out / "browser-b", opts.windows_browser, extra_script="e2e/conversation.mjs")
