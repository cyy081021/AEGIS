"""Exercise the search panel against the real local encoder and authenticated API."""
import argparse
import os
from pathlib import Path
from core_a3_encoder_fixture import encoder
from workbench_browser_v06 import exercise

if __name__=="__main__":
    ap=argparse.ArgumentParser()
    ap.add_argument("--windows-browser",action="store_true")
    args=ap.parse_args()
    with encoder() as url:
        os.environ["AEGIS_EMBEDDING_URL"]=url
        exercise(Path("docs/verification/core-a3/browser"),args.windows_browser,extra_script="e2e/semantic.mjs")
