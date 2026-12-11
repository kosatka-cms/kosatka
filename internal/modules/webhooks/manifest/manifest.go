// Package manifest declares the webhooks module (its registry entry):
// the site tells other addresses of its content's and comments' changes.
package manifest

import (
	"github.com/kosatka-cms/kosatka/internal/modules/webhooks/ent"
	"github.com/kosatka-cms/kosatka/modulekit/manifestkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Name - the module's machine name.
const Name = "webhooks"

// AdminPath - the module's page: its webhooks.
const AdminPath = "/admin/config/webhooks"

// PermAdminister - the module's page: its webhooks. A webhook sends the
// site's content to the address it names: not every administrator's
// business.
const PermAdminister = "administer webhooks"

// Module - the module's registry entry. New to the engine after sites
// were installed, and an opening out of the site: off until enabled, a
// new site doesn't install it.
func Module() manifestkit.Module {
	return manifestkit.Module{
		Name: Name, Label: i18n.N("Webhooks"),
		Description: i18n.N("Tells other sites and services of the changes on the site - content created, published, edited, deleted, comments posted - with a signed POST request to an address of theirs: automation services, a cache to clear, a static site to rebuild."),
		Category:    manifestkit.CategoryIntegrations,
		Tables:      []string{"webhooks", "webhook_deliveries"},
		Data:        []manifestkit.ModuleData{{Label: i18n.N("Webhooks"), Table: "webhooks"}},
		Secrets: []manifestkit.ModuleSecret{
			{Table: "webhooks", Key: "id", Column: "secret", Label: i18n.N("Webhooks: signing secrets")},
			{Table: "webhooks", Key: "id", Column: "headers", Label: i18n.N("Webhooks: headers")},
		},
		Permissions: []manifestkit.ModulePermission{{Key: PermAdminister, Label: i18n.N("Administer webhooks (a webhook sends the content's changes to the address it names, published content's text included)")}},
		AdminMenu: []manifestkit.ModuleMenuItem{{Section: manifestkit.AdminSectionConfiguration,
			Item: manifestkit.AdminMenuItem{Label: i18n.N("Webhooks"), Path: AdminPath, Group: manifestkit.AdminGroupModules, Permission: PermAdminister, Keywords: i18n.N("events, callbacks, integrations, HTTP, notifications")}}},
		OffByDefault: true,
	}
}

// RegisterSteps registers the module's own ent schema (its tables and
// migration files).
func RegisterSteps() {
	manifestkit.RegisterSchema(Name, ent.Schema)
}
