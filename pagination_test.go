package hooppy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestPaginateAll(t *testing.T) {
	t.Run("multi-page walk", func(t *testing.T) {
		var pages []int
		all, total, err := paginateAll("ListAllTest", func(page int) ([]int, int, bool, error) {
			pages = append(pages, page)
			switch page {
			case 1:
				return []int{1, 2}, 3, true, nil
			case 2:
				return []int{3}, 4, false, nil
			default:
				return nil, 0, false, fmt.Errorf("unexpected page %d", page)
			}
		})
		if err != nil {
			t.Fatalf("paginateAll: %v", err)
		}
		if !reflect.DeepEqual(all, []int{1, 2, 3}) {
			t.Errorf("all = %v, want [1 2 3]", all)
		}
		if total != 4 {
			t.Errorf("total = %d, want 4 (the last page's total_rows)", total)
		}
		if !reflect.DeepEqual(pages, []int{1, 2}) {
			t.Errorf("pages = %v, want [1 2]", pages)
		}
	})

	t.Run("single page", func(t *testing.T) {
		calls := 0
		all, total, err := paginateAll("ListAllTest", func(page int) ([]string, int, bool, error) {
			calls++
			return []string{"only"}, 1, false, nil
		})
		if err != nil {
			t.Fatalf("paginateAll: %v", err)
		}
		if !reflect.DeepEqual(all, []string{"only"}) {
			t.Errorf("all = %v, want [only]", all)
		}
		if total != 1 {
			t.Errorf("total = %d, want 1", total)
		}
		if calls != 1 {
			t.Errorf("calls = %d, want 1", calls)
		}
	})

	t.Run("cap abort", func(t *testing.T) {
		calls := 0
		all, total, err := paginateAll("ListAllTest", func(page int) ([]int, int, bool, error) {
			calls++
			return []int{page}, 1000000, true, nil
		})
		if err == nil {
			t.Fatal("expected cap error, got nil")
		}
		want := fmt.Sprintf("hooppy: ListAllTest exceeded %d pages without is_has_more going false — aborting to avoid an unbounded walk", maxListAllPages)
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
		if all != nil {
			t.Errorf("all = %v, want nil on cap abort", all)
		}
		if total != 0 {
			t.Errorf("total = %d, want 0 on cap abort", total)
		}
		if calls != maxListAllPages {
			t.Errorf("calls = %d, want %d", calls, maxListAllPages)
		}
	})

	t.Run("fetch error", func(t *testing.T) {
		sentinel := errors.New("fetch failed")
		all, total, err := paginateAll("ListAllTest", func(page int) ([]int, int, bool, error) {
			if page == 1 {
				return []int{1}, 7, true, nil
			}
			return nil, 0, false, sentinel
		})
		if err != sentinel {
			t.Fatalf("error = %v, want sentinel %v returned as is", err, sentinel)
		}
		if all != nil {
			t.Errorf("all = %v, want nil on fetch error", all)
		}
		if total != 0 {
			t.Errorf("total = %d, want 0 on fetch error", total)
		}
	})
}

// TestListAllWithTotal_Adapters drives each ListAll*WithTotal adapter over a
// two-page fake server: both pages are fetched (page=1 then page=2), rows
// accumulate, and the last total_rows is returned.
func TestListAllWithTotal_Adapters(t *testing.T) {
	walks := map[string]func(*Client) (int, int, error){
		"accounts": func(c *Client) (int, int, error) {
			l, n, err := c.ListAllAccountsWithTotal(context.Background(), ListAccountsFilter{})
			return len(l), n, err
		},
		"crossposting": func(c *Client) (int, int, error) {
			l, n, err := c.ListAllCrossPostingsWithTotal(context.Background())
			return len(l), n, err
		},
		"projects": func(c *Client) (int, int, error) {
			l, n, err := c.ListAllProjectsWithTotal(context.Background())
			return len(l), n, err
		},
		"proxies": func(c *Client) (int, int, error) {
			l, n, err := c.ListAllProxiesWithTotal(context.Background())
			return len(l), n, err
		},
		"schedules": func(c *Client) (int, int, error) {
			l, n, err := c.ListAllSchedulesWithTotal(context.Background())
			return len(l), n, err
		},
		"watermarks": func(c *Client) (int, int, error) {
			l, n, err := c.ListAllWatermarksWithTotal(context.Background())
			return len(l), n, err
		},
	}
	for name, walk := range walks {
		t.Run(name, func(t *testing.T) {
			var pages []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page := r.URL.Query().Get("page")
				pages = append(pages, page)
				if page == "2" {
					_, _ = w.Write([]byte(`{"list":[{}],"total_rows":4,"is_has_more":false,"rows_limit":2}`))
					return
				}
				_, _ = w.Write([]byte(`{"list":[{},{}],"total_rows":3,"is_has_more":true,"rows_limit":2}`))
			}))
			defer srv.Close()
			n, total, err := walk(newTestClient(t, srv))
			if err != nil {
				t.Fatalf("walk: %v", err)
			}
			if n != 3 || total != 4 {
				t.Errorf("got %d rows, total %d; want 3 rows and the last page's total 4", n, total)
			}
			if !reflect.DeepEqual(pages, []string{"1", "2"}) {
				t.Errorf("page params = %v, want [1 2]", pages)
			}
		})
	}
}
