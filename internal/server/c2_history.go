package server

import (
	"github.com/cyy081021/AEGIS/internal/coreb"
	"net/http"
)

func registerC2History(add routeAdder, store coreb.Store) {
	const root = "/v1/projects/{project}/conversations/{conversation}/history-summaries"
	add("POST "+root, 201, func(r *http.Request) (any, error) {
		var q coreb.SummaryRequest
		if err := decode(r, &q); err != nil {
			return nil, err
		}
		return store.CreateSummary(r.Context(), pathID(r, "project"), pathID(r, "conversation"), q)
	})
	add("GET "+root+"/{version}", 200, func(r *http.Request) (any, error) {
		return store.ReadSummary(r.Context(), pathID(r, "project"), pathID(r, "conversation"), pathID(r, "version"))
	})
}
