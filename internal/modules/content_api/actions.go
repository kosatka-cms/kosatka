package contentapi

import (
	"context"
	"strconv"

	"github.com/kosatka-cms/kosatka/internal/modules/content_api/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The module's actions in the action log: its group and types. Its
// settings saved are the core's "settings saved" of its page.
const (
	ActionGroup       = "content_api"
	ActionTokenCreate = "content_api.token_create"
	ActionTokenRevoke = "content_api.token_revoke"
)

// actionObjectKind - a token as the object of an action.
const actionObjectKind = "content_api_token"

// registerActions adds the module's group and actions to the action log.
func registerActions() {
	modulekit.AddActionGroup(modulekit.ActionGroup{Name: ActionGroup, Module: manifest.Name, Label: i18n.N("Content API"),
		Description: i18n.N("Content API tokens made and revoked.")})
	modulekit.AddActionType(modulekit.ActionType{Name: ActionTokenCreate, Group: ActionGroup, Label: i18n.N("Content API token made"), Tone: modulekit.ActionToneAccess})
	modulekit.AddActionType(modulekit.ActionType{Name: ActionTokenRevoke, Group: ActionGroup, Label: i18n.N("Content API token revoked"), Tone: modulekit.ActionToneDelete})
}

// tokenObject - t as the object of an action.
func tokenObject(t Token) modulekit.ActionObject {
	return modulekit.ActionObject{Kind: actionObjectKind, ID: strconv.Itoa(t.ID), Label: t.Label, URL: manifest.AdminPath}
}

// recordToken records that t was made or revoked (typ) - and whose
// account it reads as (account, the account's name), whether it reads
// unpublished content too.
func recordToken(ctx context.Context, typ string, t Token, account string) {
	changes := []modulekit.ActionChange{{Field: i18n.T(ctx, "Account"), To: account}}
	if t.Unpublished {
		changes = append(changes, modulekit.ActionChange{Field: i18n.T(ctx, "Unpublished content"), To: i18n.T(ctx, "yes")})
	}
	modulekit.RecordAction(ctx, modulekit.Action{Type: typ, Object: tokenObject(t), Changes: changes})
}
