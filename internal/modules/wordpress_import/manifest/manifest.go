// Package manifest declares the WordPress import module (its registry
// entry): its page in the admin and "app import wordpress" bring a
// WordPress site from its export.
package manifest

import (
	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wpimport"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/modulekit/manifestkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Name - the module's machine name.
const Name = "wordpress_import"

// Module - the module's registry entry: no tables of its own (the core
// records what an import brought); its page is the core's, of its source
// (importkit.Page). On by default - it does nothing until an import runs.
func Module() manifestkit.Module {
	return manifestkit.Module{
		Name: Name, Label: i18n.N("WordPress import"),
		Description:      i18n.N("Brings a WordPress site from its export file: authors, categories and tags, media, posts and pages with their comments; the old addresses redirect to the new ones. Configuration → WordPress import, or the command app import wordpress."),
		Category:         manifestkit.CategoryIntegrations,
		InstallByDefault: true,
		AdminMenu: []manifestkit.ModuleMenuItem{{Section: manifestkit.AdminSectionConfiguration,
			Item: manifestkit.AdminMenuItem{Label: i18n.N("WordPress import"), Path: importkit.PagePath(wpimport.SourceName), Group: manifestkit.AdminGroupModules,
				Permission: manifestkit.PermFullAccess, Keywords: i18n.N("migrate, move, WXR, export file, blog")}}},
	}
}

// RegisterSteps registers the module's import source (manifests.Register:
// the commands see it without starting the site).
func RegisterSteps() {
	importkit.Register(wpimport.Source(Name))
}
