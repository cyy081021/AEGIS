package server

import (
	"database/sql"
	"net/http"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/research"
)

func registerFindings(add routeAdder, db *sql.DB) {
	s := research.Store{DB: db}
	const root = "/v1/projects/{project}/"
	const finding = root + "findings/{finding}"
	add("POST "+root+"findings", 201, func(r *http.Request) (any, error) {
		var v research.Finding
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(s.NewFinding(r.Context(), pathID(r, "project"), v))
	})
	add("POST "+root+"evidence-links", 201, func(r *http.Request) (any, error) {
		var v research.Link
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(s.NewLink(r.Context(), pathID(r, "project"), v))
	})
	add("POST "+finding+"/reviews", 201, func(r *http.Request) (any, error) {
		var v research.Review
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(s.Review(r.Context(), pathID(r, "project"), pathID(r, "finding"), v))
	})
	add("POST "+finding+"/evidence-sets", 201, func(r *http.Request) (any, error) {
		var v research.EvidenceSetProposal
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return s.ProposeEvidenceSet(r.Context(), pathID(r, "project"), pathID(r, "finding"), v)
	})
	add("GET "+finding+"/evidence-sets", 200, func(r *http.Request) (any, error) {
		after, limit := int64(0), int64(50)
		for key, dst := range map[string]*int64{"after": &after, "limit": &limit} {
			if r.URL.Query().Has(key) {
				n, err := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
				if err != nil {
					return nil, platform.ErrInvalid
				}
				*dst = n
			}
		}
		if after < 0 || limit < 1 || limit > 100 {
			return nil, platform.ErrInvalid
		}
		return s.ListEvidenceSets(r.Context(), pathID(r, "project"), pathID(r, "finding"), after, int(limit))
	})
	add("POST "+finding+"/acceptances", 201, func(r *http.Request) (any, error) {
		var v research.Decision
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(s.Accept(r.Context(), pathID(r, "project"), pathID(r, "finding"), v))
	})
	add("DELETE "+finding, 204, func(r *http.Request) (any, error) {
		var v struct{ Revision int64 }
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return nil, s.Archive(r.Context(), pathID(r, "project"), pathID(r, "finding"), v.Revision)
	})
	for _, kind := range []string{"findings", "evidence-links", "reviews", "acceptances"} {
		path := root + kind
		if kind == "reviews" || kind == "acceptances" {
			path = finding + "/" + kind
		}
		add("GET "+path, 200, func(r *http.Request) (any, error) {
			after, limit := int64(0), int64(50)
			for key, dst := range map[string]*int64{"after": &after, "limit": &limit} {
				if r.URL.Query().Has(key) {
					n, err := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
					if err != nil {
						return nil, platform.ErrInvalid
					}
					*dst = n
				}
			}
			if after < 0 || limit < 1 || limit > 100 {
				return nil, platform.ErrInvalid
			}
			return s.List(r.Context(), pathID(r, "project"), pathID(r, "finding"), after, int(limit), kind)
		})
	}
	for _, kind := range []string{"findings", "evidence-links"} {
		add("GET "+root+kind+"/{record}", 200, func(r *http.Request) (any, error) {
			return s.Object(r.Context(), pathID(r, "project"), pathID(r, "record"), kind == "evidence-links")
		})
	}
}
