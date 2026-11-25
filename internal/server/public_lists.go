package server

import (
	"database/sql"
	"net/http"
	"net/url"
	"sort"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// listPage is shared by the public list endpoints. Desc means descending ID order.
type listPage struct {
	After    int64
	HasAfter bool
	Limit    int
	Desc     bool
	Filters  map[string]string
}

type listResponse[T any] struct {
	Items     []T    `json:"items"`
	NextAfter *int64 `json:"next_after"`
}

// parseListPage validates pagination and any endpoint-specific, whitelisted filters.
func parseListPage(r *http.Request, allowedFilters ...string) (listPage, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return listPage{}, platform.ErrInvalid
	}
	allowed := map[string]bool{"after": true, "limit": true, "sort": true}
	for _, key := range allowedFilters {
		allowed[key] = true
	}
	for key, values := range q {
		if !allowed[key] || len(values) != 1 {
			return listPage{}, platform.ErrInvalid
		}
	}
	p := listPage{Limit: 50, Filters: map[string]string{}}
	if values, ok := q["after"]; ok {
		if values[0] == "" {
			return listPage{}, platform.ErrInvalid
		}
		p.After, err = strconv.ParseInt(values[0], 10, 64)
		if err != nil || p.After < 0 {
			return listPage{}, platform.ErrInvalid
		}
		p.HasAfter = true
	}
	if values, ok := q["limit"]; ok {
		p.Limit, err = strconv.Atoi(values[0])
		if err != nil || p.Limit < 1 || p.Limit > 100 {
			return listPage{}, platform.ErrInvalid
		}
	}
	if values, ok := q["sort"]; ok {
		switch values[0] {
		case "id":
		case "-id":
			p.Desc = true
		default:
			return listPage{}, platform.ErrInvalid
		}
	}
	for _, key := range allowedFilters {
		if values, ok := q[key]; ok {
			if values[0] == "" {
				return listPage{}, platform.ErrInvalid
			}
			p.Filters[key] = values[0]
		}
	}
	return p, nil
}

// readListPage scans at most limit+1 rows. The caller supplies a table-specific,
// already-whitelisted query and a scan function; the extra row only determines
// whether a continuation cursor should be returned.
func readListPage[T any](rows *sql.Rows, page listPage, scan func(*sql.Rows) (T, int64, error)) (listResponse[T], error) {
	items := make([]T, 0, page.Limit)
	var lastID int64
	more := false
	for rows.Next() {
		item, id, err := scan(rows)
		if err != nil {
			return listResponse[T]{}, err
		}
		if len(items) == page.Limit {
			more = true
			break
		}
		items = append(items, item)
		lastID = id
	}
	if err := rows.Err(); err != nil {
		return listResponse[T]{}, err
	}
	out := listResponse[T]{Items: items}
	if more {
		out.NextAfter = &lastID
	}
	return out, nil
}

// memoryListPage applies the same ID cursor and response contract to an already
// filtered in-memory collection, such as a static catalog.
func memoryListPage[T any](items []T, page listPage, id func(T) int64) listResponse[T] {
	ordered := append([]T(nil), items...)
	sort.Slice(ordered, func(i, j int) bool {
		if page.Desc {
			return id(ordered[i]) > id(ordered[j])
		}
		return id(ordered[i]) < id(ordered[j])
	})
	visible := make([]T, 0, len(ordered))
	for _, item := range ordered {
		itemID := id(item)
		if page.HasAfter && ((!page.Desc && itemID <= page.After) || (page.Desc && itemID >= page.After)) {
			continue
		}
		visible = append(visible, item)
	}
	response := listResponse[T]{Items: visible}
	if len(visible) > page.Limit {
		response.Items = visible[:page.Limit]
		cursor := id(response.Items[len(response.Items)-1])
		response.NextAfter = &cursor
	}
	return response
}

func listSQL(base string, page listPage, projectID int64, filters map[string]any) (string, []any) {
	args := []any{}
	where := ""
	if projectID > 0 {
		args = append(args, projectID)
		where = " WHERE project_id=$1"
	}
	for column, value := range filters {
		args = append(args, value)
		if where == "" {
			where = " WHERE "
		} else {
			where += " AND "
		}
		where += column + "=$" + strconv.Itoa(len(args))
	}
	if page.HasAfter {
		args = append(args, page.After)
		cmp := ">"
		if page.Desc {
			cmp = "<"
		}
		if where == "" {
			where = " WHERE "
		} else {
			where += " AND "
		}
		where += "id" + cmp + "$" + strconv.Itoa(len(args))
	}
	order := " ASC"
	if page.Desc {
		order = " DESC"
	}
	args = append(args, page.Limit+1)
	return base + where + " ORDER BY id" + order + " LIMIT $" + strconv.Itoa(len(args)), args
}
