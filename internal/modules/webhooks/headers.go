package webhooks

import (
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/http/httpguts"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// Header - a header of a webhook's own, sent with its requests: a key the
// receiving side asks for (Authorization, X-Api-Key...). Its value is
// kept sealed with the site's key and never shown again.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Limits of a webhook's headers.
const (
	maxHeaders     = 10
	maxHeaderName  = 100
	maxHeaderValue = 4096
)

// Why a webhook's headers aren't saved.
var (
	// ErrHeaders - a name that isn't a header's, one the site sends
	// itself, or one given twice; a value with a line break or too long;
	// too many headers.
	ErrHeaders = errors.New("a webhook's headers need names of their own, once each, and values on one line")
	// ErrHeaderValue - a header new to the webhook has no value.
	ErrHeaderValue = errors.New("a webhook's new header needs a value")
	// ErrHeaderHost - the address has another host and a header's value
	// wasn't typed again: the values kept aren't sent to another host
	// (else whoever may change a webhook could send them to theirs).
	ErrHeaderHost = errors.New("a webhook's address has another host: its headers' values are typed again")
)

// reservedHeaders - the headers the site sends itself and the
// connection's own: not a webhook's to set (lower case).
var reservedHeaders = []string{
	"accept-encoding", "connection", "content-length", "content-type", "expect", "host", "keep-alive",
	"proxy-connection", "te", "trailer", "transfer-encoding", "upgrade", "user-agent",
	"webhook-id", "webhook-signature", "webhook-timestamp",
}

// sameHost - whether addresses a and b name the same host (the scheme,
// port and path aside).
func sameHost(a, b string) bool {
	ua, err := url.Parse(a)
	if err != nil {
		return false
	}
	ub, err := url.Parse(b)
	if err != nil {
		return false
	}
	return ua.Hostname() != "" && strings.EqualFold(ua.Hostname(), ub.Hostname())
}

// findHeader - the header named name in list (any case): false - none.
func findHeader(list []Header, name string) (Header, bool) {
	i := slices.IndexFunc(list, func(h Header) bool { return strings.EqualFold(h.Name, name) })
	if i < 0 {
		return Header{}, false
	}
	return list[i], true
}

// resolveHeaders checks w's headers as typed and tidies them, the rows
// left empty dropped: a header's name of its own, its value on one line -
// the one typed, or (left empty) the one kept for the name when the
// address names the same host as before's did. before nil - a new
// webhook: none kept.
func resolveHeaders(w *Webhook, before *Webhook) error {
	out := make([]Header, 0, len(w.Headers))
	seen := map[string]bool{}
	for _, h := range w.Headers {
		name, value := strings.TrimSpace(h.Name), strings.TrimSpace(h.Value)
		if name == "" && value == "" {
			continue
		}
		lower := strings.ToLower(name)
		if len(name) > maxHeaderName || !httpguts.ValidHeaderFieldName(name) || slices.Contains(reservedHeaders, lower) || seen[lower] {
			return ErrHeaders
		}
		seen[lower] = true
		if value == "" {
			var kept Header
			ok := before != nil && !before.HeadersUnreadable
			if ok {
				kept, ok = findHeader(before.Headers, name)
			}
			switch {
			case !ok:
				return ErrHeaderValue
			case !sameHost(before.URL, w.URL):
				return ErrHeaderHost
			}
			value = kept.Value
		}
		if utf8.RuneCountInString(value) > maxHeaderValue || !httpguts.ValidHeaderFieldValue(value) {
			return ErrHeaders
		}
		out = append(out, Header{Name: name, Value: value})
	}
	if len(out) > maxHeaders {
		return ErrHeaders
	}
	w.Headers = out
	return nil
}

// openHeaders - the headers stored as stored, opened, and whether the
// site's key doesn't open them ("" - none).
func openHeaders(stored string) ([]Header, bool) {
	if stored == "" {
		return nil, false
	}
	var out []Header
	plain := modulekit.OpenSecret(stored)
	if plain == "" || json.Unmarshal([]byte(plain), &out) != nil {
		return nil, true
	}
	return out, false
}

// sealHeaders - the headers as stored: a JSON array sealed with the
// site's key ("" - none).
func sealHeaders(list []Header) (string, error) {
	if len(list) == 0 {
		return "", nil
	}
	b, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return modulekit.SealSecret(string(b))
}

// headerNames - the headers as the log shows them: their names, never the
// values; a name whose value differs from before's (a header kept)
// marked so.
func headerNames(list, before []Header, changed string) string {
	names := make([]string, 0, len(list))
	for _, h := range list {
		name := h.Name
		if b, ok := findHeader(before, h.Name); ok && b.Value != h.Value {
			name += " " + changed
		}
		names = append(names, name)
	}
	return strings.Join(names, ", ")
}
