package administration

import "testing"

func FuzzDecodeCursor(f *testing.F) {
	scope := cursor{Resource: "members", Actor: 7, Organization: "acme", Filter: "all"}
	valid := scope
	valid.Page = 2
	f.Add(*encodeCursor(valid))
	f.Add("")
	f.Add("e30")
	f.Fuzz(func(t *testing.T, raw string) {
		got, ok := decodeCursor(raw, scope)
		if !ok {
			return
		}
		if got.Resource != scope.Resource || got.Actor != scope.Actor || got.Organization != scope.Organization || got.Filter != scope.Filter {
			t.Fatalf("accepted a cursor from another scope: %+v", got)
		}
		if got.Page < 2 || got.Page > directoryPageLimit(got.Resource) {
			t.Fatalf("accepted page %d", got.Page)
		}
		again, ok := decodeCursor(*encodeCursor(got), scope)
		if !ok || again != got {
			t.Fatalf("round trip of %+v gave %+v %v", got, again, ok)
		}
	})
}
