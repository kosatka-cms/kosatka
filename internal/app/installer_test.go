package app

import (
	"strings"
	"testing"
	"time"
)

// TestInstallCode - a random code: 16 characters of the alphabet, shown
// in groups of four; typed in any case, with dashes or spaces, it is the
// same code.
func TestInstallCode(t *testing.T) {
	code, err := newInstallCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != installCodeLength || strings.Trim(code, installCodeAlphabet) != "" {
		t.Fatalf("code %q", code)
	}
	shown := displayCode(code)
	if len(shown) != installCodeLength+3 || strings.Count(shown, "-") != 3 {
		t.Errorf("shown as %q", shown)
	}
	for _, typed := range []string{shown, strings.ToLower(shown), strings.ReplaceAll(shown, "-", " "), " " + code + "\n"} {
		if normalizeCode(typed) != code {
			t.Errorf("%q normalized to %q, want %q", typed, normalizeCode(typed), code)
		}
	}
	if got := displayCode("MY-OWN-CODE"); got != "MY-OWN-CODE" {
		t.Errorf("a given code shown as %q", got)
	}
}

// TestInstallAttempts - maxCodeTries wrong codes from a client close it
// for the window; another client is let in; the window over, it is too.
func TestInstallAttempts(t *testing.T) {
	var a attempts
	now := time.Now()
	for range maxCodeTries {
		if !a.allow("192.0.2.1", now) {
			t.Fatal("refused before the limit")
		}
		a.fail("192.0.2.1", now)
	}
	if a.allow("192.0.2.1", now) {
		t.Error("let in past the limit")
	}
	if !a.allow("192.0.2.2", now) {
		t.Error("another client refused")
	}
	if !a.allow("192.0.2.1", now.Add(codeTriesWindow+time.Second)) {
		t.Error("refused after the window")
	}
}

// TestPreferredLanguage - the browser's first language the catalog has,
// by quality and by base language; else English.
func TestPreferredLanguage(t *testing.T) {
	codes := []string{"en", "de", "ru", "pt"}
	for header, want := range map[string]string{
		"":                           "en",
		"ru-RU,ru;q=0.9,en;q=0.8":    "ru",
		"fr,de;q=0.5":                "de",
		"en;q=0.3,de;q=0.7":          "de",
		"pt-BR":                      "pt",
		"fr-CA,fr;q=0.9":             "en",
		"de;q=0,ru;q=0.1":            "ru",
		"*":                          "en",
		"  RU , de ; q = 0.4 ":       "ru",
		"es-419,es;q=0.9,pt;q=0.1,x": "pt",
	} {
		if got := preferredLanguage(header, codes); got != want {
			t.Errorf("%q: %q, want %q", header, got, want)
		}
	}
}

// TestDBTLS - the database step's TLS choices as each driver's setting.
func TestDBTLS(t *testing.T) {
	for _, c := range []struct{ choice, driver, want string }{
		{tlsDefault, "mysql", ""}, {tlsDefault, "postgres", ""},
		{tlsOff, "mysql", "false"}, {tlsOff, "postgres", "disable"},
		{tlsOn, "mysql", "skip-verify"}, {tlsOn, "postgres", "require"},
		{tlsVerify, "mysql", "true"}, {tlsVerify, "postgres", "verify-full"},
	} {
		if got := dbTLS(c.choice, c.driver); got != c.want {
			t.Errorf("%s on %s: %q, want %q", c.choice, c.driver, got, c.want)
		}
	}
}

// TestInstallerPages - the steps in order (the database's only when the
// installer asks for it); a step opens once the ones before it are done.
func TestInstallerPages(t *testing.T) {
	in := &installer{done: map[string]bool{}}
	if got := strings.Join(in.pages(), " "); got != "language check site admin content review" {
		t.Errorf("pages: %s", got)
	}
	in.writeTo = "config.yaml"
	if got := strings.Join(in.pages(), " "); got != "language database check site admin content review" {
		t.Errorf("pages with the database: %s", got)
	}
	if in.nextPage() != pageLanguage || !in.reachable(pageLanguage) || in.reachable(pageDatabase) {
		t.Error("only the first step opens at first")
	}
	in.done[pageLanguage], in.done[pageDatabase] = true, true
	if in.nextPage() != pageCheck || !in.reachable(pageDatabase) || !in.reachable(pageCheck) || in.reachable(pageSite) {
		t.Errorf("after two steps: next %s", in.nextPage())
	}
	if in.reachable("nope") {
		t.Error("an unknown step opens")
	}
	for _, p := range in.pages() {
		in.done[p] = true
	}
	if in.nextPage() != pageReview {
		t.Errorf("all done: next %s", in.nextPage())
	}
}

// TestModulesValue - the content step's modules as app install's
// -modules.
func TestModulesValue(t *testing.T) {
	for _, c := range []struct {
		mode   string
		chosen []string
		want   string
	}{
		{"", []string{"polls"}, ""},
		{"all", nil, "all"},
		{"choose", nil, "none"},
		{"choose", []string{"polls", "forms"}, "polls,forms"},
	} {
		if got := modulesValue(c.mode, c.chosen); got != c.want {
			t.Errorf("%q %v: %q, want %q", c.mode, c.chosen, got, c.want)
		}
	}
}
