package testkit

import (
	"testing"

	"github.com/kosatka-cms/kosatka/internal/lib/outbound"
)

// AllowPrivateNetworks lets modulekit.OutboundClient reach this machine
// and private networks - a receiver of the test's own (httptest) - until
// the test ends, as the config's outbound.allow_private_networks does on
// a site.
func AllowPrivateNetworks(t testing.TB) {
	t.Helper()
	was := outbound.AllowPrivate()
	outbound.SetAllowPrivate(true)
	t.Cleanup(func() { outbound.SetAllowPrivate(was) })
}
