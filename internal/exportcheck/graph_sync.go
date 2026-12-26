package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

const (
	maxAssetNodesPerAction = 24
	maxSyncArtifactBytes   = 128 << 10
)

type extractedAsset struct {
	Kind      string // "component" or "document"
	Key       string
	Label     string
	ParentKey string // optional asset component key for "contains" edge
	EdgeKind  string // default "contains"
}

type extractedHTTPFact struct {
	EndpointKey   string
	EndpointLabel string
	FactKey       string
	FactLabel     string
}

func isDocumentPath(p string) bool {
	low := strings.ToLower(strings.TrimSpace(p))
	return strings.HasSuffix(low, ".md") ||
		strings.HasSuffix(low, ".txt") ||
		strings.HasSuffix(low, ".rst") ||
		strings.Contains(low, "readme") ||
		strings.Contains(low, "license") ||
		strings.Contains(low, "changelog")
}

// extractAssetsFromMaterialQuery parses a materialized material-query@1 JSON
// output (tree, symbols, read, or batch) into bounded, deterministic asset
// graph descriptors. Pure function; never executes target code.
func extractAssetsFromMaterialQuery(raw []byte) []extractedAsset {
	var top map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &top) != nil {
		return nil
	}
	var op string
	_ = json.Unmarshal(top["operation"], &op)

	var out []extractedAsset
	seen := map[string]bool{}
	add := func(item extractedAsset) {
		if len(out) >= maxAssetNodesPerAction || item.Key == "" || item.Label == "" {
			return
		}
		if seen[item.Key] {
			return
		}
		seen[item.Key] = true
		out = append(out, item)
	}

	var walk func(obj map[string]json.RawMessage)
	walk = func(obj map[string]json.RawMessage) {
		var subOp string
		_ = json.Unmarshal(obj["operation"], &subOp)
		switch subOp {
		case "batch":
			var results []map[string]json.RawMessage
			if json.Unmarshal(obj["results"], &results) == nil {
				for _, res := range results {
					walk(res)
				}
			}
		case "symbols":
			var entries []struct {
				Kind    string `json:"kind"`
				Name    string `json:"name"`
				Path    string `json:"path"`
				Line    int    `json:"line"`
				Preview string `json:"preview"`
			}
			if json.Unmarshal(obj["entries"], &entries) != nil {
				return
			}
			// Prioritize routes first so they are never crowded out by file/guard noise.
			for _, e := range entries {
				if e.Kind != "route" || strings.TrimSpace(e.Name) == "" {
					continue
				}
				fileKey := ""
				if strings.TrimSpace(e.Path) != "" {
					fileKey = "file:" + strings.TrimSpace(e.Path)
					add(extractedAsset{
						Kind:  "component",
						Key:   fileKey,
						Label: fmt.Sprintf("%s [static: routes/symbols]", strings.TrimSpace(e.Path)),
					})
				}
				label := fmt.Sprintf("route %s (%s:%d)", strings.TrimSpace(e.Name), strings.TrimSpace(e.Path), e.Line)
				if prev := strings.TrimSpace(e.Preview); prev != "" {
					label += " — " + prev
				}
				add(extractedAsset{
					Kind:      "component",
					Key:       "route:" + strings.TrimSpace(e.Name),
					Label:     label,
					ParentKey: fileKey,
					EdgeKind:  "contains",
				})
			}
			for _, e := range entries {
				if e.Kind != "auth_guard" || strings.TrimSpace(e.Path) == "" {
					continue
				}
				fileKey := "file:" + strings.TrimSpace(e.Path)
				add(extractedAsset{
					Kind:  "component",
					Key:   fileKey,
					Label: fmt.Sprintf("%s [static: auth_guard %s at L%d]", strings.TrimSpace(e.Path), strings.TrimSpace(e.Name), e.Line),
				})
			}
		case "tree":
			var entries []struct {
				Kind      string `json:"kind"`
				Path      string `json:"path"`
				FileCount int    `json:"file_count"`
				Bytes     uint64 `json:"bytes"`
			}
			if json.Unmarshal(obj["entries"], &entries) != nil {
				return
			}
			for _, e := range entries {
				p := strings.TrimSpace(e.Path)
				if p == "" {
					continue
				}
				if e.Kind == "dir" {
					add(extractedAsset{
						Kind:  "component",
						Key:   "dir:" + strings.TrimSuffix(p, "/"),
						Label: fmt.Sprintf("directory %s (%d files, %d bytes)", p, e.FileCount, e.Bytes),
					})
				} else if e.Kind == "file" && isDocumentPath(p) {
					add(extractedAsset{
						Kind:  "document",
						Key:   "doc:" + p,
						Label: fmt.Sprintf("document %s (%d bytes)", p, e.Bytes),
					})
				}
			}
		case "elf_inspect":
			var p, arch, nx, relro, canary string
			var sinks []string
			_ = json.Unmarshal(obj["path"], &p)
			_ = json.Unmarshal(obj["machine"], &arch)
			_ = json.Unmarshal(obj["nx"], &nx)
			_ = json.Unmarshal(obj["relro"], &relro)
			_ = json.Unmarshal(obj["canary"], &canary)
			_ = json.Unmarshal(obj["dangerous_imports"], &sinks)
			p = strings.TrimSpace(p)
			if p != "" {
				binKey := "binary:" + p
				add(extractedAsset{
					Kind:  "component",
					Key:   binKey,
					Label: fmt.Sprintf("ELF %s (%s, nx=%s, relro=%s, canary=%s)", p, arch, nx, relro, canary),
				})
				for _, s := range sinks {
					s = strings.TrimSpace(s)
					if s == "" {
						continue
					}
					add(extractedAsset{
						Kind:      "component",
						Key:       "sink:" + p + ":" + s,
						Label:     fmt.Sprintf("dangerous ELF import %s (%s)", s, p),
						ParentKey: binKey,
						EdgeKind:  "contains",
					})
				}
			}
		case "elf_plt_xrefs":
			var p string
			var entries []struct {
				Caller      string `json:"caller"`
				CallerRange string `json:"caller_range"`
				Base        string `json:"base"`
				Tag         string `json:"tag"`
			}
			_ = json.Unmarshal(obj["path"], &p)
			_ = json.Unmarshal(obj["entries"], &entries)
			p = strings.TrimSpace(p)
			if p != "" {
				for _, e := range entries {
					if !strings.HasPrefix(e.Tag, "sink:") || strings.TrimSpace(e.Caller) == "" || strings.TrimSpace(e.Base) == "" {
						continue
					}
					fnKey := "func:" + p + ":" + strings.TrimSpace(e.Caller)
					lbl := fmt.Sprintf("ELF function %s (%s)", strings.TrimSpace(e.Caller), p)
					if e.CallerRange != "" {
						lbl = fmt.Sprintf("ELF function %s [%s] (%s)", strings.TrimSpace(e.Caller), e.CallerRange, p)
					}
					add(extractedAsset{
						Kind:      "component",
						Key:       fnKey,
						Label:     lbl,
						ParentKey: "binary:" + p,
						EdgeKind:  "contains",
					})
					add(extractedAsset{
						Kind:      "component",
						Key:       "sink:" + p + ":" + strings.TrimSpace(e.Base),
						Label:     fmt.Sprintf("dangerous ELF sink %s called by %s (%s)", strings.TrimSpace(e.Base), strings.TrimSpace(e.Caller), p),
						ParentKey: fnKey,
						EdgeKind:  "depends_on",
					})
				}
			}
		case "elf_disasm":
			var p, target string
			var callees []struct {
				Name string `json:"name"`
				Base string `json:"base"`
				Tag  string `json:"tag"`
			}
			_ = json.Unmarshal(obj["path"], &p)
			_ = json.Unmarshal(obj["target"], &target)
			_ = json.Unmarshal(obj["callees"], &callees)
			p = strings.TrimSpace(p)
			target = strings.TrimSpace(target)
			if p != "" && target != "" {
				fnKey := "func:" + p + ":" + target
				add(extractedAsset{
					Kind:      "component",
					Key:       fnKey,
					Label:     fmt.Sprintf("ELF function %s (%s)", target, p),
					ParentKey: "binary:" + p,
					EdgeKind:  "contains",
				})
				for _, c := range callees {
					if !strings.HasPrefix(c.Tag, "sink:") || strings.TrimSpace(c.Base) == "" {
						continue
					}
					add(extractedAsset{
						Kind:      "component",
						Key:       "sink:" + p + ":" + strings.TrimSpace(c.Base),
						Label:     fmt.Sprintf("dangerous ELF sink %s called by %s (%s)", strings.TrimSpace(c.Base), target, p),
						ParentKey: fnKey,
						EdgeKind:  "depends_on",
					})
				}
			}
		case "pe_inspect":
			var p, arch, peFmt string
			var aslr, depNX, cfg, managed bool
			var sinks []string
			_ = json.Unmarshal(obj["path"], &p)
			_ = json.Unmarshal(obj["machine"], &arch)
			_ = json.Unmarshal(obj["pe_format"], &peFmt)
			_ = json.Unmarshal(obj["aslr"], &aslr)
			_ = json.Unmarshal(obj["dep_nx"], &depNX)
			_ = json.Unmarshal(obj["cfg"], &cfg)
			_ = json.Unmarshal(obj["managed_clr"], &managed)
			_ = json.Unmarshal(obj["dangerous_imports"], &sinks)
			p = strings.TrimSpace(p)
			if p != "" {
				binKey := "binary:" + p
				add(extractedAsset{
					Kind:  "component",
					Key:   binKey,
					Label: fmt.Sprintf("PE %s (%s %s, aslr=%v, dep=%v, cfg=%v, managed=%v)", p, peFmt, arch, aslr, depNX, cfg, managed),
				})
				for _, s := range sinks {
					s = strings.TrimSpace(s)
					if s == "" {
						continue
					}
					add(extractedAsset{
						Kind:      "component",
						Key:       "sink:" + p + ":" + s,
						Label:     fmt.Sprintf("dangerous PE import %s (%s)", s, p),
						ParentKey: binKey,
						EdgeKind:  "contains",
					})
				}
			}
		case "macho_inspect":
			var p, cpu, ft string
			var pie, nxStack, signed bool
			var sinks []string
			_ = json.Unmarshal(obj["path"], &p)
			_ = json.Unmarshal(obj["cpu"], &cpu)
			_ = json.Unmarshal(obj["file_type"], &ft)
			_ = json.Unmarshal(obj["pie"], &pie)
			_ = json.Unmarshal(obj["nx_stack"], &nxStack)
			_ = json.Unmarshal(obj["code_signature_present"], &signed)
			_ = json.Unmarshal(obj["dangerous_imports"], &sinks)
			p = strings.TrimSpace(p)
			if p != "" {
				binKey := "binary:" + p
				add(extractedAsset{
					Kind:  "component",
					Key:   binKey,
					Label: fmt.Sprintf("Mach-O %s (%s %s, pie=%v, nx=%v, signed=%v)", p, cpu, ft, pie, nxStack, signed),
				})
				for _, s := range sinks {
					s = strings.TrimSpace(s)
					if s == "" {
						continue
					}
					add(extractedAsset{
						Kind:      "component",
						Key:       "sink:" + p + ":" + s,
						Label:     fmt.Sprintf("dangerous Mach-O import %s (%s)", s, p),
						ParentKey: binKey,
						EdgeKind:  "contains",
					})
				}
			}
		case "binary_replay":
			var targetState, sig string
			var exitCode int
			var crashed bool
			var manifest struct {
				ArtifactPath string `json:"artifact_path"`
			}
			var req struct {
				Argv []string `json:"argv"`
			}
			_ = json.Unmarshal(obj["target_state"], &targetState)
			_ = json.Unmarshal(obj["signal"], &sig)
			_ = json.Unmarshal(obj["exit_code"], &exitCode)
			_ = json.Unmarshal(obj["crashed"], &crashed)
			_ = json.Unmarshal(obj["manifest"], &manifest)
			_ = json.Unmarshal(obj["request"], &req)
			p := strings.TrimSpace(manifest.ArtifactPath)
			if p != "" {
				binKey := "binary:" + p
				argHint := ""
				if len(req.Argv) > 0 {
					argHint, _ = boundedPreview(strings.Join(req.Argv, " "), 48)
				}
				stateDesc := fmt.Sprintf("state=%s exit=%d", targetState, exitCode)
				if sig != "" {
					stateDesc += " signal=" + sig
				}
				if crashed {
					stateDesc += " [crashed]"
				}
				add(extractedAsset{
					Kind:      "component",
					Key:       fmt.Sprintf("replay:%s:%s:%d:%s", p, targetState, exitCode, argHint),
					Label:     fmt.Sprintf("controlled replay %s (%s) -> %s", p, argHint, stateDesc),
					ParentKey: binKey,
					EdgeKind:  "documents",
				})
			}
		case "read":
			var p, status, content string
			var startLine, endLine, totalLines int
			_ = json.Unmarshal(obj["path"], &p)
			_ = json.Unmarshal(obj["status"], &status)
			_ = json.Unmarshal(obj["content"], &content)
			_ = json.Unmarshal(obj["start_line"], &startLine)
			_ = json.Unmarshal(obj["end_line"], &endLine)
			_ = json.Unmarshal(obj["total_lines"], &totalLines)
			p = strings.TrimSpace(p)
			if p == "" || status != "ok" {
				return
			}
			if isDocumentPath(p) {
				add(extractedAsset{
					Kind:  "document",
					Key:   "doc:" + p,
					Label: fmt.Sprintf("document %s [read L%d-%d/%d]", p, startLine, endLine, totalLines),
				})
			} else {
				fileKey := "file:" + p
				add(extractedAsset{
					Kind:  "component",
					Key:   fileKey,
					Label: fmt.Sprintf("%s [static: read L%d-%d/%d]", p, startLine, endLine, totalLines),
				})
				// Also extract route registrations directly from read source content
				// so /graphs/asset builds file--contains-->route edges even when a
				// worker uses read/regex_search instead of symbols.
				if content != "" {
					for i, line := range strings.Split(content, "\n") {
						lineNo := startLine + i
						var routeName string
						if m := symRouteWP.FindStringSubmatch(line); len(m) == 3 {
							routeName = m[1] + ":" + m[2]
						} else if m := symRouteGeneric.FindStringSubmatch(line); len(m) == 2 {
							routeName = m[1]
						}
						if routeName == "" {
							continue
						}
						preview, _ := boundedPreview(strings.TrimSpace(line), 140)
						add(extractedAsset{
							Kind:      "component",
							Key:       "route:" + routeName,
							Label:     fmt.Sprintf("route %s (%s:%d) — %s", routeName, p, lineNo, preview),
							ParentKey: fileKey,
							EdgeKind:  "contains",
						})
					}
				}
			}
		}
	}

	walk(top)
	return out
}

// canonicalEndpointPath normalizes a probed HTTP URL (plus optional request
// form body for POST endpoints like WordPress admin-ajax.php) into a stable
// path key (e.g. "/wp-admin/admin-ajax.php?action=acme_export_config" or
// "/wp-json/acme-notes/v1/notes/1"), keeping routing discriminators while
// stripping volatile params such as nonces/timestamps.
func canonicalEndpointPath(rawURL string, reqBody string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Path == "" {
		return strings.TrimSpace(rawURL)
	}
	p := u.Path
	q := u.Query()
	var bodyVals url.Values
	if strings.TrimSpace(reqBody) != "" {
		if parsed, pErr := url.ParseQuery(strings.TrimSpace(reqBody)); pErr == nil {
			bodyVals = parsed
		}
	}
	var kept []string
	for _, key := range []string{"action", "rest_route", "page", "route", "op"} {
		val := strings.TrimSpace(q.Get(key))
		if val == "" && bodyVals != nil {
			val = strings.TrimSpace(bodyVals.Get(key))
		}
		if val != "" {
			kept = append(kept, key+"="+val)
		}
	}
	if len(kept) > 0 {
		return p + "?" + strings.Join(kept, "&")
	}
	return p
}

// extractHTTPFact parses stdout from http-probe or authz-matrix (plus optional
// request JSON from action.HTTPExperiment.Request) into a canonical asset
// endpoint descriptor and an exploration fact descriptor.
func extractHTTPFact(obsID int64, raw []byte, reqRaw ...json.RawMessage) (extractedHTTPFact, bool) {
	if len(raw) == 0 {
		return extractedHTTPFact{}, false
	}
	var payload struct {
		URL        string `json:"url"`
		Method     string `json:"method"`
		Status     int    `json:"status"`
		BodyBytes  int    `json:"body_bytes"`
		SameStatus *bool  `json:"same_status"`
		SameBody   *bool  `json:"same_body"`
		Identities map[string]struct {
			Status    int    `json:"status"`
			BodyBytes int    `json:"body_bytes"`
			Error     string `json:"error"`
		} `json:"identities"`
	}
	if json.Unmarshal(raw, &payload) != nil || strings.TrimSpace(payload.URL) == "" {
		return extractedHTTPFact{}, false
	}
	method := strings.ToUpper(strings.TrimSpace(payload.Method))
	if method == "" {
		method = "GET"
	}
	reqBody := ""
	if len(reqRaw) > 0 && len(reqRaw[0]) > 0 {
		var reqObj struct {
			Body string `json:"body"`
		}
		if json.Unmarshal(reqRaw[0], &reqObj) == nil {
			reqBody = reqObj.Body
		}
	}
	ep := canonicalEndpointPath(payload.URL, reqBody)
	if ep == "" {
		return extractedHTTPFact{}, false
	}

	var summary string
	if len(payload.Identities) > 0 {
		names := make([]string, 0, len(payload.Identities))
		for k := range payload.Identities {
			names = append(names, k)
		}
		sort.Strings(names)
		parts := make([]string, 0, len(names))
		for _, k := range names {
			r := payload.Identities[k]
			if r.Error != "" {
				parts = append(parts, fmt.Sprintf("%s=err", k))
			} else {
				parts = append(parts, fmt.Sprintf("%s=%d", k, r.Status))
			}
		}
		summary = "matrix(" + strings.Join(parts, ", ") + ")"
		if payload.SameBody != nil && *payload.SameBody {
			summary += " same_body=true"
		}
	} else if payload.Status > 0 {
		summary = fmt.Sprintf("HTTP %d (%dB)", payload.Status, payload.BodyBytes)
	} else {
		return extractedHTTPFact{}, false
	}

	epKey := fmt.Sprintf("endpoint:%s %s", method, ep)
	epLabel := fmt.Sprintf("%s %s [dynamic: %s | obs:%d]", method, ep, summary, obsID)
	factKey := fmt.Sprintf("probe:obs:%d", obsID)
	factLabel := fmt.Sprintf("obs:%d %s %s -> %s", obsID, method, ep, summary)
	return extractedHTTPFact{
		EndpointKey:   epKey,
		EndpointLabel: epLabel,
		FactKey:       factKey,
		FactLabel:     factLabel,
	}, true
}

func readInlineArtifactContentTx(ctx context.Context, tx *sql.Tx, project, artifactID, version int64) ([]byte, bool) {
	if tx == nil || project <= 0 || artifactID <= 0 || version <= 0 {
		return nil, false
	}
	var content []byte
	err := tx.QueryRowContext(ctx,
		`SELECT content FROM artifact_versions WHERE project_id=$1 AND artifact_id=$2 AND version=$3 AND octet_length(content) <= $4`,
		project, artifactID, version, maxSyncArtifactBytes).Scan(&content)
	if err != nil || len(content) == 0 {
		return nil, false
	}
	return content, true
}

func resolveFallbackArtifactTx(ctx context.Context, tx *sql.Tx, r run, preferredRef *question.EvidenceRef) (int64, int64, bool) {
	if preferredRef != nil {
		if preferredRef.Kind == "artifact" && preferredRef.ID > 0 && preferredRef.Version > 0 {
			if ok, err := research.ArtifactVersionExistsTx(ctx, tx, r.project, preferredRef.ID, preferredRef.Version); err == nil && ok {
				return preferredRef.ID, preferredRef.Version, true
			}
		}
		if preferredRef.Kind == "observation" && preferredRef.ID > 0 {
			for _, a := range r.Actions {
				if a.Observation != nil && a.Observation.ObservationID == preferredRef.ID && a.Observation.ArtifactID > 0 {
					return a.Observation.ArtifactID, a.Observation.ArtifactVersion, true
				}
			}
			var artID, artVer int64
			if err := tx.QueryRowContext(ctx,
				`SELECT artifact_id, artifact_version FROM graph_node_versions WHERE project_id=$1 AND node_id=$2 ORDER BY version DESC LIMIT 1`,
				r.project, preferredRef.ID).Scan(&artID, &artVer); err == nil && artID > 0 && artVer > 0 {
				return artID, artVer, true
			}
		}
	}
	for i := len(r.Actions) - 1; i >= 0; i-- {
		if o := r.Actions[i].Observation; o != nil && o.ArtifactID > 0 && o.ArtifactVersion > 0 {
			return o.ArtifactID, o.ArtifactVersion, true
		}
	}
	if r.plan.GoalID > 0 && r.plan.GoalVersion > 0 {
		var artID, artVer int64
		if err := tx.QueryRowContext(ctx,
			`SELECT artifact_id, artifact_version FROM graph_node_versions WHERE project_id=$1 AND node_id=$2 AND version=$3`,
			r.project, r.plan.GoalID, r.plan.GoalVersion).Scan(&artID, &artVer); err == nil && artID > 0 && artVer > 0 {
			return artID, artVer, true
		}
	}
	return 0, 0, false
}

// syncObservationGraphTx projects a newly committed execution observation and
// its discovered assets (tree/symbols/read/HTTP probes) into 003b_graph.sql
// inside the observe() transaction.
func syncObservationGraphTx(ctx context.Context, tx *sql.Tx, r run, action Action) error {
	if tx == nil || action.Observation == nil || action.Observation.ObservationID <= 0 {
		return nil
	}
	obs := action.Observation
	// Link existing exploration observation node to the run's exploration goal node.
	if r.plan.GoalID > 0 && r.plan.GoalVersion > 0 {
		if err := research.EnsureGraphEdgeTx(ctx, tx, r.project, research.GraphExploration,
			obs.ObservationID, 1, r.plan.GoalID, r.plan.GoalVersion, "references"); err != nil {
			return err
		}
	}

	// 1. Asset graph ingestion from material-query or binary-replay output artifact.
	if action.MaterialQuery != nil || action.BinaryReplay != nil {
		artID, artVer := obs.ArtifactID, obs.ArtifactVersion
		for _, in := range action.Inputs {
			if in.Role == "target" && in.ID > 0 && in.Version > 0 {
				artID, artVer = in.ID, in.Version
				break
			}
		}
		if raw, ok := readInlineArtifactContentTx(ctx, tx, r.project, artID, artVer); ok {
			assets := extractAssetsFromMaterialQuery(raw)
			created := make(map[string]research.GraphNode, len(assets))
			for _, item := range assets {
				node, err := research.UpsertGraphNodeTx(ctx, tx, r.project, research.GraphAsset, item.Kind, item.Key, item.Label, artID, artVer)
				if err != nil {
					return err
				}
				created[item.Key] = node
			}
			for _, item := range assets {
				if item.ParentKey == "" {
					continue
				}
				child, okC := created[item.Key]
				parent, okP := created[item.ParentKey]
				if !okP {
					parent, okP, _ = research.LookupGraphNodeTx(ctx, tx, r.project, research.GraphAsset, "component", item.ParentKey)
				}
				if okC && okP {
					edgeKind := item.EdgeKind
					if edgeKind == "" {
						edgeKind = "contains"
					}
					if err := research.EnsureGraphEdgeTx(ctx, tx, r.project, research.GraphAsset,
						parent.ID, parent.Version, child.ID, child.Version, edgeKind); err != nil {
						return err
					}
				}
			}
		}
	}

	// 2. Asset endpoint + exploration fact ingestion from dynamic HTTP probes.
	if action.HTTPExperiment != nil || action.Capability == "http-probe" || action.Capability == "authz-matrix" {
		if raw, ok := readInlineArtifactContentTx(ctx, tx, r.project, obs.ArtifactID, obs.ArtifactVersion); ok {
			var reqRaw json.RawMessage
			if action.HTTPExperiment != nil {
				reqRaw = action.HTTPExperiment.Request
			}
			if hf, ok := extractHTTPFact(obs.ObservationID, raw, reqRaw); ok {
				if _, err := research.UpsertGraphNodeTx(ctx, tx, r.project, research.GraphAsset,
					"component", hf.EndpointKey, hf.EndpointLabel, obs.ArtifactID, obs.ArtifactVersion); err != nil {
					return err
				}
				factNode, err := research.UpsertGraphNodeTx(ctx, tx, r.project, research.GraphExploration,
					"fact", hf.FactKey, hf.FactLabel, obs.ArtifactID, obs.ArtifactVersion)
				if err != nil {
					return err
				}
				if err := research.EnsureGraphEdgeTx(ctx, tx, r.project, research.GraphExploration,
					factNode.ID, factNode.Version, obs.ObservationID, 1, "derives_from"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// syncQuestionGraphTx projects a proposed or checked question from r1_questions
// into the exploration graph as a hypothesis node with addresses, derives_from,
// supports, and contradicts edges.
func syncQuestionGraphTx(ctx context.Context, tx *sql.Tx, r run, q question.Question) error {
	if tx == nil || strings.TrimSpace(q.Key) == "" {
		return nil
	}
	artID, artVer, ok := resolveFallbackArtifactTx(ctx, tx, r, q.RaisedRef)
	if !ok {
		return nil
	}
	label := fmt.Sprintf("[%s] %s", q.State, strings.TrimSpace(q.Statement))
	hypNode, err := research.UpsertGraphNodeTx(ctx, tx, r.project, research.GraphExploration,
		"hypothesis", "question:"+q.Key, label, artID, artVer)
	if err != nil {
		return err
	}
	if r.plan.GoalID > 0 && r.plan.GoalVersion > 0 {
		if err := research.EnsureGraphEdgeTx(ctx, tx, r.project, research.GraphExploration,
			hypNode.ID, hypNode.Version, r.plan.GoalID, r.plan.GoalVersion, "addresses"); err != nil {
			return err
		}
	}
	if q.RaisedRef != nil && q.RaisedRef.Kind == "observation" && q.RaisedRef.ID > 0 {
		ver := q.RaisedRef.Version
		if ver <= 0 {
			ver = 1
		}
		if err := research.EnsureGraphEdgeTx(ctx, tx, r.project, research.GraphExploration,
			hypNode.ID, hypNode.Version, q.RaisedRef.ID, ver, "derives_from"); err != nil {
			return err
		}
	}
	for _, c := range q.Checks {
		if c.Ref == nil || c.Ref.Kind != "observation" || c.Ref.ID <= 0 || c.Evidence == "" {
			continue
		}
		edgeKind := "references"
		switch c.Outcome {
		case question.Supports:
			edgeKind = "supports"
		case question.Contradicts:
			edgeKind = "contradicts"
		}
		ver := c.Ref.Version
		if ver <= 0 {
			ver = 1
		}
		if err := research.EnsureGraphEdgeTx(ctx, tx, r.project, research.GraphExploration,
			c.Ref.ID, ver, hypNode.ID, hypNode.Version, edgeKind); err != nil {
			return err
		}
	}
	return nil
}

// syncFindingGraphTx connects the exploration conclusion node created by
// RecordAgentFindingTx to the run's goal node and to its originating hypothesis.
func syncFindingGraphTx(ctx context.Context, tx *sql.Tx, r run, questionKey string, record research.AgentFindingRecord) error {
	if tx == nil || record.ConclusionID <= 0 || record.ConclusionVersion <= 0 {
		return nil
	}
	if r.plan.GoalID > 0 && r.plan.GoalVersion > 0 {
		if err := research.EnsureGraphEdgeTx(ctx, tx, r.project, research.GraphExploration,
			record.ConclusionID, record.ConclusionVersion, r.plan.GoalID, r.plan.GoalVersion, "addresses"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(questionKey) != "" {
		if hypNode, found, err := research.LookupGraphNodeTx(ctx, tx, r.project, research.GraphExploration, "hypothesis", "question:"+questionKey); err != nil {
			return err
		} else if found {
			if err := research.EnsureGraphEdgeTx(ctx, tx, r.project, research.GraphExploration,
				record.ConclusionID, record.ConclusionVersion, hypNode.ID, hypNode.Version, "derives_from"); err != nil {
				return err
			}
		}
	}
	return nil
}
