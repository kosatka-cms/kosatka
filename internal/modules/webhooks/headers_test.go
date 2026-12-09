package webhooks

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// TestResolveHeaders - a webhook's headers as typed: the empty rows
// dropped, names and values trimmed; a name of its own, once; a value on
// one line - typed, or kept for the name (left empty) while the address
// names the same host.
func TestResolveHeaders(t *testing.T) {
	before := Webhook{URL: "https://hooks.example.com/in", Headers: []Header{{"Authorization", "Bearer kept"}, {"X-Api-Key", "k1"}}}

	w := Webhook{URL: "http://HOOKS.example.com:8443/other", Headers: []Header{
		{" authorization ", ""}, {"", ""}, {"X-Api-Key", " k2 "}, {"X-Extra", "v"},
	}}
	if err := resolveHeaders(&w, &before); err != nil {
		t.Fatal(err)
	}
	want := []Header{{"authorization", "Bearer kept"}, {"X-Api-Key", "k2"}, {"X-Extra", "v"}}
	if !reflect.DeepEqual(w.Headers, want) {
		t.Errorf("same host (scheme, port, path aside): %+v, want %+v", w.Headers, want)
	}

	w = Webhook{URL: "https://hooks.example.com/in", Headers: []Header{{"", ""}}}
	if err := resolveHeaders(&w, &before); err != nil || len(w.Headers) != 0 {
		t.Errorf("every row empty: %+v, %v; want none", w.Headers, err)
	}

	many := make([]Header, maxHeaders+1)
	for i := range many {
		many[i] = Header{Name: "X-H" + strings.Repeat("a", i+1), Value: "v"}
	}
	unreadable := before
	unreadable.Headers, unreadable.HeadersUnreadable = nil, true
	for _, c := range []struct {
		name    string
		url     string
		headers []Header
		before  *Webhook
		want    error
	}{
		{"a value without a name", "https://hooks.example.com/in", []Header{{"", "v"}}, nil, ErrHeaders},
		{"a space in the name", "https://hooks.example.com/in", []Header{{"X Api", "v"}}, nil, ErrHeaders},
		{"a colon in the name", "https://hooks.example.com/in", []Header{{"X-Api:", "v"}}, nil, ErrHeaders},
		{"a long name", "https://hooks.example.com/in", []Header{{strings.Repeat("x", maxHeaderName+1), "v"}}, nil, ErrHeaders},
		{"the site's own", "https://hooks.example.com/in", []Header{{"Content-Type", "text/plain"}}, nil, ErrHeaders},
		{"the signature's", "https://hooks.example.com/in", []Header{{"Webhook-Signature", "v1,x"}}, nil, ErrHeaders},
		{"the host", "https://hooks.example.com/in", []Header{{"host", "evil.example.com"}}, nil, ErrHeaders},
		{"a name twice", "https://hooks.example.com/in", []Header{{"X-Key", "a"}, {"x-key", "b"}}, nil, ErrHeaders},
		{"a line break in the value", "https://hooks.example.com/in", []Header{{"X-Key", "a\r\nX-Other: b"}}, nil, ErrHeaders},
		{"a long value", "https://hooks.example.com/in", []Header{{"X-Key", strings.Repeat("v", maxHeaderValue+1)}}, nil, ErrHeaders},
		{"too many", "https://hooks.example.com/in", many, nil, ErrHeaders},
		{"a new one without a value", "https://hooks.example.com/in", []Header{{"X-Key", ""}}, nil, ErrHeaderValue},
		{"a new name without a value", "https://hooks.example.com/in", []Header{{"X-New", ""}}, &before, ErrHeaderValue},
		{"none kept: unreadable", "https://hooks.example.com/in", []Header{{"Authorization", ""}}, &unreadable, ErrHeaderValue},
		{"another host", "https://evil.example.org/in", []Header{{"Authorization", ""}}, &before, ErrHeaderHost},
		{"a subdomain", "https://a.hooks.example.com/in", []Header{{"X-Api-Key", ""}}, &before, ErrHeaderHost},
	} {
		w := Webhook{URL: c.url, Headers: c.headers}
		if err := resolveHeaders(&w, c.before); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}

	w = Webhook{URL: "https://evil.example.org/in", Headers: []Header{{"Authorization", "Bearer typed"}}}
	if err := resolveHeaders(&w, &before); err != nil || w.Headers[0].Value != "Bearer typed" {
		t.Errorf("another host, the value typed again: %+v, %v", w.Headers, err)
	}
}

// TestHeadersStored - the headers stored as a JSON array (sealed when the
// site has a key; here it has none) and read back; none - "".
func TestHeadersStored(t *testing.T) {
	stored, err := sealHeaders(nil)
	if err != nil || stored != "" {
		t.Errorf("none: %q, %v; want \"\"", stored, err)
	}
	if list, unreadable := openHeaders(""); list != nil || unreadable {
		t.Errorf("none read: %+v, %v", list, unreadable)
	}
	in := []Header{{"Authorization", "Bearer x"}}
	stored, err = sealHeaders(in)
	if err != nil {
		t.Fatal(err)
	}
	if list, unreadable := openHeaders(stored); !reflect.DeepEqual(list, in) || unreadable {
		t.Errorf("read back: %+v, %v; want %+v", list, unreadable, in)
	}
	if list, unreadable := openHeaders("not json"); list != nil || !unreadable {
		t.Errorf("broken: %+v, %v; want unreadable", list, unreadable)
	}
}

// TestHeaderRows - the form shows the stored headers' names, never their
// values (an empty value keeps the saved one); the typed ones as typed;
// two empty rows after them, up to maxHeaders.
func TestHeaderRows(t *testing.T) {
	stored := []Header{{"Authorization", "Bearer secret"}}
	rows := headerRows(formState{Webhook: Webhook{Headers: stored}, Kept: stored})
	want := []headerRow{{Name: "Authorization", Kept: true}, {}, {}}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("stored: %+v, want %+v", rows, want)
	}
	typed := []Header{{"Authorization", ""}, {"X-New", "typed"}, {"", ""}}
	rows = headerRows(formState{Webhook: Webhook{Headers: typed}, Typed: true, Kept: stored})
	want = []headerRow{{Name: "Authorization", Kept: true}, {Name: "X-New", Value: "typed"}, {}, {}}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("typed: %+v, want %+v", rows, want)
	}
	full := make([]Header, maxHeaders)
	for i := range full {
		full[i] = Header{Name: "X-" + strings.Repeat("a", i+1), Value: "v"}
	}
	if rows := headerRows(formState{Webhook: Webhook{Headers: full}}); len(rows) != maxHeaders {
		t.Errorf("full: %d rows, want %d", len(rows), maxHeaders)
	}
}

// TestHeaderNames - the log names the headers, never their values: a
// kept header whose value changed marked.
func TestHeaderNames(t *testing.T) {
	before := []Header{{"Authorization", "a"}, {"X-Key", "k"}}
	after := []Header{{"Authorization", "b"}, {"X-Key", "k"}, {"X-New", "n"}}
	if got := headerNames(after, before, "(new value)"); got != "Authorization (new value), X-Key, X-New" {
		t.Errorf("got %q", got)
	}
	if got := headerNames(before, nil, ""); got != "Authorization, X-Key" {
		t.Errorf("got %q", got)
	}
}
