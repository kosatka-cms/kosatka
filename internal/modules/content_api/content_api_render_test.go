package contentapi

import (
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/modulekit/testkit"
)

// The page: the token just made with its copy button, the tokens with
// their accounts, rates and terms, the new token's form as typed and why
// it wasn't made, the settings - the fields not given ticked.
func TestAdminPageRenders(t *testing.T) {
	testkit.UseEngineRoot(t)
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	reader, blocked := testUsers[3], testUsers[5]
	// A token as one looks, of one digit: not taken for a secret.
	shown := tokenScheme + strings.Repeat("0", 48)
	data := map[string]any{
		"newToken": shown,
		"tokens": []tokenRow{
			{Token: Token{ID: 2, Label: "Mobile <app>", Prefix: "kapi_01234567", UserID: 3, RateLimit: 600, CreatedAt: at, ExpiresAt: &at}, Account: &reader, Active: true},
			{Token: Token{ID: 1, Label: "Old", Prefix: "kapi_89abcdef", UserID: 5, CreatedAt: at}, Account: &blocked},
			{Token: Token{ID: 3, Label: "Orphan", Prefix: "kapi_00000000", UserID: 9, CreatedAt: at}},
		},
		"maxDays":  MaxTokenDays,
		"form":     &tokenForm{NewToken: NewToken{Label: "CI", Days: 90}, UserName: "nobody", DaysInput: "90"},
		"settings": Settings{GuestRead: true, TokenRate: 120, GuestRate: 60, Exclude: map[string][]string{"film": {"cast"}}},
		"types": []excludeType{{Def: modulekit.ContentTypeDef{MachineName: "film", Label: "Film"}, Fields: []excludeField{
			{FieldInstanceDef: modulekit.FieldInstanceDef{MachineName: "body", Label: "Body"}},
			{FieldInstanceDef: modulekit.FieldInstanceDef{MachineName: "cast", Label: "Cast"}, Excluded: true},
		}}, {Def: modulekit.ContentTypeDef{MachineName: "quote", Label: "Quote"}, FieldSet: true, Fields: []excludeField{{FieldInstanceDef: modulekit.FieldInstanceDef{MachineName: "said", Label: "Said"}}}}},
		"apiURL":  "https://example.com/api/v1/",
		"minRate": MinRate, "maxRate": MaxRate,
		"error": "token-user",
	}
	out := testkit.RenderNamed(t, "content", data, "admin/content_api.html", "admin/alerts.html", "admin/icons.html")
	for _, want := range []string{
		`value="` + shown + `" readonly`,
		`data-copy-text="` + shown + `"`,
		"Choose an active account for the token.",
		`Mobile &lt;app&gt;`, `<code>kapi_01234567…</code>`, `<a href="/users/reader">reader</a>`, "600 requests a minute",
		`<span class="admin-pill">not active</span>`, `<span class="text-muted">deleted</span>`, "from the settings",
		`action="/admin/config/content-api/tokens/2/revoke"`,
		`name="label" class="form-control" maxlength="255" required value="CI"`, `value="nobody"`, `name="days" class="form-control admin-max-xs" min="1" max="3650" value="90"`,
		"Empty - until revoked.",
		`id="guest_read" name="guest_read" value="1" class="form-check-input" checked`,
		`name="exclude" value="film/cast" class="form-check-input" checked`, `name="exclude" value="film/body" class="form-check-input">`,
		`name="exclude" value="quote/said"`, "A field set: the components of components fields.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %s", want, out)
		}
	}
}
