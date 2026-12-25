package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/lib/pq"
)

const (
	defaultFallbackBudgetBytes = 220000
	minFixedOverheadBytes      = 14000
	defaultFixedOverheadBytes  = 32000
)

type budgetCalibrationInput struct {
	ConfigBudgetBytes       int
	DeploymentMaxInputBytes int
	ContextWindowTokens     int
	MaxGenerationTokens     int
	LastWireBytes           int
	LastInputTokens         int
	LastDeliveredSourceBytes int
	InvocationCount         int
	ActionCount             int
	DelegationCount         int
}

// computeCalibratedSelectionBudget derives a SelectionBudget from actual
// manifest/deployment configuration, pre-send non-source overhead estimation,
// and provider-reported usage calibration (bytes-per-token against context
// window when online APIs return unknown exact preflight token counts).
func computeCalibratedSelectionBudget(in budgetCalibrationInput) contextmanager.SelectionBudget {
	available := defaultFallbackBudgetBytes
	if in.ConfigBudgetBytes > 0 {
		available = in.ConfigBudgetBytes
	}
	if in.DeploymentMaxInputBytes > 0 && (in.ConfigBudgetBytes <= 0 || in.DeploymentMaxInputBytes < available) {
		available = in.DeploymentMaxInputBytes
	}

	// Calibrate effective byte ceiling against provider context window using
	// observed bytes/token ratio from the most recent completed provider receipt.
	if in.ContextWindowTokens > 0 && in.LastWireBytes > 0 && in.LastInputTokens > 0 {
		bpt := float64(in.LastWireBytes) / float64(in.LastInputTokens)
		if bpt < 1.5 {
			bpt = 1.5
		} else if bpt > 6.0 {
			bpt = 6.0
		}
		usableTokens := in.ContextWindowTokens - max(in.MaxGenerationTokens, 2048)
		if usableTokens > 1024 {
			if calibratedBytes := int(float64(usableTokens) * bpt); calibratedBytes > 0 && calibratedBytes < available {
				available = calibratedBytes
			}
		}
	}

	// Keep a 10% safety margin below hard wire/config ceilings so deterministic
	// watermark shrinkage fires before Core-B's hard profile_byte_limit rejection.
	if available > 16384 {
		available = (available * 90) / 100
	}

	// Pre-send non-source fixed overhead estimation (system prompt + state JSON +
	// assistant/user working history), calibrated upward by actual observed wire.
	estimatedOverhead := defaultFixedOverheadBytes +
		in.InvocationCount*1400 +
		in.ActionCount*650 +
		in.DelegationCount*900
	if in.LastWireBytes > 0 {
		observedNonSource := in.LastWireBytes - in.LastDeliveredSourceBytes
		if observedNonSource > estimatedOverhead {
			estimatedOverhead = observedNonSource
		}
	}
	if estimatedOverhead < minFixedOverheadBytes {
		estimatedOverhead = minFixedOverheadBytes
	}
	// Preserve real observed non-source overhead (up to 85% of available budget)
	// so long append-only histories trigger timely source folding instead of
	// under-reporting overhead and crossing the hard MaxInputBytes wall.
	if maxOverhead := (available * 85) / 100; maxOverhead > 0 && estimatedOverhead > maxOverhead {
		estimatedOverhead = maxOverhead
	}

	return contextmanager.SelectionBudget{
		BudgetBasis:      contextmanager.BudgetBasisProfileBytesFallback,
		Available:        available,
		FixedOverhead:    estimatedOverhead,
		HighWatermarkPct: 85,
		LowWatermarkPct:  65,
	}
}

func (s *Service) resolveAudienceSelectionBudget(ctx context.Context, tx *sql.Tx, r run, estimatedSourceBytes int) contextmanager.SelectionBudget {
	b, _ := s.resolveAudienceSelectionBudgetWithWire(ctx, tx, r, estimatedSourceBytes)
	return b
}

func (s *Service) resolveAudienceSelectionBudgetWithWire(ctx context.Context, tx *sql.Tx, r run, estimatedSourceBytes int) (contextmanager.SelectionBudget, int) {
	in := budgetCalibrationInput{
		LastDeliveredSourceBytes: estimatedSourceBytes,
		InvocationCount:          len(r.Invocations),
		ActionCount:              len(r.Actions),
		DelegationCount:          len(r.Delegations),
	}
	if tx == nil || r.project <= 0 {
		return computeCalibratedSelectionBudget(in), 0
	}

	manifestID := r.plan.ManifestID
	if d := r.activeDelegation(); d != nil && d.Pin.ManifestID > 0 {
		manifestID = d.Pin.ManifestID
	}
	if manifestID > 0 {
		if m, err := coreb.ReadManifestTx(ctx, tx, r.project, manifestID); err == nil {
			if m.Snapshot.Config.Budget > 0 {
				in.ConfigBudgetBytes = int(m.Snapshot.Config.Budget)
			}
		}
	}

	// Read latest completed provider dispatch for this run to calibrate against
	// deployment limits and actual provider-reported input_tokens.
	if len(r.Invocations) > 0 {
		ids := make([]int64, 0, len(r.Invocations))
		for _, inv := range r.Invocations {
			if inv.ID > 0 && (r.ConversationID == 0 || inv.ConversationID == r.ConversationID) {
				ids = append(ids, inv.ID)
			}
		}
		if len(ids) > 0 && s.DB != nil {
			var wireBytes sql.NullInt64
			var receiptRaw, deployRaw []byte
			err := s.DB.QueryRowContext(ctx, `
				SELECT octet_length(d.request_body), coalesce(d.receipt,'null'::jsonb), coalesce(d.deployment,'null'::jsonb)
				FROM coreb_provider_dispatches d
				WHERE d.project_id=$1 AND d.invocation_id = ANY($2::bigint[])
				ORDER BY d.invocation_id DESC LIMIT 1`,
				r.project, pq.Array(ids)).Scan(&wireBytes, &receiptRaw, &deployRaw)
			if err == nil {
				if wireBytes.Valid && wireBytes.Int64 > 0 {
					in.LastWireBytes = int(wireBytes.Int64)
				}
				var dep struct {
					agentruntime.CloudDeployment
					ContextWindow int `json:"context_window"`
				}
				if len(deployRaw) > 0 && string(deployRaw) != "null" && json.Unmarshal(deployRaw, &dep) == nil {
					if dep.MaxInputBytes > 0 {
						in.DeploymentMaxInputBytes = dep.MaxInputBytes
					}
					if dep.ContextWindow > 0 {
						in.ContextWindowTokens = dep.ContextWindow
					}
					if dep.MaxOutput > 0 {
						in.MaxGenerationTokens = dep.MaxOutput
					}
				}
				var receipt struct {
					Usage *struct {
						InputTokens int `json:"input_tokens"`
					} `json:"usage"`
				}
				if len(receiptRaw) > 0 && string(receiptRaw) != "null" && json.Unmarshal(receiptRaw, &receipt) == nil && receipt.Usage != nil {
					in.LastInputTokens = receipt.Usage.InputTokens
				}
			}
		}
	}
	return computeCalibratedSelectionBudget(in), in.LastWireBytes
}
