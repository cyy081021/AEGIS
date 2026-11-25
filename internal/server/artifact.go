package server

import (
	"database/sql"
	"encoding/base64"
	"net/http"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerArtifacts(add routeAdder, db *sql.DB) {
	store := artifact.Store{DB: db}
	const root = "/v1/projects/{project}/artifacts"
	type createRequest struct {
		MaterialID int64   `json:"material_id"`
		Name       string  `json:"name"`
		Filename   string  `json:"filename"`
		Content    *string `json:"content_base64"`
	}
	decodeContent := func(raw *string) ([]byte, error) {
		if raw == nil {
			return nil, platform.ErrInvalid
		}
		b, err := base64.StdEncoding.Strict().DecodeString(*raw)
		if err != nil || len(b) > artifact.MaxBytes {
			return nil, platform.ErrInvalid
		}
		return b, nil
	}
	add("POST "+root, 201, func(r *http.Request) (any, error) {
		var v createRequest
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		b, err := decodeContent(v.Content)
		if err != nil {
			return nil, err
		}
		return store.Create(r.Context(), pathID(r, "project"), v.MaterialID, v.Name, v.Filename, b)
	})
	const item = root + "/{artifact}"
	add("POST "+item+"/versions", 201, func(r *http.Request) (any, error) {
		var v struct {
			ExpectedRevision int64   `json:"expected_revision"`
			Filename         string  `json:"filename"`
			Content          *string `json:"content_base64"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		b, err := decodeContent(v.Content)
		if err != nil {
			return nil, err
		}
		return store.Append(r.Context(), pathID(r, "project"), pathID(r, "artifact"), v.ExpectedRevision, v.Filename, b)
	})
	add("GET "+root, 200, func(r *http.Request) (any, error) {
		after, limit := int64(0), 50
		if q := r.URL.Query().Get("after"); q != "" {
			n, e := strconv.ParseInt(q, 10, 64)
			if e != nil || n < 0 {
				return nil, platform.ErrInvalid
			}
			after = n
		}
		if q := r.URL.Query().Get("limit"); q != "" {
			n, e := strconv.Atoi(q)
			if e != nil {
				return nil, platform.ErrInvalid
			}
			limit = n
		}
		return store.List(r.Context(), pathID(r, "project"), after, limit)
	})
	add("GET "+item+"/versions/{version}", 200, func(r *http.Request) (any, error) {
		id, e := strconv.ParseInt(r.PathValue("artifact"), 10, 64)
		if e != nil || id <= 0 {
			return nil, platform.ErrInvalid
		}
		v, e := strconv.ParseInt(r.PathValue("version"), 10, 64)
		if e != nil || v <= 0 {
			return nil, platform.ErrInvalid
		}
		got, e := store.Get(r.Context(), pathID(r, "project"), id, v)
		if e != nil {
			return nil, e
		}
		return struct {
			artifact.Metadata
			Content string `json:"content_base64"`
		}{got.Metadata, base64.StdEncoding.EncodeToString(got.Content)}, nil
	})
}
