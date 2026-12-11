// Package manifest declares the content API module (its registry entry):
// the site's content as JSON at /api/v1/, read with tokens.
package manifest

import (
	"github.com/kosatka-cms/kosatka/internal/modules/content_api/ent"
	"github.com/kosatka-cms/kosatka/modulekit/manifestkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Name - the module's machine name.
const Name = "content_api"

// AdminPath - the module's page: its settings and tokens.
const AdminPath = "/admin/config/content-api"

// APIPath - where the API answers: everything under it is the module's.
const APIPath = "/api/v1/"

// PermAdminister - the module's page: its settings and its tokens. A
// token reads the site as the account it is made for, whichever: not
// every administrator's business.
const PermAdminister = "administer content api"

// Module - the module's registry entry. New to the engine after sites
// were installed, and an opening into the site: off until enabled, a new
// site doesn't install it.
func Module() manifestkit.Module {
	return manifestkit.Module{
		Name: Name, Label: i18n.N("Content API"),
		Description: i18n.N("The site's content as JSON at /api/v1/, for apps and other sites: read with tokens made for the site's accounts, or by anyone if the settings allow."),
		Category:    manifestkit.CategoryIntegrations,
		Tables:      []string{"content_api_tokens", "content_api_settings"},
		Data:        []manifestkit.ModuleData{{Label: i18n.N("Content API tokens"), Table: "content_api_tokens"}},
		Permissions: []manifestkit.ModulePermission{{Key: PermAdminister, Label: i18n.N("Administer the content API: its settings and tokens (a token reads the site as its account: the maker's own, or one whose role the maker has)")}},
		AdminMenu: []manifestkit.ModuleMenuItem{{Section: manifestkit.AdminSectionConfiguration,
			Item: manifestkit.AdminMenuItem{Label: i18n.N("Content API"), Path: AdminPath, Group: manifestkit.AdminGroupModules, Permission: PermAdminister, Keywords: i18n.N("API, REST, JSON, tokens, headless")}}},
		// The API answers maintenance mode itself: its own error, an
		// account that may use the site then reading on.
		MaintenancePaths: []string{APIPath},
		RobotsDisallow:   []string{APIPath},
		OffByDefault:     true,
	}
}

// RegisterSteps registers the module's own ent schema (its tables and
// migration files).
func RegisterSteps() {
	manifestkit.RegisterSchema(Name, ent.Schema)
}
