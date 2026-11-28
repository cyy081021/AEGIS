package coreb

import (
	"context"
	"errors"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type ManifestAssemblyView struct {
	ContractVersion int      `json:"contract_version"`
	Manifest        Manifest `json:"manifest"`
	Reconstruction  string   `json:"reconstruction"`
	Configuration   string   `json:"configuration"`
	Reason          string   `json:"reason,omitempty"`
}

func (s Store) InspectManifestAssembly(ctx context.Context, p, id int64) (ManifestAssemblyView, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ManifestAssemblyView{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "viewer"); err != nil {
		return ManifestAssemblyView{}, err
	}
	m, err := readManifest(ctx, tx, p, id)
	if err != nil {
		return ManifestAssemblyView{}, err
	}
	view := ManifestAssemblyView{ContractVersion: 1, Manifest: m, Reconstruction: "legacy", Configuration: "not_checked"}
	if m.Snapshot.Assembly == nil {
		return view, tx.Commit()
	}
	if _, err = agentconfig.RebuildAssembly(ctx, tx, p, m.Snapshot); err != nil {
		return ManifestAssemblyView{}, err
	}
	view.Reconstruction = "verified"
	view.Configuration = "compatible"
	err = agentconfig.CheckAssembly(ctx, tx, p, m.Snapshot.Assembly)
	if errors.Is(err, platform.ErrConflict) {
		view.Configuration = "blocked"
		var why interface{ SafeReason() string }
		if errors.As(err, &why) {
			view.Reason = why.SafeReason()
		}
	} else if err != nil {
		return ManifestAssemblyView{}, err
	}
	if view.Configuration == "compatible" && m.ContractVersion == 2 {
		if reason := s.assemblyDeploymentReason(m); reason != "" {
			view.Configuration, view.Reason = "blocked", reason
		}
	}
	return view, tx.Commit()
}

func (s Store) assemblyDeploymentReason(m Manifest) string {
	counter := s.capacityFor(m.Snapshot.Provider)
	if counter == nil {
		return "counter_unavailable"
	}
	if counter.Digest() != m.CapacitySHA {
		return "deployment_changed"
	}
	provider, ok := s.Providers[m.Snapshot.Provider].(agentruntime.ContractProvider)
	if !ok || provider.Identity() != m.Snapshot.Model {
		return "provider_model_unavailable"
	}
	if m.Contracts == nil {
		return "unsupported_result_contract"
	}
	result, _, supported := agentruntime.ResultContract(m.Contracts.Result.Key)
	if !supported || result != m.Contracts.Result {
		return "unsupported_result_contract"
	}
	if cloud, isCloud := agentruntime.CloudInfo(provider); isCloud {
		if m.Contracts.Protocol != cloudProtocol(cloud.Protocol) || !agentruntime.CloudResult(result.Key) {
			return "provider_protocol_unavailable"
		}
	} else if m.Contracts.Protocol == selectorJSONObjectProtocol() && !provider.SelectionJSONObjectEnabled() {
		return "selector_provider_protocol_unavailable"
	}
	return ""
}
