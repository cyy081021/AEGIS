package exportcheck

import (
	"fmt"
	"html"
	"strings"
)

// RenderReviewReport renders an already-authorized review brief as a Markdown
// document. It is a pure presentation function: it does not retrieve sources,
// change run state, or promote model output into a finding.
func RenderReviewReport(brief ReviewBrief) (string, error) {
	if brief.ContractVersion <= 0 || brief.Run.ID <= 0 {
		return "", fmt.Errorf("review brief has no valid contract or run identity")
	}

	var b strings.Builder
	b.WriteString("# Research run review\n\n")
	b.WriteString("This report combines saved agent assessments, their fixed evidence, and the research ledger. A saved model finding is an agent-assessed candidate supported by the listed evidence; it is not a formal independent review decision. Formal review is separate and does not gate continued research execution. Answered questions, model statements, and worker summaries do not alone establish a vulnerability.\n\n")
	if len(brief.LedgerCorrections) > 0 {
		b.WriteString("## Corrections\n\n")
		b.WriteString("A check was corrected after the conclusions below were written. The ledger is authoritative; where a statement here disagrees with a correction, the correction stands.\n\n")
		for _, note := range brief.LedgerCorrections {
			b.WriteString("- " + note + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("## Run\n\n")
	fmt.Fprintf(&b, "- Brief contract version: %d\n- Run ID: %d\n- Run contract version: %d\n- Revision: %d\n- State: %s\n- Goal ID: %d (version %d)\n",
		brief.ContractVersion, brief.Run.ID, brief.Run.ContractVersion, brief.Run.Revision,
		plain(brief.Run.State), brief.Run.GoalID, brief.Run.GoalVersion)
	if brief.Run.Reason != "" {
		fmt.Fprintf(&b, "- Recorded reason: %s\n", plain(brief.Run.Reason))
	}
	b.WriteString("\n")
	writeModelFindings(&b, brief.ModelFindings)
	if len(brief.ModelFindings) == 0 {
		b.WriteString("No saved agent security assessment is present; severity is **unassessed**.\n\n")
	}

	if brief.Draft == nil {
		b.WriteString("## Actions at this revision\n\n")
		if len(brief.RecordedActions) == 0 {
			b.WriteString("No action references are included in this brief.\n")
		}
		for _, a := range brief.RecordedActions {
			fmt.Fprintf(&b, "- Action %d: %s (%s)", a.Ordinal, plain(a.Control), plain(a.State))
			if a.ExecutionID > 0 {
				fmt.Fprintf(&b, "; execution #%d", a.ExecutionID)
			}
			if a.ObservationID > 0 {
				fmt.Fprintf(&b, "; observation #%d", a.ObservationID)
			} else {
				b.WriteString("; no observation recorded")
			}
			if a.ArtifactID > 0 && a.ArtifactVersion > 0 {
				fmt.Fprintf(&b, "; artifact #%d v%d", a.ArtifactID, a.ArtifactVersion)
				if a.SHA256 != "" {
					fmt.Fprintf(&b, "; SHA-256 %s", plain(a.SHA256))
				}
			}
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
		b.WriteString("## Review draft\n\nNo concluding review draft is available in this brief. No additional conclusion has been inferred.\n")
		return b.String(), nil
	}
	d := brief.Draft
	b.WriteString("## Model output and provenance\n\n")
	fmt.Fprintf(&b, "- Final run invocation ID: %d\n- Fixed snapshot ID: %d\n- Result schema: %s (version %d)\n- Model judgment: %s\n",
		d.InvocationID, d.SnapshotID, plain(d.ResultSchema.Key), d.ResultSchema.Version, plain(d.Judgment))
	if len(brief.ModelFindings) == 0 {
		b.WriteString("- Severity: **unassessed**\n")
	}
	if d.Hypothesis != "" {
		fmt.Fprintf(&b, "- Hypothesis: %s\n", plain(d.Hypothesis))
	}
	if d.Summary != "" {
		fmt.Fprintf(&b, "- Model summary (context only; not evidence): %s\n", plain(d.Summary))
	}
	if d.StopRationale != "" {
		fmt.Fprintf(&b, "- Recorded stop rationale: %s\n", plain(d.StopRationale))
	}
	b.WriteString("\n")

	if len(d.Statements) > 0 {
		b.WriteString("### Model statements\n\n")
		for i, statement := range d.Statements {
			fmt.Fprintf(&b, "%d. %s\n   Source citation indices: %s\n", i+1, plain(statement.Text), ints(statement.Refs))
		}
		b.WriteString("\n")
	}

	b.WriteString("### Fixed sources\n\n")
	if len(d.Sources) == 0 {
		b.WriteString("No fixed source records are listed in the draft.\n\n")
	} else {
		for _, source := range d.Sources {
			fmt.Fprintf(&b, "- Citation %d: kind %s, ID %d, version %d; role %s; representation %s",
				source.Citation, plain(source.Kind), source.ID, source.Version,
				plain(source.Role), plain(source.Representation))
			if source.Range != nil {
				fmt.Fprintf(&b, "; byte range [%d, %d)", source.Range.Start, source.Range.End)
			}
			if source.ExcerptSHA256 != "" {
				fmt.Fprintf(&b, "; excerpt SHA-256 %s", plain(source.ExcerptSHA256))
			}
			if source.Output != nil {
				fmt.Fprintf(&b, "; execution output %d, role %s, ordinal %d", source.Output.ExecutionID, plain(source.Output.Role), source.Output.Ordinal)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	if len(d.Questions) > 0 {
		b.WriteString("## Questions and recorded outcomes\n\n")
		for _, q := range d.Questions {
			fmt.Fprintf(&b, "### Question %s\n\n- Statement: %s\n- State: %s\n",
				plain(q.Key), plain(q.Statement), plain(q.State))
			if q.Reason != "" {
				fmt.Fprintf(&b, "- Recorded reason: %s\n", plain(q.Reason))
			}
			if q.LegacyLabelOnly {
				b.WriteString("- Provenance: question has no bound source reference; its label cannot be traced back to source bytes.\n")
			}
			if len(q.Checks) == 0 {
				b.WriteString("- Checks: none recorded.\n")
			}
			for _, check := range q.Checks {
				fmt.Fprintf(&b, "- Check %s: outcome %s", plain(check.Kind), plain(check.Outcome))
				if check.Basis != "" {
					fmt.Fprintf(&b, "; basis %s", plain(check.Basis))
				}
				b.WriteString("\n")
				if check.Evidence != nil {
					e := check.Evidence
					fmt.Fprintf(&b, "  - Fixed evidence: kind %s, ID %d, version %d; byte range [%d, %d); source SHA-256 %s; excerpt SHA-256 %s\n",
						plain(e.Kind), e.ID, e.Version, e.Offset, e.Offset+e.Length,
						plain(e.SHA256), plain(e.ExcerptSHA256))
				} else if check.Outcome != "" {
					b.WriteString("  - Evidence provenance: no fixed evidence reference is recorded; this outcome is not independently traceable here.\n")
				} else {
					b.WriteString("  - Status: outcome not recorded.\n")
				}
			}
			for _, pending := range q.PendingChecks {
				fmt.Fprintf(&b, "- Pending check: %s\n", plain(pending))
			}
			for _, label := range q.LabelOnlyChecks {
				fmt.Fprintf(&b, "- Unbound label-only check: %s; verdict is recorded but cannot be checked against a bound source version.\n", plain(label))
			}
			b.WriteString("\n")
		}
	}
	if len(d.Delegations) > 0 {
		b.WriteString("## Specialist assignments\n\n")
		b.WriteString("Assignment summaries are contextual worker reports, not raw evidence. Only the fixed result sources listed for an assignment are traceable evidence references.\n\n")
		for _, assignment := range d.Delegations {
			fmt.Fprintf(&b, "### Assignment %d: %s\n\n- Question: %s\n- Purpose: %s\n- State: %s\n- Originating run invocation: %d\n- Input snapshot: %d\n- Specialist manifest: ID %d, version %d, SHA-256 %s\n- Capability pin: %s, epoch %d\n",
				assignment.Ordinal, plain(assignment.Specialist), plain(assignment.QuestionKey),
				plain(assignment.Purpose), plain(assignment.State), assignment.SourceInvocationID,
				assignment.InputSnapshotID, assignment.Pin.ManifestID, assignment.Pin.ManifestVersion,
				plain(assignment.Pin.ManifestSHA256), plain(assignment.Pin.Capability), assignment.Pin.CapabilityEpoch)
			if assignment.ResultInvocationID > 0 {
				fmt.Fprintf(&b, "- Final worker invocation: %d\n", assignment.ResultInvocationID)
			} else {
				b.WriteString("- Final worker invocation: none recorded\n")
			}
			if assignment.ResultSnapshotID > 0 {
				fmt.Fprintf(&b, "- Worker result snapshot: %d\n", assignment.ResultSnapshotID)
			}
			if assignment.Summary != "" {
				fmt.Fprintf(&b, "- Worker summary (context only; not raw evidence): %s\n", plain(assignment.Summary))
			}
			if len(assignment.Evidence) == 0 {
				b.WriteString("- Fixed result sources: none recorded\n\n")
				continue
			}
			b.WriteString("- Fixed result sources:\n")
			for _, evidence := range assignment.Evidence {
				source := evidence.Source
				fmt.Fprintf(&b, "  - Citation %d from invocation %d, snapshot %d: kind %s, ID %d, version %d; origin %s; role %s; representation %s; original SHA-256 %s",
					evidence.Citation, evidence.InvocationID, evidence.SnapshotID,
					plain(source.Kind), source.ID, source.Version, plain(source.Origin), plain(source.Role),
					plain(source.Representation), plain(source.OriginalSHA256))
				if source.Range != nil {
					fmt.Fprintf(&b, "; byte range [%d, %d)", source.Range.Start, source.Range.End)
				}
				if source.ExcerptSHA256 != "" {
					fmt.Fprintf(&b, "; excerpt SHA-256 %s", plain(source.ExcerptSHA256))
				}
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
	}

	writeTextList(&b, "Conditions", d.Conditions)
	writeTextList(&b, "Unresolved items", d.Unresolved)
	if d.Judgment == "pending" || d.Judgment == "insufficient" || brief.Run.State != "finished" {
		b.WriteString("## Incomplete or unknown status\n\n")
		fmt.Fprintf(&b, "The recorded run state is %s and the model judgment is %s. Treat unanswered, pending, insufficient, and unknown items as unresolved; this report does not infer a successful check or a vulnerability.\n",
			plain(brief.Run.State), plain(d.Judgment))
	}
	return b.String(), nil
}

func writeModelFindings(b *strings.Builder, findings []ModelFinding) {
	if len(findings) == 0 {
		return
	}
	hasRevision := false
	for _, finding := range findings {
		if finding.Revision != nil && finding.Revision.Contract == FindingRevisionContract {
			hasRevision = true
			break
		}
	}
	if !hasRevision {
		writeLegacyModelFindings(b, findings)
		return
	}
	b.WriteString("## Agent assessment and revision history\n\n")
	b.WriteString("These are agent assessments bound to fixed evidence. They remain separate from formal independent review and acceptance. Earlier versions are retained as history; only the latest assessment is current, and a latest withdrawal is not a current finding.\n\n")
	latest := make(map[int64]int, len(findings))
	for i, finding := range findings {
		id := finding.Record.FindingID
		if previous, ok := latest[id]; !ok || findings[previous].Record.ConclusionVersion <= finding.Record.ConclusionVersion {
			latest[id] = i
		}
	}
	for i, finding := range findings {
		a := finding.Assessment
		record := finding.Record
		isLatest := latest[record.FindingID] == i
		fmt.Fprintf(b, "### Assessment %d: %s\n\n- Assessment contract: %s\n- Question key: %s\n- Finding ID: %d\n- Conclusion version: %d\n",
			i+1, plain(a.Title), plain(finding.Contract), plain(a.QuestionKey), record.FindingID, record.ConclusionVersion)
		if !isLatest {
			fmt.Fprintf(b, "- Status: superseded by a later assessment for this Finding (latest conclusion version %d).\n", findings[latest[record.FindingID]].Record.ConclusionVersion)
		} else if finding.Revision != nil && finding.Revision.Contract == FindingRevisionContract && finding.Revision.Disposition == "withdrawn" {
			b.WriteString("- Status: withdrawn; this assessment is not a current active finding.\n")
			fmt.Fprintf(b, "- Revision: conclusion version %d → %d; reason: %s\n",
				finding.Revision.Previous.ConclusionVersion, record.ConclusionVersion, plain(finding.Revision.Reason))
		} else {
			b.WriteString("- Status: current Agent assessment; independent review and acceptance remain separate.\n")
			if finding.Revision != nil && finding.Revision.Contract == FindingRevisionContract && finding.Revision.Disposition == "revised" {
				fmt.Fprintf(b, "- Revision: conclusion version %d → %d; reason: %s\n",
					finding.Revision.Previous.ConclusionVersion, record.ConclusionVersion, plain(finding.Revision.Reason))
			}
			fmt.Fprintf(b, "- Severity: %s\n- Severity basis: %s\n- Impact: %s\n",
				plain(a.Severity), plain(a.SeverityBasis), plain(a.Impact))
		}
		if !isLatest || (finding.Revision != nil && finding.Revision.Contract == FindingRevisionContract && finding.Revision.Disposition == "withdrawn") {
			fmt.Fprintf(b, "- Historical assessment identity: conclusion ID %d; assessment Artifact ID %d, version %d; assessment SHA-256 %s.\n\n",
				record.ConclusionID, record.ArtifactID, record.ArtifactVersion, plain(record.AssessmentSHA256))
			continue
		}
		writeModelFindingList(b, "Conditions", a.Conditions)
		if finding.Question != nil {
			fmt.Fprintf(b, "- Original proposition: %s\n- Recorded proposition state: %s\n- Assessment relation to proposition: %s\n\n",
				plain(finding.Question.Statement), plain(finding.Question.State), plain(a.QuestionOutcome))
			for _, check := range finding.Question.Checks {
				fmt.Fprintf(b, "- Recorded check %s: %s; basis: %s\n", plain(check.Kind), plain(check.Outcome), plain(check.Basis))
				if check.Evidence != nil {
					e := check.Evidence
					fmt.Fprintf(b, "  - Evidence: %s #%d v%d; byte range [%d, %d); SHA-256 %s\n", plain(e.Kind), e.ID, e.Version, e.Offset, e.Offset+e.Length, plain(e.SHA256))
				}
			}
			writeModelFindingList(b, "Checks not performed", finding.Question.PendingChecks)
		}
		writeModelFindingList(b, "Reproduction", a.Reproduction)
		fmt.Fprintf(b, "- Remediation: %s\n- Agent Finding ID: %d\n- Conclusion identity: ID %d, version %d\n- Assessment Artifact identity: ID %d, version %d\n- Assessment SHA-256: %s\n- Evidence-set version: %d\n- Source Invocation ID: %d\n- Fixed snapshot ID: %d\n",
			plain(a.Remediation), record.FindingID, record.ConclusionID, record.ConclusionVersion,
			record.ArtifactID, record.ArtifactVersion, plain(record.AssessmentSHA256), record.EvidenceSetVersion,
			finding.InvocationID, finding.SnapshotID)
		if len(finding.Evidence) == 0 {
			b.WriteString("- Fixed evidence references: none recorded.\n\n")
			continue
		}
		b.WriteString("- Fixed evidence references:\n")
		for _, evidence := range finding.Evidence {
			fmt.Fprintf(b, "  - Kind %s, ID %d, version %d; byte range [%d, %d); source SHA-256 %s; excerpt SHA-256 %s\n",
				plain(evidence.Kind), evidence.ID, evidence.Version, evidence.Offset, evidence.Offset+evidence.Length,
				plain(evidence.SHA256), plain(evidence.ExcerptSHA256))
		}
		b.WriteString("\n")
	}
}

// Keep the established report shape for runs created before Finding revision
// records existed. This preserves the existing report contract for those runs.
func writeLegacyModelFindings(b *strings.Builder, findings []ModelFinding) {
	b.WriteString("## Agent-assessed candidate findings\n\n")
	b.WriteString("These assessments were recorded by the agent with fixed evidence. Their presence does not mean a formal independent review has confirmed them.\n\n")
	for i, finding := range findings {
		a := finding.Assessment
		record := finding.Record
		fmt.Fprintf(b, "### Candidate %d: %s\n\n- Assessment contract: %s\n- Question key: %s\n- Severity: %s\n- Severity basis: %s\n- Impact: %s\n",
			i+1, plain(a.Title), plain(finding.Contract), plain(a.QuestionKey), plain(a.Severity), plain(a.SeverityBasis), plain(a.Impact))
		writeModelFindingList(b, "Conditions", a.Conditions)
		if finding.Question != nil {
			fmt.Fprintf(b, "- Original proposition: %s\n- Recorded proposition state: %s\n- Assessment relation to proposition: %s\n\n",
				plain(finding.Question.Statement), plain(finding.Question.State), plain(a.QuestionOutcome))
			for _, check := range finding.Question.Checks {
				fmt.Fprintf(b, "- Recorded check %s: %s; basis: %s\n", plain(check.Kind), plain(check.Outcome), plain(check.Basis))
				if check.Evidence != nil {
					e := check.Evidence
					fmt.Fprintf(b, "  - Evidence: %s #%d v%d; byte range [%d, %d); SHA-256 %s\n", plain(e.Kind), e.ID, e.Version, e.Offset, e.Offset+e.Length, plain(e.SHA256))
				}
			}
			writeModelFindingList(b, "Checks not performed", finding.Question.PendingChecks)
		}
		writeModelFindingList(b, "Reproduction", a.Reproduction)
		fmt.Fprintf(b, "- Remediation: %s\n- Agent Finding ID: %d\n- Conclusion identity: ID %d, version %d\n- Assessment Artifact identity: ID %d, version %d\n- Assessment SHA-256: %s\n- Evidence-set version: %d\n- Source Invocation ID: %d\n- Fixed snapshot ID: %d\n",
			plain(a.Remediation), record.FindingID, record.ConclusionID, record.ConclusionVersion,
			record.ArtifactID, record.ArtifactVersion, plain(record.AssessmentSHA256), record.EvidenceSetVersion,
			finding.InvocationID, finding.SnapshotID)
		if len(finding.Evidence) == 0 {
			b.WriteString("- Fixed evidence references: none recorded.\n\n")
			continue
		}
		b.WriteString("- Fixed evidence references:\n")
		for _, evidence := range finding.Evidence {
			fmt.Fprintf(b, "  - Kind %s, ID %d, version %d; byte range [%d, %d); source SHA-256 %s; excerpt SHA-256 %s\n",
				plain(evidence.Kind), evidence.ID, evidence.Version, evidence.Offset, evidence.Offset+evidence.Length,
				plain(evidence.SHA256), plain(evidence.ExcerptSHA256))
		}
		b.WriteString("\n")
	}
}

func writeModelFindingList(b *strings.Builder, title string, values []string) {
	fmt.Fprintf(b, "#### %s\n\n", title)
	if len(values) == 0 {
		b.WriteString("No items recorded.\n\n")
		return
	}
	for _, value := range values {
		fmt.Fprintf(b, "- %s\n", plain(value))
	}
	b.WriteString("\n")
}

// plain ensures arbitrary stored/model text stays inline plain content. Newlines
// are flattened and Markdown/HTML delimiters are escaped before insertion.
func plain(value string) string {
	value = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(value)
	value = html.EscapeString(value)
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '\\', '`', '*', '_', '[', ']', '(', ')', '#', '!', '|', '~', '>', '+', '-', '.', ':':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func ints(values []int) string {
	if len(values) == 0 {
		return "none"
	}
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = fmt.Sprint(value)
	}
	return strings.Join(parts, ", ")
}

func writeTextList(b *strings.Builder, title string, values []string) {
	if len(values) == 0 {
		return
	}
	fmt.Fprintf(b, "## %s\n\n", title)
	for _, value := range values {
		fmt.Fprintf(b, "- %s\n", plain(value))
	}
	b.WriteString("\n")
}
