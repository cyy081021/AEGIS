package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/coreb"
)

func registerHistoryReuse(add routeAdder, store coreb.Store) {
	const base = "/v1/projects/{project}/conversations/{conversation}/history-grants"
	add("POST "+base, 201, func(r *http.Request) (any, error) {
		var q coreb.HistoryGrantRequest
		if err := decode(r, &q); err != nil {
			return nil, err
		}
		return store.GrantHistory(r.Context(), pathID(r, "project"), pathID(r, "conversation"), q)
	})
	add("GET "+base+"/{grant}", 200, func(r *http.Request) (any, error) {
		return store.ReadHistoryGrant(r.Context(), pathID(r, "project"), pathID(r, "conversation"), pathID(r, "grant"))
	})
	add("GET "+base+"/{grant}/handoff", 200, func(r *http.Request) (any, error) {
		var q coreb.HistoryHandoffQuery
		for _, field := range []struct {
			key   string
			value *int64
		}{{"invocation_id", &q.Invocation}, {"citation", &q.Citation}, {"message_seq", &q.MessageSeq}, {"unknown_invocation_id", &q.Unknown}} {
			n, err := optionalPositive(r, field.key)
			if err != nil {
				return nil, err
			}
			*field.value = n
		}
		return store.ReadHistoryHandoff(r.Context(), pathID(r, "project"), pathID(r, "conversation"), pathID(r, "grant"), q)
	})
	add("GET "+base+"/{grant}/catalog", 200, func(r *http.Request) (any, error) {
		limit, err := optionalPositive(r, "limit")
		if err != nil {
			return nil, err
		}
		if limit == 0 {
			limit = 25
		}
		seq, err := optionalPositive(r, "after_turn_seq")
		if err != nil {
			return nil, err
		}
		ordinal, err := optionalPositive(r, "after_ordinal")
		if err != nil {
			return nil, err
		}
		return store.ReadHistoryCatalog(r.Context(), pathID(r, "project"), pathID(r, "conversation"), pathID(r, "grant"), limit,
			coreb.HistoryCatalogCursor{TurnSeq: seq, Ordinal: ordinal})
	})
	add("DELETE "+base+"/{grant}", 200, func(r *http.Request) (any, error) {
		return store.RevokeHistoryGrant(r.Context(), pathID(r, "project"), pathID(r, "conversation"), pathID(r, "grant"))
	})
}
