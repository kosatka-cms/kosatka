package importkit

import (
	"context"
	"flag"
	"testing"
)

func TestSafePath(t *testing.T) {
	for rel, ok := range map[string]bool{
		"2024/05/a.jpg": true, "/2024/05/a.jpg": true, "a.jpg": true,
		"": false, "../etc/passwd": false, "2024/../../x": false, "2024/./a.jpg": false,
	} {
		if _, got := SafePath(rel); got != ok {
			t.Errorf("SafePath(%q): %v, want %v", rel, got, ok)
		}
	}
}

func TestRegister(t *testing.T) {
	saved := sources
	t.Cleanup(func() { sources = saved })
	sources = map[string]Source{}
	run := func(*flag.FlagSet) Runner { return func(context.Context, Import, []string) error { return nil } }
	Register(Source{Name: "zeta", Module: "z", New: run})
	Register(Source{Name: "alpha", Module: "a", New: run})
	Register(Source{Name: "alpha", Module: "a2", New: run})
	list := Sources()
	if len(list) != 2 || list[0].Name != "alpha" || list[1].Name != "zeta" {
		t.Fatalf("Sources() = %+v, want alpha, zeta", list)
	}
	if s, ok := Lookup("alpha"); !ok || s.Module != "a2" {
		t.Errorf("Lookup(alpha) = %+v, %v: want the later registration", s, ok)
	}
	if _, ok := Lookup("nope"); ok {
		t.Error("Lookup(nope) found a source")
	}
	for _, bad := range []Source{{Module: "m", New: run}, {Name: "x", Module: "m"}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Register(%+v) did not panic", bad)
				}
			}()
			Register(bad)
		}()
	}
}
