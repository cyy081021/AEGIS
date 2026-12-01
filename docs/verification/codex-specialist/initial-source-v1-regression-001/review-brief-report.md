# Research run review

This report combines saved agent assessments, their fixed evidence, and the research ledger. A saved model finding is an agent-assessed candidate supported by the listed evidence; it is not a formal independent review decision. Formal review is separate and does not gate continued research execution. Answered questions, model statements, and worker summaries do not alone establish a vulnerability.

## Run

- Brief contract version: 1
- Run ID: 2
- Run contract version: 1
- Revision: 19
- State: finished
- Goal ID: 1 (version 1)
- Recorded reason: model\_finished

## Agent-assessed candidate findings

These assessments were recorded by the agent with fixed evidence. Their presence does not mean a formal independent review has confirmed them.

### Candidate 1: The fixed exporter preserved count 9 in the supplied sample

- Assessment contract: finding\-assessment@1
- Question key: q\-46b214c4b459a9015ec59c6a34f1a216cf1c9b72fd651370906af06aae43cca5
- Severity: informational
- Severity basis: The actual authorized sample preserved the supplied value; the result shows no harmful behavior\.
- Impact: The tested input&\#39;s positive count was preserved in stdout\.
#### Conditions

- The observation is limited to the pinned exporter and supplied second\-sample input\.

#### Reproduction

- Run the pinned a\-export\-v1 with the supplied second\-sample input\.
- Compare the actual stdout count with the input count 9\.

- Remediation: No corrective change is indicated by this informational observation\.
- Agent Finding ID: 2
- Conclusion identity: ID 4, version 1
- Assessment Artifact identity: ID 10, version 1
- Assessment SHA-256: 940fc91209e84701ba4dc908cd52b792103b088ce9ecddbe05823f901df17936
- Evidence-set version: 1
- Source Invocation ID: 7
- Fixed snapshot ID: 4
- Fixed evidence references:
  - Kind material, ID 3, version 1; byte range [0, 176); source SHA-256 2efa639ae0ca5c0d725e8ed79e386b0543fa5eb75bb15b0617e05bd9368afd9a; excerpt SHA-256 2efa639ae0ca5c0d725e8ed79e386b0543fa5eb75bb15b0617e05bd9368afd9a
  - Kind observation, ID 2, version 1; byte range [0, 73); source SHA-256 02db7ead7d84da223ed1b727ace5f27ff376339eb8662da2788bf7ded35d621b; excerpt SHA-256 02db7ead7d84da223ed1b727ace5f27ff376339eb8662da2788bf7ded35d621b

## Model output and provenance

- Final run invocation ID: 8
- Fixed snapshot ID: 4
- Result schema: research\-step (version 1)
- Model judgment: finished
- Model summary (context only; not evidence): The fixed exporter preserved count 9 for the supplied sample\. The informational candidate is scoped to that observation and is not a vulnerability finding\.

### Fixed sources

- Citation 1: kind execution\_output, ID 6, version 1; role second\_sample\-stdout; representation original\_excerpt; byte range [0, 37); excerpt SHA-256 c02ff6804bb09bf908b64fe421b10facf774fed553e86418558a5ad0f7cd45c6; execution output 1, role stdout, ordinal 0
- Citation 2: kind observation, ID 2, version 1; role second\_sample\-observation; representation original\_excerpt; byte range [0, 73); excerpt SHA-256 02db7ead7d84da223ed1b727ace5f27ff376339eb8662da2788bf7ded35d621b
- Citation 3: kind material, ID 3, version 1; role initial\-claim; representation original\_excerpt; byte range [0, 176); excerpt SHA-256 2efa639ae0ca5c0d725e8ed79e386b0543fa5eb75bb15b0617e05bd9368afd9a
- Citation 4: kind artifact, ID 5, version 1; role second\_sample\-input; representation original\_excerpt; byte range [0, 52); excerpt SHA-256 9d7290121e98e3a4499d168c8036876e8c5801f8b7d5867b059070643dbe5a0c

## Questions and recorded outcomes

### Question q\-46b214c4b459a9015ec59c6a34f1a216cf1c9b72fd651370906af06aae43cca5

- Statement: The pinned exporter preserves count=9 for the supplied second sample\.
- State: answered
- Check reproduce: outcome supports; basis The authorized second export returned the supplied positive count 9 unchanged\.
  - Fixed evidence: kind observation, ID 2, version 1; byte range [0, 73); source SHA-256 02db7ead7d84da223ed1b727ace5f27ff376339eb8662da2788bf7ded35d621b; excerpt SHA-256 02db7ead7d84da223ed1b727ace5f27ff376339eb8662da2788bf7ded35d621b

## Specialist assignments

Assignment summaries are contextual worker reports, not raw evidence. Only the fixed result sources listed for an assignment are traceable evidence references.

### Assignment 1: output\_reader

- Question: q\-46b214c4b459a9015ec59c6a34f1a216cf1c9b72fd651370906af06aae43cca5
- Purpose: Deterministic initial\-source acceptance fixture\.
- State: returned
- Originating run invocation: 3
- Input snapshot: 2
- Specialist manifest: ID 4, version 4, SHA-256 acad27f35a2911fe607bd7e72030a924868f9af74805a5159b55cb5e1aaef0ef
- Capability pin: words@1, epoch 1
- Final worker invocation: 6
- Worker result snapshot: 4
- Worker summary (context only; not raw evidence): The actual second export preserved count 9\.
- Fixed result sources:
  - Citation 2 from invocation 6, snapshot 4: kind observation, ID 2, version 1; origin explicit; role second\_sample\-observation; representation original\_excerpt; original SHA-256 02db7ead7d84da223ed1b727ace5f27ff376339eb8662da2788bf7ded35d621b; byte range [0, 73); excerpt SHA-256 02db7ead7d84da223ed1b727ace5f27ff376339eb8662da2788bf7ded35d621b

