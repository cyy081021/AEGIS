package server

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// Public list pagination is parsed at the HTTP boundary. Duplicated or
// unrecognized filters cannot silently change the selected material set.
func TestListPageRejectsAmbiguousQuery(t *testing.T) {
	parse := func(query string) (listPage, error) {
		return parseListPage(&http.Request{URL: &url.URL{RawQuery: query}}, "kind")
	}
	page, err := parse("")
	if err != nil || page.HasAfter || page.Desc || page.Limit != 50 {
		t.Fatalf("default page: %+v %v", page, err)
	}
	page, err = parse("limit=100&after=9223372036854775807&sort=-id&kind=manual")
	if err != nil || !page.HasAfter || page.After != 9223372036854775807 || !page.Desc || page.Limit != 100 || page.Filters["kind"] != "manual" {
		t.Fatalf("valid page: %+v %v", page, err)
	}
	for _, query := range []string{"limit=0", "limit=101", "after=", "after=-1", "after=9223372036854775808", "sort=name", "kind=", "kind=one&kind=two", "other=true", "kind=%zz"} {
		if _, err := parse(query); !errors.Is(err, platform.ErrInvalid) {
			t.Errorf("query %q error=%v", query, err)
		}
	}
}

// The cursor is the last delivered ID. The continuation excludes that ID
// and does not reorder the caller's in-memory catalog.
func TestMemoryListPageExclusiveCursor(t *testing.T) {
	source := []int64{2, 1, 3}
	id := func(v int64) int64 { return v }
	for _, tc := range []struct {
		desc        bool
		first, last []int64
	}{
		{false, []int64{1, 2}, []int64{3}}, {true, []int64{3, 2}, []int64{1}},
	} {
		page := listPage{Limit: 2, Desc: tc.desc}
		first := memoryListPage(source, page, id)
		if !slices.Equal(first.Items, tc.first) || first.NextAfter == nil || *first.NextAfter != 2 {
			t.Fatalf("first page: %+v", first)
		}
		page.After, page.HasAfter = *first.NextAfter, true
		last := memoryListPage(source, page, id)
		if !slices.Equal(last.Items, tc.last) || last.NextAfter != nil {
			t.Fatalf("final page: %+v", last)
		}
	}
	if !slices.Equal(source, []int64{2, 1, 3}) {
		t.Errorf("source order changed: %v", source)
	}
}
