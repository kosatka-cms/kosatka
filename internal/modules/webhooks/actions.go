package webhooks

import (
	"context"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/manifest"
	"github.com/kosatka-cms/kosatka/modulekit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// The module's actions in the action log: its group and types.
const (
	ActionGroup     = "webhooks"
	ActionCreate    = "webhooks.create"
	ActionUpdate    = "webhooks.update"
	ActionDelete    = "webhooks.delete"
	ActionSecret    = "webhooks.secret"
	ActionTurnedOff = "webhooks.turned_off"
)

// actionObjectKind - a webhook as the object of an action.
const actionObjectKind = "webhook"

// registerActions adds the module's group and actions to the action log.
func registerActions() {
	modulekit.AddActionGroup(modulekit.ActionGroup{Name: ActionGroup, Module: manifest.Name, Label: i18n.N("Webhooks"),
		Description: i18n.N("Webhooks made, changed, deleted, given a new secret, turned off by the site.")})
	modulekit.AddActionType(modulekit.ActionType{Name: ActionCreate, Group: ActionGroup, Label: i18n.N("Webhook made"), Tone: modulekit.ActionToneAccess})
	modulekit.AddActionType(modulekit.ActionType{Name: ActionUpdate, Group: ActionGroup, Label: i18n.N("Webhook changed"), Tone: modulekit.ActionToneChange})
	modulekit.AddActionType(modulekit.ActionType{Name: ActionDelete, Group: ActionGroup, Label: i18n.N("Webhook deleted"), Tone: modulekit.ActionToneDelete})
	modulekit.AddActionType(modulekit.ActionType{Name: ActionSecret, Group: ActionGroup, Label: i18n.N("Webhook given a new secret"), Tone: modulekit.ActionToneAccess})
	modulekit.AddActionType(modulekit.ActionType{Name: ActionTurnedOff, Group: ActionGroup, Label: i18n.N("Webhook turned off: its deliveries failed for 3 days"), Tone: modulekit.ActionToneFail})
}

// webhookObject - w as the object of an action.
func webhookObject(w Webhook) modulekit.ActionObject {
	return modulekit.ActionObject{Kind: actionObjectKind, ID: strconv.Itoa(w.ID), Label: w.Label, URL: editPath(w.ID)}
}

// onOff - an on/off state as the log shows it.
func onOff(ctx context.Context, on bool) string {
	if on {
		return i18n.T(ctx, "on")
	}
	return i18n.T(ctx, "off")
}

// typesText - the content types as the log shows them ("" - every type).
func typesText(ctx context.Context, types []string) string {
	if len(types) == 0 {
		return i18n.T(ctx, "all")
	}
	return strings.Join(types, ", ")
}

// recordWebhook records the action typ on w: made - its address, events,
// types, headers' names; changed - what changed from before (of the
// headers - their names, a value changed marked, never the values).
func recordWebhook(ctx context.Context, typ string, w Webhook, before *Webhook) {
	var changes []modulekit.ActionChange
	switch {
	case typ == ActionCreate:
		changes = []modulekit.ActionChange{
			{Field: i18n.T(ctx, "URL"), To: w.URL},
			{Field: i18n.T(ctx, "Events"), To: strings.Join(w.Events, ", ")},
			{Field: i18n.T(ctx, "Content types"), To: typesText(ctx, w.ContentTypes)},
		}
		if len(w.Headers) > 0 {
			changes = append(changes, modulekit.ActionChange{Field: i18n.T(ctx, "Headers"), To: headerNames(w.Headers, nil, "")})
		}
	case before != nil:
		add := func(field, from, to string) {
			if from != to {
				changes = append(changes, modulekit.ActionChange{Field: field, From: from, To: to})
			}
		}
		add(i18n.T(ctx, "Name"), before.Label, w.Label)
		add(i18n.T(ctx, "URL"), before.URL, w.URL)
		add(i18n.T(ctx, "Events"), strings.Join(before.Events, ", "), strings.Join(w.Events, ", "))
		add(i18n.T(ctx, "Content types"), typesText(ctx, before.ContentTypes), typesText(ctx, w.ContentTypes))
		add(i18n.T(ctx, "Headers"), headerNames(before.Headers, nil, ""), headerNames(w.Headers, before.Headers, i18n.T(ctx, "(new value)")))
		add(i18n.T(ctx, "State"), onOff(ctx, before.Enabled), onOff(ctx, w.Enabled))
	}
	modulekit.RecordAction(ctx, modulekit.Action{Type: typ, Object: webhookObject(w), Changes: changes})
}
