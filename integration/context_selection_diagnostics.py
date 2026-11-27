"""Replay raw plans against the production decoder without changing frozen scores."""
import argparse
from collections import Counter
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

from core_c3_packets import read, write

ROOT = Path(__file__).resolve().parents[1]
EXPECTED = {"contract", "selected", "coverage", "read_requests", "decision"}

REPLAY = """
package agentruntime

import (
    "encoding/json"
    "os"
    "testing"
)

func TestFrozenContextSelectionDiagnostic(t *testing.T) {
    var samples []struct {
        ID          string
        Raw         string
        WithoutType string
        Count       int
    }
    data, err := os.ReadFile(os.Getenv("AEGIS_SELECTION_DIAGNOSTIC_INPUT"))
    if err != nil {
        t.Fatal(err)
    }
    if err = json.Unmarshal(data, &samples); err != nil {
        t.Fatal(err)
    }
    pin, _, ok := ResultContract(ContextSelection)
    if !ok {
        t.Fatal("selector contract unavailable")
    }
    type row struct {
        RawAccepted         bool `json:"raw_accepted"`
        WithoutTypeAccepted bool `json:"without_type_accepted"`
    }
    out := map[string]row{}
    for _, s := range samples {
        _, original := validateContractResult(pin, s.Raw, s.Count)
        _, diagnostic := validateContractResult(pin, s.WithoutType, s.Count)
        out[s.ID] = row{original == nil, s.WithoutType != "" && diagnostic == nil}
    }
    data, err = json.Marshal(out)
    if err != nil {
        t.Fatal(err)
    }
    if err = os.WriteFile(os.Getenv("AEGIS_SELECTION_DIAGNOSTIC_OUTPUT"), data, 0600); err != nil {
        t.Fatal(err)
    }
}
"""


def unique_object(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate keys")
    return obj


def trace_samples(folder):
    samples, details = [], {}
    for path in sorted((folder / "cases").glob("*.json.gz")):
        case = read(path)
        ident = f'{case["phase"]}-{case["id"]}'
        receipt = folder / "remote" / f"{ident}.receipt.json"
        details[ident] = {"state": case["selection"]["status"], "phase": case["phase"]}
        if not receipt.exists():
            continue
        actual = read(receipt)["response"].get("response") or {}
        choices = actual.get("choices") or []
        response = choices[0].get("message", {}).get("content") if choices else None
        if not isinstance(response, str):
            continue

        try:
            plan = json.loads(response, object_pairs_hook=unique_object)
        except ValueError:
            plan = None
        obj = plan if isinstance(plan, dict) else {}
        extra, missing = sorted(obj.keys() - EXPECTED), sorted(EXPECTED - obj.keys())
        alternative = ""
        # This counterfactual never feeds a selection or a scorer.
        if extra == ["type"] and not missing:
            alternative = json.dumps(
                {key: val for key, val in obj.items() if key != "type"},
                ensure_ascii=False, separators=(",", ":"),
            )
        coverage = obj.get("coverage")
        details[ident].update(
            root_extra=extra, root_missing=missing,
            coverage_status=coverage.get("status") if isinstance(coverage, dict) else None,
        )
        samples.append(dict(
            ID=ident, Raw=response, WithoutType=alternative,
            Count=len(case["invocation"]["source_refs"]),
        ))
    return samples, details


def replay(samples):
    with TemporaryDirectory(prefix="selector-contract-diagnostic-") as folder:
        temp = Path(folder)
        inputs, output = temp / "cases.json", temp / "results.json"
        driver, overlay = temp / "diagnostic_test.go", temp / "overlay.json"
        inserted = ROOT / "internal/agentruntime/selector_diagnostic_overlay_test.go"
        write(inputs, samples)
        driver.write_text(REPLAY, encoding="utf8", newline="\n")
        write(overlay, {"Replace": {str(inserted): str(driver)}})
        subprocess.run(
            ["go", "test", "-count=1", "-overlay", str(overlay),
             "-run", "^TestFrozenContextSelectionDiagnostic$", "./internal/agentruntime"],
            cwd=ROOT,
            env=dict(os.environ, AEGIS_SELECTION_DIAGNOSTIC_INPUT=str(inputs),
                     AEGIS_SELECTION_DIAGNOSTIC_OUTPUT=str(output)),
            check=True,
        )
        return read(output)


def main(raw, out):
    samples, details = trace_samples(raw)
    counterfactual = replay(samples)
    result = {}
    for phase in ("history", "holdout"):
        members = {key: val for key, val in details.items() if val["phase"] == phase}
        bad = {key: val for key, val in members.items() if val["state"] == "invalid_output"}
        result[phase] = dict(
            terminal_states=dict(Counter(val["state"] for val in members.values())),
            extra_type_in_invalid_output=sum(val.get("root_extra") == ["type"] for val in bad.values()),
            decoder_accepts_without_type=sum(
                counterfactual.get(key, {}).get("without_type_accepted", False) for key in bad
            ),
            raw_decoder_accepted_terminal_invalid=[
                key for key in bad if counterfactual.get(key, {}).get("raw_accepted")
            ],
        )
    write(out, dict(
        scope="offline decoder counterfactual only; no accepted or published result changed",
        by_phase=result,
        cases={key: dict(val, **counterfactual.get(key, {})) for key, val in details.items()},
    ))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--raw", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    main(args.raw, args.out)
