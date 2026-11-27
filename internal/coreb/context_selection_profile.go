package coreb

const selectionJSONObjectGuidanceV1 = `

JSON Object output guidance (context-selection-guidance@1).
Return exactly contract, selected, coverage, read_requests, and decision. Echo the fixed contract "context-selection@1" under contract and put "selection_ready" under decision. Do not add a type field. Leave read_requests as [].
Select at most 16 spans. Keep bundle within 40 Unicode code points. Write 1 to 6 covers entries per span and at most 12 entries in each of covered, missing, and conflicts. Use a short, nonblank phrase of at most 160 Unicode code points per entry. Keep the full evidence in the source passages and refer to it by the selected source handles.
Set coverage.status to "partial" only when the current question has both supported evidence and a specific unmet requirement. Retain useful selected spans and list the requirement under missing. An unrelated unknown does not establish a gap in the current question. Coverage describes this question only and cannot decide research acceptance.
`

// A separate prompt keeps existing manifest and effective-input hashes stable.
// Its caller includes the guidance before fixing the snapshot and input budget.
func selectionJSONObjectPrompt() string {
	return selectionPrompt + selectionJSONObjectGuidanceV1
}

const selectionSufficiencyGuidanceV2 = `

Question-scope examples (context-selection-sufficiency@2).
Map each required part to covered or to a concrete missing prerequisite. A supported negative answer is sufficient. Only comparing two current rules? Opposite clauses are enough to establish disagreement. Only one side read? Record that clause and the missing comparison; do not claim a verified conflict. Asked which rule to follow? Without applicable precedence, record that gap. Asked both? Record the known disagreement and the unresolved action separately as partial. Add applicable precedence evidence? Cite it and update the action judgment. Differences across editions alone are not a same-scope conflict. Coverage does not authorize execution or decide final review.
`
