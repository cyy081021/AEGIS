package coreb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type dispatchContract struct {
	metered             bool
	selectionJSONObject bool
	provider            agentruntime.ContractProvider
	pin                 agentruntime.ContractPin
	payload             []byte
	expectedTokens      int
	cloud               *agentruntime.CloudDeployment
	signedReference     bool
}

// Revalidate identities and the capacity measurement for the saved effective
// messages after an accepted call acquires its invocation owner lock.
func (s Store) preflight(ctx context.Context, tx *sql.Tx, p pending, input []byte, provider, model string, count int) (dispatchContract, string, error) {
	var d dispatchContract
	dispatchStage(ctx, "preflight_wire")
	if reason, err := s.verifyWireImport(ctx, tx, p, input, count); err != nil || reason != "" {
		return d, reason, err
	}
	dispatchStage(ctx, "preflight_history")
	if reason, err := s.verifyDispatchHistory(ctx, tx, p, input); err != nil || reason != "" {
		return d, reason, err
	}
	dispatchStage(ctx, "preflight_contract")
	var version int
	var userSeq int64
	var byteLimit int
	var roleReasoning string
	var raw, r []byte
	var pinned sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT m.contract_version,m.contracts,m.capacity_sha256,i.capacity,i.user_seq,coalesce((m.snapshot->'config'->>'budget')::int,0),coalesce(m.snapshot->'config'->>'reasoning_effort','')
        FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
        JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
        WHERE i.project_id=$1 AND i.id=$2`, p.project, p.invocation).Scan(&version, &raw, &pinned, &r, &userSeq, &byteLimit, &roleReasoning); err != nil {
		return d, "", err
	}
	if version == 1 && len(r) == 0 {
		// Pending legacy rows accepted before this deployment have no historic token
		// evidence. Require fresh submission on a newly gated real deployment.
		if s.Capacity != nil && provider == "local" {
			return d, "input_changed", nil
		}
		return d, "", nil
	}
	d.metered = true
	var contracts Contracts
	var prior modelcapacity.Report
	if json.Unmarshal(r, &prior) != nil {
		return d, "input_changed", nil
	}
	counter := s.capacityFor(provider)
	if counter == nil {
		return d, "counter_unavailable", nil
	}
	if counter.Digest() != prior.ContractSHA256 || (version == 2 && pinned.String != prior.ContractSHA256) {
		return d, "deployment_changed", nil
	}
	prov, ok := s.Providers[provider].(agentruntime.ContractProvider)
	if !ok || prov.Identity() != model {
		return d, "unsupported_result_contract", nil
	}
	registered, _, _ := agentruntime.ResultContract("archive-draft")
	if version == 2 {
		if json.Unmarshal(raw, &contracts) != nil {
			return d, "input_changed", nil
		}
		registered, _, ok = agentruntime.ResultContract(contracts.Result.Key)
		if !ok || registered != contracts.Result {
			return d, "unsupported_result_contract", nil
		}
		if contracts.Protocol == signedReferenceProtocol() || contracts.SignedReferenceGrant != "" {
			if contracts.Protocol != signedReferenceProtocol() || !agentcap.SignedReferenceFixture ||
				contracts.SignedReferenceGrant != agentcap.SkillReferenceModelUseKey || provider != "local" ||
				registered.Key != agentruntime.DocumentReview {
				return d, "unsupported_result_contract", nil
			}
			d.signedReference = true
		} else if cloud, ok := agentruntime.CloudInfo(s.Providers[provider]); ok {
			if contracts.Protocol != cloudProtocol(cloud.Protocol) || !agentruntime.CloudResult(registered.Key) ||
				prior.CountMode != "cloud_message_bytes@1" {
				return d, "unsupported_result_contract", nil
			}
			eff, ok := cloud.WithReasoningEffort(roleReasoning)
			if !ok {
				return d, "unsupported_result_contract", nil
			}
			d.cloud = &eff
		} else if contracts.Protocol != strictProtocol() {
			if contracts.Protocol != selectorJSONObjectProtocol() || !agentruntime.IsContextSelection(registered.Key) || !prov.SelectionJSONObjectEnabled() {
				return d, "unsupported_result_contract", nil
			}
			d.selectionJSONObject = true
		}
	}
	dispatchStage(ctx, "preflight_sources")
	if agentruntime.IsContextSelection(registered.Key) || agentruntime.IsFixedResearchResult(registered.Key) {
		var messages []agentruntime.Message
		if json.Unmarshal(input, &messages) != nil {
			return d, "input_changed", nil
		}
		if reason, err := s.verifyFixedTurnSources(ctx, tx, p, messages, count, false); err != nil || reason != "" {
			return d, reason, err
		}
	}
	dispatchStage(ctx, "preflight_capacity")
	counted, err := counter.Check(ctx, input)
	if errors.Is(err, modelcapacity.ErrBudgetExceeded) {
		return d, "budget_exceeded", nil
	}
	if err != nil {
		dispatchFailure(ctx, err)
		return d, "counter_unavailable", nil
	}
	if counted.CountMode != prior.CountMode || counted.MessagesSHA256 != prior.MessagesSHA256 || counted.RenderedSHA256 != prior.RenderedSHA256 ||
		counted.TokenIDsSHA256 != prior.TokenIDsSHA256 || counted.InputTokens != prior.InputTokens ||
		counted.InputBytes != prior.InputBytes || counted.MaxInputBytes != prior.MaxInputBytes {
		return d, "input_changed", nil
	}
	// The Token window is frozen on the first invocation of every new v2
	// conversation, including research steps and workers. Verify it for any
	// receipt that carries the policy (or for a later turn whose first receipt
	// does). Legacy conversations without a policy keep their old behavior.
	var saved struct {
		Window *documentContextWindow `json:"document_context_window"`
	}
	if json.Unmarshal(r, &saved) != nil {
		return d, "input_changed", nil
	}
	var policy documentWindowPolicy
	if userSeq == 1 {
		if saved.Window != nil {
			policy = saved.Window.documentWindowPolicy
		}
	} else {
		var e error
		policy, e = readDocumentWindow(ctx, tx, p.project, p.conversation)
		if e != nil {
			return d, "", e
		}
	}
	if saved.Window != nil || policy.Version != 0 {
		if !policy.supported() || saved.Window == nil {
			return d, "input_changed", nil
		}
		current := measureDocumentWindow(policy, counted, len(input), byteLimit)
		if !reflect.DeepEqual(current, *saved.Window) {
			return d, "input_changed", nil
		}
		if current.MessageBytes > current.ProfileByteLimit {
			return d, "profile_byte_limit", nil
		}
		if current.exceedsTokens(counted) {
			return d, "budget_exceeded", nil
		}
	}
	dispatchStage(ctx, "preflight_request_prepare")
	var payload []byte
	if d.selectionJSONObject {
		payload, err = prov.PrepareSelectionJSONObject(input, registered, counted.OutputReserve, p.invocation, count)
	} else if version == 2 && d.cloud != nil {
		if cloudProv, ok := prov.(agentruntime.CloudContractProvider); ok {
			payload, err = cloudProv.PrepareCloudContract(input, registered, p.invocation, count, *d.cloud)
		} else {
			payload, err = prov.PrepareContract(input, registered, counted.OutputReserve, p.invocation, count)
		}
	} else if version == 2 {
		payload, err = prov.PrepareContract(input, registered, counted.OutputReserve, p.invocation, count)
	} else {
		payload, err = prov.PrepareArchive(input, count, counted.OutputReserve)
	}
	if err != nil {
		dispatchFailure(ctx, err)
		return d, "unsupported_result_contract", nil
	}
	if d.cloud != nil {
		var wire struct {
			Messages json.RawMessage `json:"messages"`
		}
		if json.Unmarshal(payload, &wire) != nil || !bytes.Equal(wire.Messages, input) {
			return d, "input_changed", nil
		}
	}
	d.provider = prov
	d.pin = registered
	d.payload = payload
	d.expectedTokens = counted.InputTokens
	return d, "", nil
}

func rejectPrepared(ctx context.Context, tx *sql.Tx, p pending, reason string) error {
	return rejectPreparedWithAudit(ctx, tx, p, reason, reason)
}

func rejectPreparedWithAudit(ctx context.Context, tx *sql.Tx, p pending, status, reason string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE coreb_invocations SET state='input_rejected',capacity_status=$3,finished_at=clock_timestamp()
        WHERE project_id=$1 AND id=$2 AND state='accepted'`, p.project, p.invocation, status); err != nil {
		return err
	}
	if err := platform.Audit(ctx, tx, p.project, "coreb.invocation."+reason, p.invocation); err != nil {
		return err
	}
	return tx.Commit()
}
func requestHash(payload []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(payload))
}
