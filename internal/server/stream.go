package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// registerArtifactStreams installs raw body routes directly on the ServeMux.
// The caller must place the mux behind the same authenticated outer handler as
// JSON routes. These handlers intentionally bypass the JSON 2 MiB body cap.
func registerArtifactStreams(mux *http.ServeMux, store artifact.Store) {
	mux.HandleFunc("POST /v1/projects/{project}/artifact-streams", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		material, err := strconv.ParseInt(q.Get("material_id"), 10, 64)
		if err != nil || material <= 0 {
			fail(w, platform.ErrInvalid)
			return
		}
		m, err := store.StreamCreate(r.Context(), pathID(r, "project"), material, q.Get("name"), q.Get("filename"), r.Body)
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(m)
	})
	mux.HandleFunc("POST /v1/projects/{project}/artifacts/{artifact}/streams", func(w http.ResponseWriter, r *http.Request) {
		revision, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
		if err != nil || revision <= 0 {
			fail(w, platform.ErrInvalid)
			return
		}
		m, err := store.StreamAppend(r.Context(), pathID(r, "project"), pathID(r, "artifact"), revision, r.URL.Query().Get("filename"), r.Body)
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(m)
	})
	mux.HandleFunc("GET /v1/projects/{project}/artifacts/{artifact}/versions/{version}/content", func(w http.ResponseWriter, r *http.Request) {
		id, e1 := strconv.ParseInt(r.PathValue("artifact"), 10, 64)
		v, e2 := strconv.ParseInt(r.PathValue("version"), 10, 64)
		if e1 != nil || e2 != nil || id <= 0 || v <= 0 {
			fail(w, platform.ErrInvalid)
			return
		}
		meta, err := store.ContentMetadata(r.Context(), pathID(r, "project"), id, v)
		if err != nil {
			fail(w, err)
			return
		}
		// StreamTo verifies metadata, ordering, length and digest before writing
		// any bytes, so corruption cannot produce a successful partial 200 body.
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(meta.ByteLength))
		tw := &trackedWriter{ResponseWriter: w}
		_, err = store.StreamTo(r.Context(), pathID(r, "project"), id, v, tw)
		if err != nil {
			if !tw.started {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Del("Content-Length")
				fail(w, err)
			}
			return
		}
	})
}

type trackedWriter struct {
	http.ResponseWriter
	started bool
}

func (w *trackedWriter) Write(p []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(p)
}
