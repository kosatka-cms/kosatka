package interfaces

import (
	"net/http"
	"strconv"
	"strings"
)

// adminSidebarCookie - the admin menu's width as its user left it
// (admin.js writes it): "<px>" - that wide, "c<px>" - collapsed to its
// sections' icons (and that wide when expanded again). Read here so the
// page comes with the menu as it was, not changing as the script runs.
const adminSidebarCookie = "kosatka_admin_sidebar"

// The widths the admin menu may be dragged to, px (admin.js and
// admin.css have the same).
const (
	adminSidebarMinWidth = 200
	adminSidebarMaxWidth = 400
)

// adminSidebar - the admin menu's state for admin_header: Width - its
// width (0 - the default), Collapsed - its sections' icons only.
type adminSidebar struct {
	Width     int
	Collapsed bool
}

// adminSidebarFrom - the admin menu's state r's cookie keeps; none, or
// not one admin.js writes - the default.
func adminSidebarFrom(r *http.Request) adminSidebar {
	cookie, err := r.Cookie(adminSidebarCookie)
	if err != nil {
		return adminSidebar{}
	}
	var s adminSidebar
	value, collapsed := strings.CutPrefix(cookie.Value, "c")
	if n, err := strconv.Atoi(value); err == nil && n >= adminSidebarMinWidth && n <= adminSidebarMaxWidth {
		s.Width = n
	}
	s.Collapsed = collapsed && (s.Width != 0 || value == "")
	return s
}
