package service

import (
	"html/template"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// renderPage - path's "content" on its real template set with data.
func renderPage(t *testing.T, path string, data map[string]any) string {
	t.Helper()
	svc := &DefaultTemplateService{cache: map[string]*template.Template{}}
	files, err := svc.pageFilesToParse(path, strings.Split(path, "/"))
	if err != nil {
		t.Fatal(err)
	}
	set, err := svc.getOrParse(path, nil, func() ([]string, error) { return files, nil })
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	if err := set.ExecuteTemplate(&buf, "content", data); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// TestCompleteSignupPage - the page a social network's sign-up waits on:
// the network, the account's address, the consents and the button
// sending them back to the page.
func TestCompleteSignupPage(t *testing.T) {
	zzChdirToProjectRoot(t)
	out := renderPage(t, "user/complete_signup.html", map[string]any{
		"provider": "Google",
		"email":    "tashtego@example.com",
		"registrationConsents": []entity.RegistrationConsent{
			{ID: "pd", Label: "I give my [consent]", URL: "/consent", Required: true, Version: 1},
		},
		"consentsAccepted": map[string]bool{},
		"errors":           map[string]string{},
	})
	for _, want := range []string{
		"You are logging in with Google for the first time",
		"tashtego@example.com",
		`<form method="POST" action="/user/complete-signup"`,
		`name="consents" value="pd" id="consent-pd" required>`,
		`<a href="/consent" target="_blank" rel="noopener">consent</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
}

// TestProfileFormConsents - an administrator's form of a user lists the
// consents the user gave: the text, the document, the version, the IP
// address and where; none - no list.
func TestProfileFormConsents(t *testing.T) {
	zzChdirToProjectRoot(t)
	type row struct {
		entity.UserConsent
		Where string
	}
	data := map[string]any{
		"editUser": &entity.User{ID: 3, Username: "ann", Email: "ann@example.com"},
		"isAdmin":  true,
		"userConsents": []row{{UserConsent: entity.UserConsent{ConsentID: "pd", Version: 4, Label: "I give my consent", URL: "/consent",
			IP: "192.0.2.30", AcceptedAt: time.Date(2026, 12, 26, 9, 30, 0, 0, time.UTC)}, Where: "Registration form"}},
	}
	out := renderPage(t, "user/edit_form.html", data)
	for _, want := range []string{"Consents given", `I give my consent <a href="/consent" target="_blank" rel="noopener">document</a>`,
		"<td>4</td>", "<code>192.0.2.30</code>", "Registration form"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s", want)
		}
	}
	data["userConsents"] = []row{}
	if out := renderPage(t, "user/edit_form.html", data); strings.Contains(out, "Consents given") {
		t.Error("the list with no consents")
	}
}
