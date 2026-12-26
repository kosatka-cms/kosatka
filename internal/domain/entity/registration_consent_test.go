package entity

import "testing"

func TestRegistrationConsentLabelParts(t *testing.T) {
	for _, tc := range []struct {
		label, url string
		want       ConsentLabel
	}{
		{"I give my [consent to the processing] of my data", "/consent", ConsentLabel{"I give my ", "consent to the processing", " of my data"}},
		{"I accept the terms", "/terms", ConsentLabel{Link: "I accept the terms"}},
		{"I accept the [terms]", "", ConsentLabel{Before: "I accept the terms"}},
		{"Send me the newsletter", "", ConsentLabel{Before: "Send me the newsletter"}},
		// An unclosed bracket isn't a link's: the whole text is.
		{"I accept [the terms", "/terms", ConsentLabel{Link: "I accept [the terms"}},
		{"[Terms] and [privacy]", "/terms", ConsentLabel{"", "Terms", " and [privacy]"}},
	} {
		c := RegistrationConsent{Label: tc.label, URL: tc.url}
		if got := c.LabelParts(); got != tc.want {
			t.Errorf("%q (%q): got %+v, want %+v", tc.label, tc.url, got, tc.want)
		}
	}
	if got := (RegistrationConsent{Label: "I give my [consent]", URL: "/c"}).PlainLabel(); got != "I give my consent" {
		t.Errorf("PlainLabel = %q", got)
	}
}

func TestValidConsentURL(t *testing.T) {
	for u, want := range map[string]bool{
		"":                            true,
		"/privacy-policy":             true,
		"https://example.com/privacy": true,
		"HTTP://example.com/terms":    true,
		"//evil.example":              false,
		"/\\evil.example":             false,
		"javascript:alert(1)":         false,
		"https://":                    false,
		"privacy-policy":              false,
	} {
		if got := ValidConsentURL(u); got != want {
			t.Errorf("%q: got %v, want %v", u, got, want)
		}
	}
}
