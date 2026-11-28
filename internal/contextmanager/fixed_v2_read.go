package contextmanager

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Inspect the complete stream, even if the requested bytes are near the start.
// Retained bytes are bounded by the requested interval independently of file size.
type fixedRangeWriter struct {
	interval *ByteRange
	text     cappedBuffer
	value    bytes.Buffer
	offset   int64
}

func (w *fixedRangeWriter) Write(b []byte) (int, error) {
	n := len(b)
	if w.interval != nil {
		w.text.inspectText(b)
		lo := max(int64(0), w.interval.Start-w.offset)
		hi := min(int64(n), w.interval.End-w.offset)
		if lo < hi {
			w.value.Write(b[lo:hi])
		}
	}
	w.offset += int64(n)
	return n, nil
}

func resolveTyped(ctx context.Context, tx *sql.Tx, p int64, s FixedSourceV2, blobs artifact.Store) (ResolvedFixedSource, error) {
	out := ResolvedFixedSource{FixedSourceV2: s}
	interval := s.Range
	if s.Representation == "converted_text" && interval == nil {
		interval = &ByteRange{0, MaxItemBytes}
	}
	w := fixedRangeWriter{interval: interval}
	digest := sha256.New()
	dst := io.MultiWriter(digest, &w)
	switch s.Kind {
	case "artifact", "execution_output":
		if s.SignedReference == nil {
			meta, err := blobs.StreamToTx(ctx, tx, p, s.ID, s.Version, dst)
			if err != nil {
				return out, err
			}
			if int64(meta.ByteLength) != w.offset || meta.SHA256 != s.OriginalSHA256 {
				return out, platform.Reason(platform.ErrConflict, "source_digest_changed")
			}
			out.Name = meta.Name
		} else {
			doc, err := agentcap.ReadSkillDocument(ctx, tx, blobs, p, s.SignedReference.ReleaseID, false)
			if err != nil && doc.Release.ID == 0 && !errors.Is(err, sql.ErrNoRows) {
				return out, err
			}
			if reason := checkSignedIdentity(s, doc); reason != nil {
				return out, reason
			}
			if err != nil {
				return out, err
			}
			if _, err = dst.Write(doc.Content); err != nil {
				return out, err
			}
			out.Name, out.SignedReferenceKeyID = doc.ArtifactName, doc.Release.KeyID
		}
		var err error
		out.Output, out.Lineage, err = FixedOutputParents(ctx, tx, p, s.ID, s.Version)
		if err != nil {
			return out, err
		}
		if s.Kind == "execution_output" && out.Output == nil {
			return out, platform.Reason(platform.ErrInvalid, "unrecorded_output")
		}
	case "material":
		var body string
		if err := tx.QueryRowContext(ctx, `SELECT name,body FROM materials WHERE project_id=$1 AND id=$2`, p, s.ID).Scan(&out.Name, &body); err != nil {
			return out, err
		}
		if _, err := io.WriteString(dst, body); err != nil {
			return out, err
		}
	case "observation", "fact":
		var label string
		parent := FixedSourceParent{Kind: "artifact", Relation: "registered_source", Role: "source"}
		err := tx.QueryRowContext(ctx, `SELECT n.node_key,v.label,v.artifact_id,v.artifact_version,encode(a.sha256,'hex')
          FROM graph_nodes n JOIN graph_node_versions v ON (v.project_id,v.node_id,v.graph)=(n.project_id,n.id,n.graph)
          JOIN artifact_versions a ON (a.project_id,a.artifact_id,a.version)=(v.project_id,v.artifact_id,v.artifact_version)
          WHERE n.project_id=$1 AND n.id=$2 AND n.graph='exploration' AND n.kind=$4 AND v.version=$3`, p, s.ID, s.Version, s.Kind).
			Scan(&out.Name, &label, &parent.ID, &parent.Version, &parent.SHA256)
		if err != nil {
			return out, err
		}
		out.Lineage = []FixedSourceParent{parent}
		if _, err = io.WriteString(dst, label); err != nil {
			return out, err
		}
	case "review":
		var err error
		var rationale string
		out.Review, rationale, err = readFixedReview(ctx, tx, p, s.ID, s.Version)
		if err != nil {
			return out, err
		}
		out.Name = "Recorded review"
		if _, err = io.WriteString(dst, rationale); err != nil {
			return out, err
		}
	default:
		return out, platform.ErrInvalid
	}
	if hex.EncodeToString(digest.Sum(nil)) != s.OriginalSHA256 {
		return out, platform.Reason(platform.ErrConflict, "source_digest_changed")
	}
	out.ByteLength = w.offset
	if s.Representation == "metadata" {
		return out, nil
	}
	parsed := out.Output != nil && out.Output.Role == "parsed"
	if parsed != (s.Representation == "converted_text") || parsed && len(out.Lineage) == 0 {
		return out, platform.Reason(platform.ErrInvalid, "unproven_representation")
	}
	if s.Range == nil {
		// Unranged converted text denotes the entire archived conversion.
		// Never substitute a prefix if the complete output exceeds the bound.
		if w.offset == 0 || w.offset > MaxItemBytes {
			return out, platform.Reason(platform.ErrInvalid, "invalid_fixed_range")
		}
		out.Range = &ByteRange{0, w.offset}
	}
	if out.Range.End > w.offset || w.text.binary || w.text.pendingLen != 0 || !utf8.Valid(w.value.Bytes()) {
		return out, platform.Reason(platform.ErrInvalid, "invalid_fixed_text")
	}
	if sumHex(w.value.Bytes()) != s.ExcerptSHA256 {
		return out, platform.Reason(platform.ErrConflict, "excerpt_digest_changed")
	}
	out.Content = w.value.String()
	return out, nil
}

// FixedOutputParents resolves only explicit, recorded output membership in an authorized transaction. No material ID, equal
// digest, or temporal proximity can establish an execution relationship.
func FixedOutputParents(ctx context.Context, tx *sql.Tx, p, id, version int64) (*FixedOutputRef, []FixedSourceParent, error) {
	rows, err := tx.QueryContext(ctx, `SELECT execution_id,role,ordinal FROM execution_output_members
        WHERE project_id=$1 AND artifact_id=$2 AND artifact_version=$3 ORDER BY execution_id,role,ordinal LIMIT 2`, p, id, version)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var member *FixedOutputRef
	for rows.Next() {
		if member != nil {
			return nil, nil, platform.Reason(platform.ErrConflict, "ambiguous_output_member")
		}
		member = &FixedOutputRef{}
		if err = rows.Scan(&member.ExecutionID, &member.Role, &member.Ordinal); err != nil {
			return nil, nil, err
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	rows.Close()
	if member == nil {
		return nil, nil, nil
	}
	rows, err = tx.QueryContext(ctx, `SELECT m.relation,m.role,m.ordinal,m.artifact_id,m.artifact_version,encode(v.sha256,'hex'),m.recipe
       FROM (
          SELECT 'execution_input' AS relation,i.role,i.ordinal,i.artifact_id,i.artifact_version,d.recipe
          FROM r1_output_derivations d JOIN execution_input_members i
            ON (i.project_id,i.execution_id,i.role,i.ordinal)=(d.project_id,d.execution_id,d.input_role,d.input_ordinal)
          WHERE (d.project_id,d.execution_id,d.output_role,d.output_ordinal)=($1,$2,$3,$4)
          UNION ALL
          SELECT 'raw_output',o.role,o.ordinal,o.artifact_id,o.artifact_version,d.recipe
          FROM r1_output_derivations d JOIN execution_output_members o
            ON (o.project_id,o.execution_id,o.role,o.ordinal)=(d.project_id,d.execution_id,d.raw_role,d.raw_ordinal)
          WHERE (d.project_id,d.execution_id,d.output_role,d.output_ordinal)=($1,$2,$3,$4)
       ) AS m JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=($1,m.artifact_id,m.artifact_version)
       ORDER BY m.relation,m.role,m.ordinal`, p, member.ExecutionID, member.Role, member.Ordinal)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var parents []FixedSourceParent
	for rows.Next() {
		part := FixedSourceParent{Kind: "artifact"}
		if err = rows.Scan(&part.Relation, &part.Role, &part.Ordinal, &part.ID, &part.Version, &part.SHA256, &part.Recipe); err != nil {
			return nil, nil, err
		}
		parents = append(parents, part)
	}
	return member, parents, rows.Err()
}
