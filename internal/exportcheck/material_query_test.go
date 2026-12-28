package exportcheck

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/workflow"
)

func queryZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, e := w.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write([]byte(body)); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func TestMaterialQueryReadsActualPinnedLines(t *testing.T) {
	raw := queryZip(t, map[string]string{"src/a.php": "first\nsecond\nthird\n", "asset.bin": "\x00\xff"})
	for _, q := range []materialQueryArgs{{Op: "list"}, {Op: "search", Query: "second"}, {Op: "read", Path: "src/a.php", StartLine: 2, MaxLines: 1}} {
		got, e := querySourceArchive(context.Background(), raw, workflow.SHA256(string(raw)), q)
		if e != nil {
			t.Fatal(e)
		}
		var result map[string]any
		if e = json.Unmarshal(got, &result); e != nil {
			t.Fatal(e)
		}
		if q.Op == "read" && (result["content"] != "second\n" || result["next_line"] != float64(3)) {
			t.Fatal(string(got))
		}
		if q.Op == "search" && (result["total"] != float64(1) || result["skipped_nontext"] != float64(1)) {
			t.Fatal(string(got))
		}
	}
	if _, e := querySourceArchive(context.Background(), raw, "x", materialQueryArgs{Op: "read", Path: "../secret", StartLine: 1, MaxLines: 1}); e == nil {
		t.Fatal("escaped snapshot")
	}
	bad := queryZip(t, map[string]string{"../escape": "data"})
	if _, e := querySourceArchive(context.Background(), bad, "x", materialQueryArgs{Op: "list"}); e == nil {
		t.Fatal("accepted traversal entry")
	}
}

func TestMaterialQueryTreeSummarizesAndPaginates(t *testing.T) {
	files := map[string]string{
		"index.php":                                     "<?php\n",
		"wp-admin/admin.php":                            strings.Repeat("a", 120),
		"wp-admin/includes/ajax-actions.php":            strings.Repeat("b", 280),
		"wp-includes/user.php":                          strings.Repeat("c", 50),
		"wp-includes/rest-api/class-wp-rest-server.php": strings.Repeat("d", 400),
	}
	raw := queryZip(t, files)
	sha := workflow.SHA256(string(raw))

	got, err := querySourceArchive(context.Background(), raw, sha, materialQueryArgs{Op: "tree"})
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		Prefix       string `json:"prefix"`
		Total        int    `json:"total"`
		FilesInScope int    `json:"files_in_scope"`
		NextOffset   *int   `json:"next_offset"`
		Entries      []struct {
			Kind      string `json:"kind"`
			Path      string `json:"path"`
			FileCount int    `json:"file_count"`
			Bytes     uint64 `json:"bytes"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(got, &root); err != nil {
		t.Fatal(err)
	}
	if root.Prefix != "" || root.Total != 3 || root.FilesInScope != 5 || root.NextOffset != nil || len(root.Entries) != 3 {
		t.Fatalf("unexpected root tree: %s", got)
	}
	if root.Entries[0].Kind != "dir" || root.Entries[0].Path != "wp-admin/" || root.Entries[0].FileCount != 2 || root.Entries[0].Bytes != 400 {
		t.Fatalf("unexpected wp-admin summary: %+v", root.Entries[0])
	}
	if root.Entries[1].Kind != "dir" || root.Entries[1].Path != "wp-includes/" || root.Entries[1].FileCount != 2 || root.Entries[1].Bytes != 450 {
		t.Fatalf("unexpected wp-includes summary: %+v", root.Entries[1])
	}
	if root.Entries[2].Kind != "file" || root.Entries[2].Path != "index.php" || root.Entries[2].Bytes != 6 {
		t.Fatalf("unexpected root file: %+v", root.Entries[2])
	}

	// Prefix without trailing slash normalizes to directory prefix.
	subRaw, err := querySourceArchive(context.Background(), raw, sha, materialQueryArgs{Op: "tree", Prefix: "wp-includes"})
	if err != nil {
		t.Fatal(err)
	}
	var sub struct {
		Prefix       string `json:"prefix"`
		Total        int    `json:"total"`
		FilesInScope int    `json:"files_in_scope"`
		Entries      []struct {
			Kind string `json:"kind"`
			Path string `json:"path"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(subRaw, &sub); err != nil {
		t.Fatal(err)
	}
	if sub.Prefix != "wp-includes/" || sub.Total != 2 || sub.FilesInScope != 2 ||
		sub.Entries[0].Kind != "dir" || sub.Entries[0].Path != "wp-includes/rest-api/" ||
		sub.Entries[1].Kind != "file" || sub.Entries[1].Path != "wp-includes/user.php" {
		t.Fatalf("unexpected subtree: %s", subRaw)
	}

	// Pagination across >50 immediate entries.
	many := map[string]string{}
	for i := 0; i < 65; i++ {
		many[fmt.Sprintf("dir-%02d/file.php", i)] = "x"
	}
	manyZip := queryZip(t, many)
	page1Raw, err := querySourceArchive(context.Background(), manyZip, workflow.SHA256(string(manyZip)), materialQueryArgs{Op: "tree"})
	if err != nil {
		t.Fatal(err)
	}
	var page1 struct {
		Total      int   `json:"total"`
		NextOffset *int  `json:"next_offset"`
		Entries    []any `json:"entries"`
	}
	if err := json.Unmarshal(page1Raw, &page1); err != nil {
		t.Fatal(err)
	}
	if page1.Total != 65 || len(page1.Entries) != 50 || page1.NextOffset == nil || *page1.NextOffset != 50 {
		t.Fatalf("unexpected page 1: %s", page1Raw)
	}
	page2Raw, err := querySourceArchive(context.Background(), manyZip, workflow.SHA256(string(manyZip)), materialQueryArgs{Op: "tree", Offset: 50})
	if err != nil {
		t.Fatal(err)
	}
	var page2 struct {
		NextOffset *int  `json:"next_offset"`
		Entries    []any `json:"entries"`
	}
	if err := json.Unmarshal(page2Raw, &page2); err != nil {
		t.Fatal(err)
	}
	if len(page2.Entries) != 15 || page2.NextOffset != nil {
		t.Fatalf("unexpected page 2: %s", page2Raw)
	}
}

func TestMaterialQueryReadWiderBoundStaysWithinJSONCap(t *testing.T) {
	line := strings.Repeat("a", 99) + "\n" // 100 bytes/line
	body := strings.Repeat(line, 130)      // 13,000 bytes
	raw := queryZip(t, map[string]string{"big.php": body})
	got, err := querySourceArchive(context.Background(), raw, workflow.SHA256(string(raw)), materialQueryArgs{Op: "read", Path: "big.php", StartLine: 1, MaxLines: 150})
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		EndLine  int    `json:"end_line"`
		NextLine *int   `json:"next_line"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(got, &res); err != nil {
		t.Fatal(err)
	}
	if res.EndLine != 122 || len(res.Content) != 12200 || res.NextLine == nil || *res.NextLine != 123 {
		t.Fatalf("unexpected wider read result: end=%d bytes=%d next=%v", res.EndLine, len(res.Content), res.NextLine)
	}
	// Escaping-heavy line must still fit well inside 32 KiB JSON bound.
	heavy := strings.Repeat(strings.Repeat("<", 100)+"\n", 60)
	heavyRaw := queryZip(t, map[string]string{"heavy.php": heavy})
	heavyOut, err := querySourceArchive(context.Background(), heavyRaw, workflow.SHA256(string(heavyRaw)), materialQueryArgs{Op: "read", Path: "heavy.php", StartLine: 1, MaxLines: 60})
	if err != nil {
		t.Fatalf("escaping-heavy read exceeded JSON bound: %v", err)
	}
	if len(heavyOut) > 32768 {
		t.Fatalf("output exceeded 32768: %d", len(heavyOut))
	}
}

func TestMaterialQueryArgumentBoundary(t *testing.T) {
	for _, raw := range []string{`{"op":"read","path":"a","command":"whoami"}`, `{"op":"search","query":""}`, `{"op":"read","path":"a","max_lines":2001}`, `{"op":"read","path":"a","max_lines":-1}`, `{"op":"list","path":"a"}`, `{"op":"tree","path":"a"}`, `{"op":"tree","query":"foo"}`} {
		var args map[string]json.RawMessage
		json.Unmarshal([]byte(raw), &args)
		if _, _, e := decodeMaterialQuery(args); e == nil {
			t.Fatal(raw)
		}
	}
	var clampArgs map[string]json.RawMessage
	json.Unmarshal([]byte(`{"op":"read","path":"a","max_lines":250}`), &clampArgs)
	if q, _, err := decodeMaterialQuery(clampArgs); err != nil || q.MaxLines != 200 {
		t.Fatalf("expected max_lines=250 to clamp to 200, got %+v %v", q, err)
	}
	var good map[string]json.RawMessage
	json.Unmarshal([]byte(`{"op":"tree","prefix":"wp-includes/","offset":0}`), &good)
	if q, _, err := decodeMaterialQuery(good); err != nil || q.Op != "tree" || q.Prefix != "wp-includes/" {
		t.Fatalf("valid tree rejected: %+v %v", q, err)
	}
	var badRegex map[string]json.RawMessage
	json.Unmarshal([]byte(`{"op":"regex_search","query":"[unclosed"}`), &badRegex)
	if _, _, err := decodeMaterialQuery(badRegex); err == nil {
		t.Fatal("invalid regex was accepted")
	}
}

func TestMaterialQueryRegexSearchAndSymbols(t *testing.T) {
	php := strings.Join([]string{
		"<?php",
		"class WP_REST_Posts_Controller {",
		"    public function register_routes() {",
		"        register_rest_route('wp/v2', '/posts/(?P<id>[\\d]+)', array(",
		"            'permission_callback' => array($this, 'get_item_permissions_check'),",
		"        ));",
		"    }",
		"    public function get_item_permissions_check($request) {",
		"        return current_user_can('read_private_posts');",
		"    }",
		"}",
		"add_action('wp_ajax_nopriv_heartbeat', 'wp_ajax_nopriv_heartbeat');",
	}, "\n") + "\n"
	raw := queryZip(t, map[string]string{
		"wp-includes/rest-api/endpoints/class-wp-rest-posts-controller.php": php,
		"asset.bin": "\x00\x01\xff",
	})
	sha := workflow.SHA256(string(raw))

	// regex_search finds wp_ajax_nopriv_heartbeat with RE2.
	rxOut, err := querySourceArchive(context.Background(), raw, sha, materialQueryArgs{
		Op: "regex_search", Prefix: "wp-includes/", Query: `wp_ajax_(nopriv_)?[a-z]+`,
	})
	if err != nil {
		t.Fatal(err)
	}
	var rxRes struct {
		Total   int `json:"total"`
		Entries []struct {
			Line    int    `json:"line"`
			Preview string `json:"preview"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(rxOut, &rxRes); err != nil {
		t.Fatal(err)
	}
	if rxRes.Total != 1 || rxRes.Entries[0].Line != 12 {
		t.Fatalf("unexpected regex_search result: %s", rxOut)
	}

	// symbols extracts class, functions, routes, and auth_guards cleanly.
	symOut, err := querySourceArchive(context.Background(), raw, sha, materialQueryArgs{
		Op: "symbols", Prefix: "wp-includes/",
	})
	if err != nil {
		t.Fatal(err)
	}
	var symRes struct {
		Total   int `json:"total"`
		Entries []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
			Line int    `json:"line"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(symOut, &symRes); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, e := range symRes.Entries {
		kinds[e.Kind]++
	}
	if kinds["class"] != 1 || kinds["function"] != 2 || kinds["route"] != 2 || kinds["auth_guard"] != 2 {
		t.Fatalf("unexpected symbol breakdown %+v: %s", kinds, symOut)
	}

	// symbols query filter narrows to auth_guard only.
	authOut, err := querySourceArchive(context.Background(), raw, sha, materialQueryArgs{
		Op: "symbols", Prefix: "wp-includes/", Query: "auth_guard",
	})
	if err != nil {
		t.Fatal(err)
	}
	var authRes struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal(authOut, &authRes); err != nil || authRes.Total != 2 {
		t.Fatalf("expected 2 auth_guard symbols, got: %s", authOut)
	}
}

func TestMaterialQueryBatchExecutesAndEnforcesBoundaries(t *testing.T) {
	php := strings.Join([]string{
		"<?php",
		"class ACME_Notes_API {",
		"    public function register_routes() {",
		"        register_rest_route('acme/v1', '/notes/(?P<id>\\d+)', array(",
		"            'permission_callback' => 'is_user_logged_in',",
		"        ));",
		"    }",
		"}",
		"add_action('wp_ajax_acme_export', 'acme_export_handler');",
	}, "\n") + "\n"
	raw := queryZip(t, map[string]string{
		"wp-content/plugins/acme/acme.php": php,
		"wp-includes/version.php":          "<?php\n$wp_version = '7.1.5';\n",
	})
	sha := workflow.SHA256(string(raw))

	// Valid 4-op batch: tree + symbols + regex_search + read
	var batchArgs map[string]json.RawMessage
	if err := json.Unmarshal([]byte(`{
		"op": "batch",
		"queries": [
			{"op": "tree", "prefix": ""},
			{"op": "symbols", "prefix": "wp-content/"},
			{"op": "regex_search", "prefix": "wp-content/", "query": "wp_ajax_[a-z_]+"},
			{"op": "read", "path": "wp-includes/version.php", "start_line": 1, "max_lines": 5}
		]
	}`), &batchArgs); err != nil {
		t.Fatal(err)
	}
	q, canonical, err := decodeMaterialQuery(batchArgs)
	if err != nil {
		t.Fatalf("valid batch rejected: %v", err)
	}
	if q.Op != "batch" || len(q.Queries) != 4 || len(canonical) == 0 {
		t.Fatalf("unexpected decoded batch: %+v", q)
	}
	out, err := querySourceArchive(context.Background(), raw, sha, q)
	if err != nil {
		t.Fatalf("batch query failed: %v", err)
	}
	var res struct {
		ArchiveSHA string           `json:"archive_sha256"`
		Operation  string           `json:"operation"`
		Count      int              `json:"count"`
		Results    []map[string]any `json:"results"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	if res.ArchiveSHA != sha || res.Operation != "batch" || res.Count != 4 || len(res.Results) != 4 {
		t.Fatalf("unexpected batch envelope: %s", out)
	}
	if res.Results[0]["operation"] != "tree" || res.Results[0]["total"] != float64(2) {
		t.Fatalf("unexpected batch[0]: %+v", res.Results[0])
	}
	if res.Results[1]["operation"] != "symbols" || res.Results[1]["total"].(float64) < 4 {
		t.Fatalf("unexpected batch[1]: %+v", res.Results[1])
	}
	if res.Results[2]["operation"] != "regex_search" || res.Results[2]["total"] != float64(1) {
		t.Fatalf("unexpected batch[2]: %+v", res.Results[2])
	}
	if res.Results[3]["operation"] != "read" || !strings.Contains(res.Results[3]["content"].(string), "7.1.5") {
		t.Fatalf("unexpected batch[3]: %+v", res.Results[3])
	}

	// Boundary rejections: <2 queries, >6 queries, nested batch, invalid sub-query field, extra top-level field.
	badCases := []string{
		`{"op":"batch","queries":[{"op":"tree"}]}`,
		`{"op":"batch","queries":[{"op":"tree"},{"op":"list"},{"op":"tree"},{"op":"list"},{"op":"tree"},{"op":"list"},{"op":"tree"}]}`,
		`{"op":"batch","queries":[{"op":"tree"},{"op":"batch","queries":[{"op":"tree"},{"op":"list"}]}]}`,
		`{"op":"batch","queries":[{"op":"tree"},{"op":"tree","path":"bad"}]}`,
		`{"op":"batch","prefix":"wp-content/","queries":[{"op":"tree"},{"op":"list"}]}`,
		`{"op":"tree","queries":[{"op":"tree"},{"op":"list"}]}`,
		`{"op":"batch","queries":[null,{"op":"tree"}]}`,
	}
	for _, rawCase := range badCases {
		var args map[string]json.RawMessage
		if err := json.Unmarshal([]byte(rawCase), &args); err != nil {
			t.Fatal(err)
		}
		if _, _, err := decodeMaterialQuery(args); err == nil {
			t.Fatalf("expected batch boundary rejection for %s", rawCase)
		}
	}
}
