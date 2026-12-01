#!/usr/bin/env bash
set -euo pipefail
export PATH=/usr/lib/go-1.26/bin:/usr/lib/postgresql/18/bin:/usr/local/bin:/usr/bin:/bin
export GOFLAGS=-buildvcs=false
export PGBIN=/usr/lib/postgresql/18/bin
export PYTHONDONTWRITEBYTECODE=1
gofmt -w internal/question/evidence.go internal/exportcheck/question_evidence.go internal/exportcheck/question_citation_guidance.go internal/exportcheck/question_citation_guidance_test.go internal/exportcheck/context_a03.go internal/contextmanager/research_state.go internal/coreb/admission.go internal/coreb/research_state_binding_test.go
go test -race -count=1 ./... 2>&1 | tee work/citation-usability-fix-001/go-race.log
go vet ./... 2>&1 | tee work/citation-usability-fix-001/go-vet.log
python3 integration/specialist_initial_source.py --out work/citation-usability-fix-001/service-acceptance 2>&1 | tee work/citation-usability-fix-001/service-acceptance.log
sh integration/verify_v041.sh 2>&1 | tee work/citation-usability-fix-001/legacy-short.log
