package exportcheck

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	UpdateBlackboardControl = "update_blackboard"
	BlackboardNoteContract  = "blackboard-working-note@1"
	maxBlackboardNotes      = 12
	maxBlackboardModelNotes = 8
	maxBlackboardFocusRunes = 400
	maxBlackboardNoteRunes  = 600
	maxBlackboardKeyRunes   = 180
)

// BlackboardNote is a bounded, explicit shared-memory note written by
// Coordinator or an active Specialist to coordinate clues, handoffs, decisions,
// or warnings across concurrent research streams without mutating durable facts.
type BlackboardNote struct {
	ID         int    `json:"id"`
	Author     string `json:"author"`
	Kind       string `json:"kind"` // clue | decision | handoff | warning
	SurfaceKey string `json:"surface_key,omitempty"`
	Note       string `json:"note"`
	AtRound    int    `json:"at_round"`
}

type updateBlackboardArgs struct {
	ActiveFocus string `json:"active_focus,omitempty"`
	Kind        string `json:"kind,omitempty"`
	SurfaceKey  string `json:"surface_key,omitempty"`
	Note        string `json:"note,omitempty"`
}

func (r run) blackboardWriteEnabled() bool {
	return r.plan.DelegationContract == SpecialistDelegationContract && r.plan.ResearchStateVersion >= ResearchStateVersionV3
}

func admitBlackboardUpdate(r *run, d *Delegation, arguments map[string]json.RawMessage) error {
	if !r.blackboardWriteEnabled() {
		return platform.Reason(platform.ErrInvalid, "blackboard_update_not_enabled")
	}
	raw, err := json.Marshal(arguments)
	if err != nil || len(raw) > 4096 {
		return platform.Reason(platform.ErrInvalid, "blackboard_update_invalid")
	}
	var args updateBlackboardArgs
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&args) != nil || dec.Decode(new(any)) != io.EOF {
		return platform.Reason(platform.ErrInvalid, "blackboard_update_invalid")
	}
	focus := strings.TrimSpace(args.ActiveFocus)
	note := strings.TrimSpace(args.Note)
	surfaceKey := strings.TrimSpace(args.SurfaceKey)
	if focus == "" && note == "" {
		return platform.Reason(platform.ErrInvalid, "blackboard_update_empty")
	}
	if focus != "" {
		if d != nil {
			return platform.Reason(platform.ErrForbidden, "blackboard_focus_coordinator_only")
		}
		if utf8.RuneCountInString(focus) > maxBlackboardFocusRunes {
			return platform.Reason(platform.ErrInvalid, "blackboard_focus_too_long")
		}
		r.BlackboardFocus = focus
	}
	if note != "" {
		if utf8.RuneCountInString(note) > maxBlackboardNoteRunes {
			return platform.Reason(platform.ErrInvalid, "blackboard_note_too_long")
		}
		if utf8.RuneCountInString(surfaceKey) > maxBlackboardKeyRunes {
			return platform.Reason(platform.ErrInvalid, "blackboard_surface_key_too_long")
		}
		kind := strings.ToLower(strings.TrimSpace(args.Kind))
		if kind == "" {
			kind = "clue"
		}
		switch kind {
		case "clue", "decision", "handoff", "warning":
		default:
			return platform.Reason(platform.ErrInvalid, "blackboard_note_kind_invalid")
		}
		author := "coordinator"
		if d != nil {
			author = d.Specialist
		}
		nextID := 1
		if n := len(r.BlackboardNotes); n > 0 {
			nextID = r.BlackboardNotes[n-1].ID + 1
		}
		r.BlackboardNotes = append(r.BlackboardNotes, BlackboardNote{
			ID:         nextID,
			Author:     author,
			Kind:       kind,
			SurfaceKey: surfaceKey,
			Note:       note,
			AtRound:    len(r.Invocations),
		})
		if len(r.BlackboardNotes) > maxBlackboardNotes {
			r.BlackboardNotes = append([]BlackboardNote(nil), r.BlackboardNotes[len(r.BlackboardNotes)-maxBlackboardNotes:]...)
		}
	}
	return nil
}

// applyBlackboardSidecar persists an optional zero-extra-turn blackboard_note
// attached to any valid research-step round (act, propose, check, or finish).
// It enforces the same role and length bounds as update_blackboard, ignores
// notes when v3 blackboard writes are disabled, and refuses specialist
// attempts to overwrite global active_focus without aborting the primary turn.
func applyBlackboardSidecar(r *run, d *Delegation, block *agentruntime.ResearchBlackboardNoteBlock) bool {
	if r == nil || block == nil || !r.blackboardWriteEnabled() {
		return false
	}
	updated := false
	if focus := strings.TrimSpace(block.ActiveFocus); focus != "" {
		if d != nil {
			log.Printf("research run %d: ignoring specialist %q sidecar active_focus (coordinator-only)", r.id, d.Specialist)
		} else if utf8.RuneCountInString(focus) <= maxBlackboardFocusRunes {
			r.BlackboardFocus = focus
			updated = true
		}
	}
	if note := strings.TrimSpace(block.Note); note != "" {
		surfaceKey := strings.TrimSpace(block.SurfaceKey)
		if utf8.RuneCountInString(note) > maxBlackboardNoteRunes {
			runes := []rune(note)
			note = string(runes[:maxBlackboardNoteRunes-1]) + "…"
		}
		if utf8.RuneCountInString(surfaceKey) > maxBlackboardKeyRunes {
			runes := []rune(surfaceKey)
			surfaceKey = string(runes[:maxBlackboardKeyRunes])
		}
		kind := strings.ToLower(strings.TrimSpace(block.Kind))
		if kind == "" {
			kind = "clue"
		}
		switch kind {
		case "clue", "decision", "handoff", "warning":
			author := "coordinator"
			if d != nil {
				author = d.Specialist
			}
			nextID := 1
			if n := len(r.BlackboardNotes); n > 0 {
				nextID = r.BlackboardNotes[n-1].ID + 1
			}
			r.BlackboardNotes = append(r.BlackboardNotes, BlackboardNote{
				ID:         nextID,
				Author:     author,
				Kind:       kind,
				SurfaceKey: surfaceKey,
				Note:       note,
				AtRound:    len(r.Invocations),
			})
			if len(r.BlackboardNotes) > maxBlackboardNotes {
				r.BlackboardNotes = append([]BlackboardNote(nil), r.BlackboardNotes[len(r.BlackboardNotes)-maxBlackboardNotes:]...)
			}
			updated = true
		}
	}
	return updated
}

func recentBlackboardNotes(notes []BlackboardNote, limit int) []BlackboardNote {
	if len(notes) == 0 || limit <= 0 {
		return nil
	}
	if len(notes) <= limit {
		return append([]BlackboardNote(nil), notes...)
	}
	return append([]BlackboardNote(nil), notes[len(notes)-limit:]...)
}
