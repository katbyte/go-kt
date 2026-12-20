package registry_test

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/katbyte/go-kt/mcp/registry"
)

func TestLimitOr(t *testing.T) {
	t.Parallel()

	for limit, want := range map[int]int{-1: 50, 0: 50, 1: 1, 200: 200} {
		if got := registry.LimitOr(limit, 50); got != want {
			t.Errorf("LimitOr(%d, 50) = %d, want %d", limit, got, want)
		}
	}
}

// The next page starts after this one, and there is none after the last page, a short one, or an empty one.
func TestNextOffset(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ offset, n, total, want int }{
		{0, 50, 120, 50},
		{50, 50, 120, 100},
		{100, 20, 120, 0},
		{0, 50, 50, 0},
		{0, 0, 120, 0},
	} {
		if got := registry.NextOffset(c.offset, c.n, c.total); got != c.want {
			t.Errorf("NextOffset(%d, %d, %d) = %d, want %d", c.offset, c.n, c.total, got, c.want)
		}
	}
}

func TestWaitFor(t *testing.T) {
	t.Parallel()

	for seconds, want := range map[int]time.Duration{-1: 0, 0: 2 * time.Minute, 30: 30 * time.Second} {
		if got := registry.WaitFor(seconds, 2*time.Minute); got != want {
			t.Errorf("WaitFor(%d) = %s, want %s", seconds, got, want)
		}
	}
}

// A page is at most the limit asked for from the offset asked for, says how many rows there are in all, and names where the next page starts only
// when there is one. A limit of none is the default, and one past the cap is the cap.
func TestPage(t *testing.T) {
	t.Parallel()

	all := make([]int, 250)
	for i := range all {
		all[i] = i
	}

	for _, c := range []struct {
		name        string
		in          registry.PageIn
		first, rows int
		next        int
	}{
		{"no limit is the default", registry.PageIn{}, 0, registry.DefaultLimit, registry.DefaultLimit},
		{"a page from the middle", registry.PageIn{Limit: 50, Offset: 100}, 100, 50, 150},
		{"the last page names no next", registry.PageIn{Limit: 100, Offset: 200}, 200, 50, 0},
		{"a page that ends exactly at the end names no next", registry.PageIn{Limit: 50, Offset: 200}, 200, 50, 0},
		{"past the end is no rows and no next", registry.PageIn{Limit: 10, Offset: 400}, 0, 0, 0},
		{"before the start is the start", registry.PageIn{Limit: 10, Offset: -5}, 0, 10, 10},
		{"a limit below one is the default", registry.PageIn{Limit: -1}, 0, registry.DefaultLimit, registry.DefaultLimit},
	} {
		rows, page := registry.Page(all, c.in)
		if len(rows) != c.rows || (c.rows > 0 && rows[0] != c.first) || page.Total != len(all) || page.NextOffset != c.next {
			t.Errorf("%s: %d rows from %v, total %d, next %d; want %d from %d, total %d, next %d", c.name, len(rows), rows[:min(1, len(rows))], page.Total, page.NextOffset, c.rows, c.first, len(all), c.next)
		}
	}

	if limit, _ := (registry.PageIn{Limit: 1 << 30}).Args(); limit != registry.MaxLimit {
		t.Errorf("a limit of a billion = %d, want the cap of %d", limit, registry.MaxLimit)
	}
	if rows, page := registry.Page([]int(nil), registry.PageIn{}); len(rows) != 0 || page.Total != 0 || page.NextOffset != 0 {
		t.Errorf("an empty list = %v, %+v", rows, page)
	}
}

// A listing a server pages by page number is read from the offset asked for, not from the start of the page that offset falls in: an offset that is
// not a whole number of pages reads two of them and cuts to the rows wanted.
func TestWindow(t *testing.T) {
	t.Parallel()

	const total = 25
	var asked []string
	fetch := func(page, size int) ([]int, int, error) {
		asked = append(asked, strconv.Itoa(page)+"x"+strconv.Itoa(size))
		var rows []int
		for i := (page - 1) * size; i < min(page*size, total); i++ {
			rows = append(rows, i)
		}

		return rows, total, nil
	}

	for _, c := range []struct {
		name  string
		in    registry.PageIn
		want  []int
		next  int
		pages []string
	}{
		{"a whole page", registry.PageIn{Limit: 10, Offset: 10}, []int{10, 11, 12, 13, 14, 15, 16, 17, 18, 19}, 20, []string{"2x10"}},
		{"an offset inside a page", registry.PageIn{Limit: 10, Offset: 7}, []int{7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 17, []string{"1x10", "2x10"}},
		{"the last, short page", registry.PageIn{Limit: 10, Offset: 20}, []int{20, 21, 22, 23, 24}, 0, []string{"3x10"}},
		{"an offset inside the last page reads no page after it", registry.PageIn{Limit: 10, Offset: 22}, []int{22, 23, 24}, 0, []string{"3x10"}},
		{"past the end", registry.PageIn{Limit: 10, Offset: 40}, nil, 0, []string{"5x10"}},
	} {
		asked = nil
		rows, page, err := registry.Window(c.in, fetch)
		if err != nil || !slices.Equal(rows, c.want) || page.Total != total || page.NextOffset != c.next || page.Offset != c.in.Offset || !slices.Equal(asked, c.pages) {
			t.Errorf("%s: rows %v, %+v, pages %v, %v; want rows %v, next %d, pages %v", c.name, rows, page, asked, err, c.want, c.next, c.pages)
		}
	}

	// a server that answers a page past the end with its last one gives no rows, not that page again
	last := func(page, size int) ([]int, int, error) { return fetch(min(page, (total+size-1)/size), size) }
	for _, offset := range []int{25, 33, 40, 1_000_000} {
		if rows, page, err := registry.Window(registry.PageIn{Limit: 10, Offset: offset}, last); err != nil || len(rows) != 0 || page.NextOffset != 0 || page.Total != total {
			t.Errorf("offset %d past the end of a server that answers its last page = rows %v, %+v, %v; want none", offset, rows, page, err)
		}
	}

	if _, _, err := registry.Window(registry.PageIn{}, func(int, int) ([]int, int, error) { return nil, 0, errors.New("down") }); err == nil {
		t.Error("a listing that could not be read answered a page")
	}
}

// Embedded in a list's input and answer, the two take and answer the same names in every list, each described.
func TestPagingIsListed(t *testing.T) {
	t.Parallel()

	type in struct {
		registry.PageIn
		Search string `json:"search,omitempty"`
	}
	type out struct {
		Rows []int `json:"rows"`
		registry.PageOut
	}

	for name, want := range map[string][]string{"input": {"limit", "offset", "search"}, "answer": {"next_offset", "offset", "rows", "total"}} {
		var schema *jsonschema.Schema
		var err error
		if name == "input" {
			schema, err = jsonschema.For[in](&jsonschema.ForOptions{})
		} else {
			schema, err = jsonschema.For[out](&jsonschema.ForOptions{})
		}
		if err != nil {
			t.Fatal(err)
		}

		got := slices.Sorted(maps.Keys(schema.Properties))
		if !slices.Equal(got, want) {
			t.Errorf("the %s lists %v, want %v", name, got, want)
		}
		for _, property := range got {
			if property != "search" && property != "rows" && schema.Properties[property].Description == "" {
				t.Errorf("the %s's %s is not described", name, property)
			}
		}
	}
}
