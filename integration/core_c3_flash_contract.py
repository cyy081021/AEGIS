"""Use a temporary Go test overlay to validate stored replies with the production decoder."""
import gzip
import json
import os
from pathlib import Path
import subprocess
import tempfile

from core_c3_flash import BASE, OUT, ROOT

PROBE = '''package agentruntime

import (
    "encoding/json"
    "os"
    "testing"
)

func TestFlashStoredResponses(t *testing.T) {
    var cases []struct{ ID, Contract, Raw string; Sources int; Accepted bool }
    raw, err := os.ReadFile(os.Getenv("AEGIS_FLASH_PROBE"))
    if err != nil { t.Fatal(err) }
    if err := json.Unmarshal(raw, &cases); err != nil { t.Fatal(err) }
    if len(cases) != 82 { t.Fatalf("want 82 replies, got %d", len(cases)) }
    for _, sample := range cases {
        pin, _, ok := ResultContract(sample.Contract)
        if !ok { t.Fatal(sample.Contract) }
        _, err := validateContractResult(pin, sample.Raw, sample.Sources)
        if (err == nil) != sample.Accepted {
            t.Errorf("%s: production accepted=%t, recorded=%t", sample.ID, err == nil, sample.Accepted)
        }
    }
}
'''


def read(path):
    return json.loads(gzip.decompress(path.read_bytes()))


def main():
    samples = []
    for p in sorted((OUT / "arms").glob("*.json.gz")):
        r=read(p)
        baseline=read(BASE / "primary/arms" / p.name)
        samples.append(dict(ID=p.stem,Contract="archive-draft",Sources=len(baseline["snapshot"]["fixed_sources"]),
                            Raw=r["response"]["choices"][0]["message"]["content"],Accepted=r["status"]=="succeeded"))
    history=json.loads((BASE/"regressions/c1-replay/current-models/joint-model.json").read_bytes())["ledgers"]
    for trial in history:
        fixture=trial["fixture"]
        if fixture not in ("experiment","single-output"):continue
        r=read(OUT/"historical-count"/(fixture+".json.gz"))
        samples.append(dict(ID=fixture,Contract=trial["ledger"]["result_schema_ref"]["key"],
                            Sources=len(trial["snapshot"]["fixed_sources"]),
                            Raw=r["response"]["choices"][0]["message"]["content"],Accepted=False))
    with tempfile.TemporaryDirectory() as folder:
        tmp=Path(folder)
        (tmp/"samples.json").write_text(json.dumps(samples))
        driver=tmp/"flash_test.go"
        driver.write_text(PROBE)
        virtual=ROOT/"internal/agentruntime/flash_external_check_test.go"
        overlay=tmp/"overlay.json"
        overlay.write_text(json.dumps({"Replace":{str(virtual):str(driver)}}))
        subprocess.run(["go","test","-count=1","-overlay",str(overlay),"-run","^TestFlashStoredResponses$","./internal/agentruntime"],
                       cwd=ROOT,env=dict(os.environ,AEGIS_FLASH_PROBE=str(tmp/"samples.json")),check=True)
    print("PASS production result validator: 80 paired trials and two known count replies")


if __name__=="__main__":
    main()
