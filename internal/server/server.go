// Package server exposes the local v1 JSON API. Stores enforce authorization.
package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

// Storage ports keep HTTP routing independent of persistence.
type Catalog interface {
	CreateProject(context.Context, string) (int64, error)
	Grant(context.Context, int64, string, string) error
	AddMaterial(context.Context, int64, string, string) (int64, error)
	AddEvidence(context.Context, int64, int64, string) (int64, error)
	Show(context.Context, int64) (catalog.Snapshot, error)
}
type Workflows interface {
	EnqueueKey(context.Context, int64, int64, string) (int64, error)
	Transition(context.Context, int64, int64, int64, string) error
	Fail(context.Context, int64, int64, int64) error
	Claim(context.Context, int64, int64) (workflow.Lease, error)
	Complete(context.Context, int64, int64, int64, workflow.Executor) error
	Get(context.Context, int64, int64) (workflow.Job, error)
}
type EventReader func(context.Context, int64, int64) ([]platform.Event, error)
type endpoint func(*http.Request) (any, error)
type routeAdder func(string, int, endpoint)

var errSystemUnavailable = errors.New("service database unavailable")
var reSafeRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func resolveRequestID(r *http.Request) string {
	if r != nil {
		if incoming := strings.TrimSpace(r.Header.Get("X-Request-Id")); reSafeRequestID.MatchString(incoming) {
			return incoming
		}
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func New(c Catalog, jobs Workflows, events EventReader, actors Identities, db *sql.DB, manager *execution.Manager, blobs artifact.Store, archive *agentruntime.Manager, deployment Deployment, coreStores ...coreb.Store) http.Handler {
	mux := http.NewServeMux()
	add := func(pattern string, status int, fn endpoint) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()
			reqID := resolveRequestID(r)
			w.Header().Set("X-Request-Id", reqID)
			for _, key := range []string{"project", "job", "execution"} {
				if raw := r.PathValue(key); raw != "" && pathID(r, key) <= 0 {
					failWithDiagnostic(w, r, pattern, reqID, time.Since(started), platform.ErrInvalid)
					return
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
			value, err := fn(r)
			if err != nil {
				failWithDiagnostic(w, r, pattern, reqID, time.Since(started), err)
				return
			}
			w.WriteHeader(status)
			if status != http.StatusNoContent {
				if encErr := json.NewEncoder(w).Encode(value); encErr != nil {
					log.Printf("http_encode_error request_id=%s method=%s route=%q status=%d duration_ms=%d err_type=%T",
						reqID, r.Method, pattern, status, time.Since(started).Milliseconds(), encErr)
				}
			}
		})
	}
	const path = "/v1/projects/{project}"
	registerArtifacts(add, blobs)
	registerArtifactStreams(mux, blobs)
	registerExecutions(add, manager)
	registerR1Executions(add, manager)
	registerR1Research(add, research.Store{DB: db})
	registerAgentConfigs(add, db)
	registerAgentCaps(add, db, deployment.CloudProviders)
	registerCapabilityReleases(add, db)
	registerSkillReleases(add, db, blobs, deployment.SkillTrustAdmins)
	registerAgentSessions(add, archive)
	registerPublicLists(add, db)
	registerContextContract(add, db)
	registerDiscovery(add, db, deployment)
	registerProjectViews(add, db)
	registerCoreWorkflow(add, db, blobs)
	registerCoreContext(add, db, blobs)
	registerSemantic(add, db)
	registerFixedContext(add, db, blobs)
	registerFactoryViews(add, db)
	registerConversationLedger(add, db)
	coreStore := coreb.Store{DB: db}
	if len(coreStores) > 0 {
		coreStore = coreStores[0]
	} else {
		coreStore.Init()
	}
	registerCoreB(add, coreStore)
	registerWorkflowDrafts(add, coreStore)
	registerTypedWorkflowInvocations(add, coreStore)
	if deployment.ExportChecks != nil {
		registerExportChecks(add, deployment.ExportChecks)
		registerResearchCommissions(add, deployment.ExportChecks)
	}
	registerC2History(add, coreStore)
	registerHistoryReuse(add, coreStore)
	registerLifecycleOutputs(add, db, blobs)
	registerGraphs(add, db)
	registerFindings(add, db)
	add("POST /v1/projects", 201, func(r *http.Request) (any, error) {
		var v struct{ Name string }
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(c.CreateProject(r.Context(), v.Name))
	})
	add("GET "+path, 200, func(r *http.Request) (any, error) { return c.Show(r.Context(), pathID(r, "project")) })
	add("PUT "+path+"/members", 204, func(r *http.Request) (any, error) {
		var v struct{ Member, Role string }
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if !actorPattern.MatchString(v.Member) && v.Member != workflow.SchedulerActor {
			return nil, platform.ErrInvalid
		}
		return nil, c.Grant(r.Context(), pathID(r, "project"), v.Member, v.Role)
	})
	add("POST "+path+"/materials", 201, func(r *http.Request) (any, error) {
		var v struct{ Name, Body string }
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(c.AddMaterial(r.Context(), pathID(r, "project"), v.Name, v.Body))
	})
	type materialRequest struct {
		Material int64 `json:"material_id"`
	}
	add("POST "+path+"/evidence", 201, func(r *http.Request) (any, error) {
		var v struct {
			materialRequest
			Note string
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(c.AddEvidence(r.Context(), pathID(r, "project"), v.Material, v.Note))
	})
	add("POST "+path+"/jobs", 201, func(r *http.Request) (any, error) {
		var v materialRequest
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(jobs.EnqueueKey(r.Context(), pathID(r, "project"), v.Material, r.Header.Get("Idempotency-Key")))
	})
	const job = path + "/jobs/{job}"
	for _, action := range []string{"cancel", "block", "resume", "retry"} {
		add("POST "+job+"/"+action, 204, func(r *http.Request) (any, error) {
			var body struct {
				Revision *int64 `json:"revision"`
			}
			if err := decode(r, &body); err != nil {
				return nil, err
			}
			if body.Revision == nil {
				return nil, platform.ErrInvalid
			}
			return nil, jobs.Transition(r.Context(), pathID(r, "project"), pathID(r, "job"), *body.Revision, action)
		})
	}
	add("POST "+job+"/fail", 204, func(r *http.Request) (any, error) {
		var body struct {
			Attempt int64 `json:"attempt"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, jobs.Fail(r.Context(), pathID(r, "project"), pathID(r, "job"), body.Attempt)
	})
	add("GET "+job, 200, func(r *http.Request) (any, error) {
		return jobs.Get(r.Context(), pathID(r, "project"), pathID(r, "job"))
	})
	add("POST "+job+"/claim", 200, func(r *http.Request) (any, error) {
		if r.ContentLength != 0 {
			return nil, platform.ErrInvalid
		}
		return jobs.Claim(r.Context(), pathID(r, "project"), pathID(r, "job"))
	})
	add("POST "+job+"/complete", 204, func(r *http.Request) (any, error) {
		var v struct{ Attempt int64 }
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if v.Attempt <= 0 {
			return nil, platform.ErrInvalid
		}
		return nil, jobs.Complete(r.Context(), pathID(r, "project"), pathID(r, "job"), v.Attempt, workflow.Mock{})
	})
	add("GET "+path+"/audit", 200, func(r *http.Request) (any, error) {
		var after int64
		if raw := r.URL.Query().Get("after"); raw != "" {
			var err error
			after, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || after < 0 {
				return nil, platform.ErrInvalid
			}
		}
		return events(r.Context(), pathID(r, "project"), after)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-AEGIS-API-Version", platform.APIVersion)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		token, has := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		actor, ok := actors[sha256.Sum256([]byte(token))]
		if !has || token == "" || !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeAPIError(w, http.StatusUnauthorized)
			return
		}
		limit := 15 * time.Second
		_, pattern := mux.Handler(r)
		if pattern == "" {
			mux.ServeHTTP(&unmatchedRouteWriter{ResponseWriter: w}, r)
			return
		}
		switch pattern {
		case "POST /v1/projects/{project}/artifact-streams", "POST /v1/projects/{project}/artifacts/{artifact}/streams", "GET /v1/projects/{project}/artifacts/{artifact}/versions/{version}/content":
			limit = 10 * time.Minute
			ctrl := http.NewResponseController(w)
			_ = ctrl.SetReadDeadline(time.Now().Add(limit))
			_ = ctrl.SetWriteDeadline(time.Now().Add(limit))
		}
		ctx, cancel := context.WithTimeout(platform.WithActor(r.Context(), actor), limit)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}
func pathID(r *http.Request, key string) int64 {
	n, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil {
		return 0
	}
	return n
}
func idResponse(id int64, err error) (any, error) {
	return struct {
		ID int64 `json:"id"`
	}{id}, err
}
func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return platform.ErrInvalid
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return platform.ErrInvalid
	}
	return nil
}
func classifyHTTPError(err error) (status int, class string, safeReason string) {
	status = 500
	class = "internal"
	var pg *pq.Error
	switch {
	case errors.Is(err, context.Canceled):
		status = 499
		class = "client_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		status = 503
		class = "timeout"
	case errors.Is(err, platform.ErrForbidden):
		status = 403
		class = "forbidden"
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, workflow.ErrNotFound):
		status = 404
		class = "not_found"
	case errors.Is(err, platform.ErrInvalid), errors.Is(err, agentcap.ErrUnknown), errors.Is(err, agentcap.ErrInput):
		status = 400
		class = "invalid"
	case errors.Is(err, platform.ErrConflict):
		status = 409
		class = "conflict"
	case errors.Is(err, execution.ErrUnavailable), errors.Is(err, agentruntime.ErrUnavailable), errors.Is(err, errSystemUnavailable):
		status = 503
		class = "unavailable"
	case errors.Is(err, execution.ErrBusy), errors.Is(err, agentruntime.ErrBusy):
		status = 429
		class = "busy"
	case errors.As(err, &pg):
		class = "pg_" + string(pg.Code)
		switch pg.Code {
		case "23503", "23514", "22021":
			status = 400
		case "23505", "40001", "40P01":
			status = 409
		}
	}
	var reason interface{ SafeReason() string }
	if status < 500 && errors.As(err, &reason) {
		safeReason = reason.SafeReason()
	}
	return status, class, safeReason
}

func failWithDiagnostic(w http.ResponseWriter, r *http.Request, route, reqID string, dur time.Duration, err error) {
	status, class, safeReason := classifyHTTPError(err)
	proj := "-"
	if r != nil {
		if raw := r.PathValue("project"); raw != "" && pathID(r, "project") > 0 {
			proj = raw
		}
	}
	method := "-"
	if r != nil {
		method = r.Method
	}
	reasonLog := safeReason
	if reasonLog == "" {
		reasonLog = "-"
	}
	log.Printf("http_error request_id=%s method=%s route=%q status=%d class=%s duration_ms=%d project=%s reason=%s",
		reqID, method, route, status, class, dur.Milliseconds(), proj, reasonLog)
	if status == 499 {
		w.WriteHeader(http.StatusRequestTimeout)
		return
	}
	if safeReason != "" {
		writeAPIErrorReason(w, status, safeReason)
		return
	}
	writeAPIError(w, status)
}

func fail(w http.ResponseWriter, err error) {
	status, _, safeReason := classifyHTTPError(err)
	if status == 499 {
		w.WriteHeader(http.StatusRequestTimeout)
		return
	}
	if safeReason != "" {
		writeAPIErrorReason(w, status, safeReason)
		return
	}
	writeAPIError(w, status)
}
