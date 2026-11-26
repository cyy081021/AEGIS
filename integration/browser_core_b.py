"""Verify three ordinary document turns and resume after a browser reload."""
import argparse
from pathlib import Path
from workbench_browser_v06 import exercise

if __name__=="__main__":
    ap=argparse.ArgumentParser()
    ap.add_argument("--windows-browser",action="store_true")
    args=ap.parse_args()
    exercise(Path("docs/verification/core-b/browser"),args.windows_browser,extra_script="e2e/conversation.mjs")
