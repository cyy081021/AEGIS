package workflow

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const typedSourceType = "context.source_binding@2"
const typedApprovalType = "workflow.approval@1"
const typedResultType = "analysis.accepted_result_ref@1"

type typedMember struct {
	SnapshotID int64                        `json:"snapshot_id,string"`
	Ordinal    int                          `json:"ordinal"`
	Identity   contextmanager.FixedSourceV2 `json:"identity"`
}

type typedComparison struct {
	Label    string `json:"label"`
	Expected int    `json:"expected"`
	Observed int    `json:"observed"`
}

type typedExecutor func(contextmanager.FixedSnapshot, map[string]json.RawMessage) (map[string]any, error)

// This registry handles synchronous, side-effect-free computations. Human
// decisions and Invocation admission continue through their own services.
func typedPureHandlers() map[string]typedExecutor {
	return map[string]typedExecutor{
		"source.verify@1":              verifyTypedSource,
		"inventory.compare@1":          compareInventory,
		"inventory.normalize_record@1": forwardTyped("comparison", "item"),
		"inventory.present@1":          forwardTyped("item", "report"),
	}
}

func typedSourceText(snap contextmanager.FixedSnapshot, member typedMember) (string, error) {
	if member.SnapshotID != snap.ID || member.Ordinal < 1 || member.Ordinal > len(snap.TypedSources) {
		return "", platform.Reason(platform.ErrConflict, "typed_source_binding_changed")
	}
	item := snap.TypedSources[member.Ordinal-1]
	_, expected, err := canonical(item.FixedSourceV2)
	if err != nil {
		return "", err
	}
	_, actual, err := canonical(member.Identity)
	if err != nil {
		return "", err
	}
	if expected != actual || item.Content == "" || SHA256(item.Content) != item.ExcerptSHA256 {
		return "", platform.Reason(platform.ErrConflict, "typed_source_integrity")
	}
	return item.Content, nil
}

func verifyTypedSource(snap contextmanager.FixedSnapshot, inputs map[string]json.RawMessage) (map[string]any, error) {
	var member typedMember
	if err := json.Unmarshal(inputs["source"], &member); err != nil {
		return nil, platform.ErrInvalid
	}
	if _, err := typedSourceText(snap, member); err != nil {
		return nil, err
	}
	return map[string]any{"fixed_source": member}, nil
}

func forwardTyped(in, out string) typedExecutor {
	return func(_ contextmanager.FixedSnapshot, inputs map[string]json.RawMessage) (map[string]any, error) {
		if !json.Valid(inputs[in]) || string(inputs[in]) == "null" {
			return nil, platform.ErrInvalid
		}
		return map[string]any{out: inputs[in]}, nil
	}
}

// Inventory v1 accepts the inventory verification profile's small manual and
// count record. No inventory format enters the public graph or step state.
var inventoryExpected = regexp.MustCompile(`(?i)\bexpected count for the ([a-z][a-z0-9_-]*) sample is ([a-z]+|[0-9]+)\b`)

func compareInventory(snap contextmanager.FixedSnapshot, inputs map[string]json.RawMessage) (map[string]any, error) {
	read := func(key string) (string, error) {
		var m typedMember
		if err := json.Unmarshal(inputs[key], &m); err != nil {
			return "", platform.ErrInvalid
		}
		return typedSourceText(snap, m)
	}
	reference, err := read("reference")
	if err != nil {
		return nil, err
	}
	observed, err := read("observed")
	if err != nil {
		return nil, err
	}
	matches := inventoryExpected.FindAllStringSubmatch(reference, 2)
	if len(matches) != 1 {
		return nil, platform.Reason(platform.ErrInvalid, "inventory_expected_count_unavailable")
	}
	expected := matches[0]
	num, err := strconv.Atoi(expected[2])
	if err != nil {
		small := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen", "twenty"}
		num = -1
		for i, label := range small {
			if label == expected[2] {
				num = i
				break
			}
		}
	}
	var record struct {
		Label string `json:"label"`
		Count *int   `json:"observed_count"`
	}
	if err = json.Unmarshal([]byte(observed), &record); err != nil || record.Label != expected[1] || record.Count == nil || *record.Count < 0 || num < 0 {
		return nil, platform.Reason(platform.ErrInvalid, "inventory_observed_count_invalid")
	}
	comparison := typedComparison{Label: record.Label, Expected: num, Observed: *record.Count}
	return map[string]any{"matches": num == *record.Count, "comparison": comparison}, nil
}

func checkTypedOutput(step TypedStep, values map[string]any) error {
	if len(step.Outputs) != len(values) {
		return platform.ErrInvalid
	}
	for name, kind := range step.Outputs {
		value, ok := values[name]
		if !ok || value == nil {
			return platform.ErrInvalid
		}
		if kind == "primitive.boolean@1" {
			if _, ok = value.(bool); !ok {
				return fmt.Errorf("output %s requires boolean: %w", name, platform.ErrInvalid)
			}
		}
	}
	return nil
}
