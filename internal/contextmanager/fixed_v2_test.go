package contextmanager

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestFixedV2ExplicitRangeAndOptionalLedger(t *testing.T) {
	sha := strings.Repeat("a", 64)
	pin := FixedSourceV2{Kind: "material", ID: 1, Version: 1, Origin: "explicit", Role: "manual", Representation: "original_excerpt", OriginalSHA256: sha, ExcerptSHA256: sha, Range: &ByteRange{0, 3}}
	other := pin
	other.Role = "appendix"
	q := PinRequestV2{ContractVersion: 2, Sources: []FixedSourceV2{pin, other}, OptionalRoles: []string{"appendix"}}
	if opts, err := q.validate(); err != nil || !opts["appendix"] || opts["manual"] {
		t.Fatal(opts, err)
	}
	for _, bad := range [][]string{{"other"}, {"manual", "appendix"}, {"appendix", "appendix"}} {
		q.OptionalRoles = bad
		if _, err := q.validate(); err == nil {
			t.Fatalf("invalid optional roles %q accepted", bad)
		}
	}
	q.OptionalRoles = nil
	wire, _ := json.Marshal(q)
	for _, bad := range [][2]string{{`"start":0,`, ""}, {`"start":0`, `"start":null`}, {`"id":"1"`, `"id":"01"`}, {`"origin":"explicit"`, `"origin":"explicit","content":"forged"`}} {
		var q PinRequestV2
		if err := json.Unmarshal(bytes.ReplaceAll(wire, []byte(bad[0]), []byte(bad[1])), &q); err == nil {
			t.Fatalf("accepted invalid source %s", bad[1])
		}
	}
	first := []ResolvedFixedSource{{FixedSourceV2: pin, Content: "文"}}
	before, _ := typedDigest(1, 2, "reader", 0, first)
	first[0].Optional = true
	after, _ := typedDigest(1, 2, "reader", 0, first)
	if before == after {
		t.Fatal("optional status not authenticated by snapshot digest")
	}
}
func TestFixedV2BoundedRangeReadsAllBytes(t *testing.T) {
	interval := ByteRange{3, 6}
	w := fixedRangeWriter{interval: &interval}
	for _, chunk := range [][]byte{[]byte("abc"), {0xe4, 0xb8}, {0xad}, bytes.Repeat([]byte("a"), 1<<20), {0xff}} {
		if n, e := w.Write(chunk); e != nil || n != len(chunk) {
			t.Fatal(n, e)
		}
	}
	if w.value.String() != "中" || !w.text.binary || w.offset != 1<<20+7 {
		t.Fatal(w.offset, w.value.String(), w.text.binary)
	}
}
func TestFixedV2SelectedRequiresMatchingReceiptBytes(t *testing.T) {
	s := ResolvedFixedSource{FixedSourceV2: FixedSourceV2{ID: 1, OriginalSHA256: "x", Range: &ByteRange{3, 6}}, Content: "中"}
	hit := selectedPassage{Pin: Pin{Material: 1, SHA: "x", Start: 1, End: 6}, Selected: true, Content: "ab中"}
	if !containsSelected([]selectedPassage{hit}, s) {
		t.Fatal("valid selected range")
	}
	hit.Selected = false
	if containsSelected([]selectedPassage{hit}, s) {
		t.Fatal("unselected candidate")
	}
	hit.Selected = true
	hit.Content = "ab文"
	if containsSelected([]selectedPassage{hit}, s) {
		t.Fatal("different selected bytes")
	}
}
