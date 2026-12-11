package interfaces

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestAdminSidebarFrom - the cookie admin.js writes: a width in the range,
// "c" before it - collapsed; anything else - the default.
func TestAdminSidebarFrom(t *testing.T) {
	for value, want := range map[string]adminSidebar{
		"":      {},
		"280":   {Width: 280},
		"200":   {Width: 200},
		"400":   {Width: 400},
		"c280":  {Width: 280, Collapsed: true},
		"c":     {Collapsed: true},
		"199":   {},
		"401":   {},
		"c9999": {},
		"cx":    {},
		"wide":  {},
		"-250":  {},
		"280px": {},
	} {
		r := httptest.NewRequest(http.MethodGet, "/admin", nil)
		if value != "" {
			r.AddCookie(&http.Cookie{Name: adminSidebarCookie, Value: value})
		}
		if got := adminSidebarFrom(r); got != want {
			t.Errorf("%q: %+v, want %+v", value, got, want)
		}
	}
}
