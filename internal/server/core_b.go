package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerCoreB(add routeAdder, store coreb.Store) {
	const root = "/v1/projects/{project}"
	const selection = "/v2/projects/{project}/context-selections"
	add("POST "+selection, 201, func(r *http.Request) (any, error) {
		var req coreb.CreateRequest
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		if req.Selection == nil {
			return nil, platform.ErrInvalid
		}
		return store.Create(r.Context(), pathID(r, "project"), req)
	})
	add("GET "+selection+"/{conversation}", 200, func(r *http.Request) (any, error) {
		return store.Selection(r.Context(), pathID(r, "project"), pathID(r, "conversation"), false)
	})
	add("POST "+selection+"/{conversation}/publish", 200, func(r *http.Request) (any, error) {
		return store.Selection(r.Context(), pathID(r, "project"), pathID(r, "conversation"), true)
	})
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
	add("GET "+root+"/agent-manifests/{manifest}/assembly", 200, func(r *http.Request) (any, error) {
		if pathID(r, "manifest") <= 0 {
			return nil, platform.ErrInvalid
		}
		return store.InspectManifestAssembly(r.Context(), pathID(r, "project"), pathID(r, "manifest"))
	})
	add("POST "+root+"/conversations", 201, func(r *http.Request) (any, error) {
		var q coreb.CreateRequest
		if e := decode(r, &q); e != nil {
			return nil, e
		}
		if q.Selection != nil {
			return nil, platform.ErrInvalid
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
