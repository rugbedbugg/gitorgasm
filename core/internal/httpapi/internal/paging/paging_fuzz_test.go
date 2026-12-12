package paging

import (
	"net/url"
	"testing"
)

func FuzzParse(f *testing.F) {
	for _, seed := range []string{"", "page=2&per_page=50", "page=0", "per_page=7", "page=1000001", "page=-1&per_page=x"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		q, err := url.ParseQuery(raw)
		if err != nil {
			return
		}
		p, err := Parse(q)
		if err != nil {
			return
		}
		if p.Page < 1 || p.Page > maxPage || p.Offset() < 0 {
			t.Fatalf("accepted %+v from %q", p, raw)
		}
		switch p.PerPage {
		case 10, 25, 50, 100:
		default:
			t.Fatalf("per_page %d from %q", p.PerPage, raw)
		}
	})
}
