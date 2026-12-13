package importkit

import (
	"context"
	"flag"
	"strings"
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

// TestKey - a plain short text is its own ID; what a database could take
// for another's (a capital, an accent) or couldn't hold gets a hash.
func TestKey(t *testing.T) {
	for _, s := range []string{"7", "mos-123", "vk.com/wall-1_2", "cat 5"} {
		if got := Key(s); got != s {
			t.Errorf("Key(%q) = %q, want it as it is", s, got)
		}
	}
	seen := map[string]string{}
	long := strings.Repeat("a", 300)
	for _, s := range []string{"A1", "a1", "\u00e11", "a1 ", "", "\u0410\u0420\u0422-5", "\u0430\u0440\u0442-5", long, long + "b", "a~b"} {
		got := Key(s)
		if len(got) > keyMax || got != strings.ToLower(got) {
			t.Errorf("Key(%q) = %q", s, got)
		}
		if other, ok := seen[got]; ok {
			t.Errorf("Key(%q) and Key(%q) are both %q", s, other, got)
		}
		seen[got] = s
	}
}
