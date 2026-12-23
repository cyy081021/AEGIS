package exportcheck

import (
	"strings"
	"testing"
)

func TestExtractAssetsFromMaterialQueryBatchTreeSymbolsRead(t *testing.T) {
	batchJSON := []byte(`{
		"operation": "batch",
		"results": [
			{
				"operation": "tree",
				"prefix": "wp-content/plugins/",
				"entries": [
					{"kind": "dir", "path": "wp-content/plugins/acme-editorial-notes/", "file_count": 2, "bytes": 4200},
					{"kind": "file", "path": "wp-content/plugins/README.md", "bytes": 512}
				]
			},
			{
				"operation": "symbols",
				"entries": [
					{"kind": "route", "name": "wp_ajax_acme_export_config", "path": "wp-content/plugins/acme-editorial-notes/acme-editorial-notes.php", "line": 122, "preview": "add_action('wp_ajax_acme_export_config', 'acme_handle_export_config');"},
					{"kind": "route", "name": "acme-notes/v1", "path": "wp-content/plugins/acme-editorial-notes/acme-editorial-notes.php", "line": 71, "preview": "register_rest_route('acme-notes/v1', '/notes/(?P<id>\\d+)'"},
					{"kind": "auth_guard", "name": "permission_callback", "path": "wp-content/plugins/acme-editorial-notes/acme-editorial-notes.php", "line": 74, "preview": "'permission_callback' => 'read_note_permissions_check'"}
				]
			},
			{
				"operation": "read",
				"path": "wp-includes/version.php",
				"status": "ok",
				"start_line": 1,
				"end_line": 40,
				"total_lines": 40
			}
		]
	}`)

	assets := extractAssetsFromMaterialQuery(batchJSON)
	byKey := map[string]extractedAsset{}
	for _, a := range assets {
		byKey[a.Key] = a
	}
	if _, ok := byKey["dir:wp-content/plugins/acme-editorial-notes"]; !ok {
		t.Fatalf("expected plugin directory component, got %+v", assets)
	}
	if doc, ok := byKey["doc:wp-content/plugins/README.md"]; !ok || doc.Kind != "document" {
		t.Fatalf("expected README document node, got %+v", byKey)
	}
	route1, ok := byKey["route:wp_ajax_acme_export_config"]
	if !ok || route1.ParentKey != "file:wp-content/plugins/acme-editorial-notes/acme-editorial-notes.php" || route1.EdgeKind != "contains" {
		t.Fatalf("expected ajax route linked to file, got %+v", route1)
	}
	if _, ok := byKey["route:acme-notes/v1"]; !ok {
		t.Fatalf("expected REST route component, got %+v", byKey)
	}
	if _, ok := byKey["file:wp-includes/version.php"]; !ok {
		t.Fatalf("expected read PHP file component, got %+v", byKey)
	}
}

func TestExtractHTTPFactCanonicalizesEndpointsAndSummarizesMatrix(t *testing.T) {
	matrixStdout := []byte(`{
		"url": "http://127.0.0.1:18080/wp-admin/admin-ajax.php?action=acme_export_config&_wpnonce=deadbeef",
		"method": "POST",
		"same_status": false,
		"same_body": false,
		"identities": {
			"anon": {"status": 400, "body_bytes": 1},
			"subscriber": {"status": 200, "body_bytes": 206},
			"editor": {"status": 200, "body_bytes": 206},
			"admin": {"status": 200, "body_bytes": 206}
		}
	}`)
	fact, ok := extractHTTPFact(7, matrixStdout)
	if !ok {
		t.Fatal("expected HTTP matrix fact extraction to succeed")
	}
	if fact.EndpointKey != "endpoint:POST /wp-admin/admin-ajax.php?action=acme_export_config" {
		t.Fatalf("unexpected canonical endpoint key: %q", fact.EndpointKey)
	}
	if !strings.Contains(fact.EndpointLabel, "admin=200, anon=400, editor=200, subscriber=200") {
		t.Fatalf("expected deterministic sorted identity matrix summary, got %q", fact.EndpointLabel)
	}
	if fact.FactKey != "probe:obs:7" {
		t.Fatalf("unexpected fact key: %q", fact.FactKey)
	}

	probeStdout := []byte(`{"url":"http://127.0.0.1:18080/wp-json/acme-notes/v1/notes/1","method":"GET","status":200,"body_bytes":220}`)
	single, ok := extractHTTPFact(12, probeStdout)
	if !ok || single.EndpointKey != "endpoint:GET /wp-json/acme-notes/v1/notes/1" || !strings.Contains(single.EndpointLabel, "HTTP 200 (220B)") {
		t.Fatalf("unexpected single probe fact: %+v", single)
	}

	// POST form-body action= extraction (WordPress admin-ajax.php style).
	formStdout := []byte(`{"url":"http://127.0.0.1:18080/wp-admin/admin-ajax.php","method":"POST","status":200,"body_bytes":206}`)
	formReq := []byte(`{"method":"POST","path":"/wp-admin/admin-ajax.php","body":"action=acme_export_config&format=json"}`)
	formFact, ok := extractHTTPFact(15, formStdout, formReq)
	if !ok || formFact.EndpointKey != "endpoint:POST /wp-admin/admin-ajax.php?action=acme_export_config" {
		t.Fatalf("expected POST form body action= in canonical endpoint key, got %+v", formFact)
	}
}

func TestExtractAssetsFromReadContentExtractsRoutesAndContainsEdges(t *testing.T) {
	readJSON := []byte(`{
		"operation": "read",
		"path": "wp-content/plugins/acme/acme.php",
		"status": "ok",
		"start_line": 70,
		"end_line": 125,
		"total_lines": 130,
		"content": "register_rest_route('acme-notes/v1', '/notes/(?P<id>\\d+)', $args);\nadd_action('wp_ajax_acme_export_config', 'acme_handle_export_config');\n"
	}`)
	assets := extractAssetsFromMaterialQuery(readJSON)
	byKey := map[string]extractedAsset{}
	for _, a := range assets {
		byKey[a.Key] = a
	}
	r1, ok1 := byKey["route:register_rest_route:acme-notes/v1"]
	r2, ok2 := byKey["route:add_action:wp_ajax_acme_export_config"]
	if !ok1 || !ok2 {
		t.Fatalf("expected routes extracted directly from read content, got %+v", assets)
	}
	if r1.ParentKey != "file:wp-content/plugins/acme/acme.php" || r1.EdgeKind != "contains" {
		t.Fatalf("expected contains edge from read file to route, got %+v", r1)
	}
	if r2.ParentKey != "file:wp-content/plugins/acme/acme.php" || r2.EdgeKind != "contains" {
		t.Fatalf("expected contains edge from read file to ajax route, got %+v", r2)
	}
}
