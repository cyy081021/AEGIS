package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerCoreB(add routeAdder, store coreb.Store) {
	const root = "/v1/projects/{project}"
	add("POST "+root+"/agent-manifests", 201, func(r *http.Request) (any, error) {
		var q coreb.ManifestRequest
		if e := decode(r, &q); e != nil {
			return nil, e
		}
		return store.CreateManifest(r.Context(), pathID(r, "project"), q)
	})
	add("GET "+root+"/agent-manifests/{manifest}", 200, func(r *http.Request) (any, error) {
		id := pathID(r, "manifest")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return store.ReadManifest(r.Context(), pathID(r, "project"), id)
	})
	add("POST "+root+"/conversations", 201, func(r *http.Request) (any, error) {
		var q coreb.CreateRequest
		if e := decode(r, &q); e != nil {
			return nil, e
		}
		return store.Create(r.Context(), pathID(r, "project"), q)
	})
	add("GET "+root+"/conversations/{conversation}", 200, func(r *http.Request) (any, error) {
		id := pathID(r, "conversation")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return store.Read(r.Context(), pathID(r, "project"), id)
	})
	add("POST "+root+"/conversations/{conversation}/messages", 202, func(r *http.Request) (any, error) {
		id := pathID(r, "conversation")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		var q coreb.AppendRequest
		if e := decode(r, &q); e != nil {
			return nil, e
		}
		return store.Append(r.Context(), pathID(r, "project"), id, q)
	})
	add("POST "+root+"/conversations/{conversation}/document-feedback/advance", 202, func(r *http.Request) (any, error) {
		var q coreb.FeedbackAdvance
		if err := decode(r, &q); err != nil {
			return nil, err
		}
		return store.AdvanceFeedback(r.Context(), pathID(r, "project"), pathID(r, "conversation"), q)
	})
	add("POST "+root+"/conversations/{conversation}/actions", 200, func(r *http.Request) (any, error) {
		id := pathID(r, "conversation")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		var q struct {
			Action     string `json:"action"`
			RequestKey string `json:"request_key"`
			Revision   int64  `json:"expected_revision"`
		}
		if e := decode(r, &q); e != nil {
			return nil, e
		}
		if q.Action != "stop" {
			return nil, platform.ErrInvalid
		}
		if e := store.Stop(r.Context(), pathID(r, "project"), id, q.Revision, q.RequestKey); e != nil {
			return nil, e
		}
		return map[string]any{"contract_version": 1, "id": id, "state": "closed", "revision": q.Revision + 1}, nil
	})
}
