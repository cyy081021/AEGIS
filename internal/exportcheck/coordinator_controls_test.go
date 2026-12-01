package exportcheck

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func coordinatorControls(values ...string) *[]string {
	copy := append([]string{}, values...)
	return &copy
}

func TestCoordinatorControlsOmittedAndExplicitEmptyAreDistinct(t *testing.T) {
	legacy := delegationTestPlan()
	if err := legacy.validateSpecialists(); err != nil {
		t.Fatalf("omitted coordinator subset should preserve legacy default: %v", err)
	}
	legacyRun := run{plan: legacy}
	if !legacyRun.controlAllowed("read_alpha") || !legacyRun.controlAllowed("read_beta") {
		t.Fatal("omitted coordinator subset must keep the legacy allowed controls")
	}

	denied := delegationTestPlan()
	denied.CoordinatorControls = coordinatorControls()
	if err := denied.validateSpecialists(); err != nil {
		t.Fatalf("an explicit empty subset should be valid with specialists: %v", err)
	}
	deniedRun := run{plan: denied}
	if deniedRun.controlAllowed("read_alpha") || deniedRun.controlAllowed("read_beta") {
		t.Fatal("explicit empty coordinator subset allowed a normal control")
	}
	visible := deniedRun.visibleControls()
	if len(visible) != 1 || visible[0].Control != "delegate_reviewer" {
		t.Fatalf("empty coordinator subset must retain delegation but hide normal controls: %+v", visible)
	}

	oldWire, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	newWire, err := json.Marshal(denied)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(oldWire), "coordinator_controls") || !strings.Contains(string(newWire), `"coordinator_controls":[]`) {
		t.Fatalf("omitted and explicit-empty JSON forms collapsed: omitted=%s explicit=%s", oldWire, newWire)
	}
	var roundTrip Plan
	if err := json.Unmarshal(newWire, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if roundTrip.CoordinatorControls == nil || len(*roundTrip.CoordinatorControls) != 0 {
		t.Fatal("explicit empty coordinator subset was lost during plan round trip")
	}
}

func TestCoordinatorAndWorkerUseIndependentExplicitSubsets(t *testing.T) {
	plan := delegationTestPlan()
	plan.CoordinatorControls = coordinatorControls("read_beta")
	if err := plan.validateSpecialists(); err != nil {
		t.Fatalf("valid coordinator subset rejected: %v", err)
	}
	parent := run{plan: plan}
	if !parent.controlAllowed("read_beta") || parent.controlAllowed("read_alpha") {
		t.Fatal("coordinator execution predicate did not enforce its explicit subset")
	}
	parentControls := parent.visibleControls()
	if len(parentControls) != 2 || parentControls[0].Control != "read_beta" || parentControls[1].Control != "delegate_reviewer" {
		t.Fatalf("parent view should include only its fixed control and existing delegation action: %+v", parentControls)
	}

	worker := run{plan: plan, checkpoint: checkpoint{Delegations: []Delegation{{State: "active", Specialist: "reviewer"}}}}
	if !worker.controlAllowed("read_alpha") || worker.controlAllowed("read_beta") {
		t.Fatal("worker permission must come only from SpecialistPlan.Controls")
	}
	workerControls := worker.visibleControls()
	if len(workerControls) != 1 || workerControls[0].Control != "read_alpha" {
		t.Fatalf("worker inherited coordinator controls or escaped its own subset: %+v", workerControls)
	}

	returned := run{plan: plan, checkpoint: checkpoint{Delegations: []Delegation{{State: "returned", Specialist: "reviewer"}}}}
	if !returned.controlAllowed("read_beta") || returned.controlAllowed("read_alpha") {
		t.Fatal("worker controls expanded the coordinator after assignment returned")
	}
	returnedControls := returned.visibleControls()
	if len(returnedControls) != 2 || returnedControls[0].Control != "read_beta" {
		t.Fatalf("returned parent view inherited a worker-only control: %+v", returnedControls)
	}
}

func TestCoordinatorControlsRequireResearchSpecialistContractAndPlanSubset(t *testing.T) {
	tests := []struct {
		name string
		plan Plan
	}{
		{name: "no delegation contract", plan: func() Plan {
			p := delegationTestPlan()
			p.DelegationContract = ""
			p.CoordinatorControls = coordinatorControls("read_alpha")
			return p
		}()},
		{name: "wrong profile", plan: func() Plan {
			p := delegationTestPlan()
			p.ResultProfile = agentruntime.RedTeamAction
			p.CoordinatorControls = coordinatorControls("read_alpha")
			return p
		}()},
		{name: "unknown control", plan: func() Plan {
			p := delegationTestPlan()
			p.CoordinatorControls = coordinatorControls("not_in_plan")
			return p
		}()},
		{name: "duplicate control", plan: func() Plan {
			p := delegationTestPlan()
			p.CoordinatorControls = coordinatorControls("read_alpha", "read_alpha")
			return p
		}()},
		{name: "non-operation action", plan: func() Plan {
			p := delegationTestPlan()
			p.CoordinatorControls = coordinatorControls("delegate_reviewer")
			return p
		}()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.plan.validateSpecialists(); !errors.Is(err, platform.ErrInvalid) {
				t.Fatalf("invalid coordinator subset accepted: %v", err)
			}
		})
	}
}
