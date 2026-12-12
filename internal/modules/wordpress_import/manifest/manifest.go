// Package manifest declares the WordPress import module (its registry
// entry): "app import wordpress" brings a WordPress site from its export.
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
// records what an import brought), no pages; on by default - it does
// nothing until "app import wordpress" runs.
func Module() manifestkit.Module {
	return manifestkit.Module{
		Name: Name, Label: i18n.N("WordPress import"),
		Description:      i18n.N("Brings a WordPress site from its export file: authors, categories and tags, media, posts and pages with their comments; the old addresses redirect to the new ones. Run from the command line: app import wordpress."),
		Category:         manifestkit.CategoryIntegrations,
		InstallByDefault: true,
	}
}

// RegisterSteps registers the module's import source (manifests.Register:
// "app import" sees it without starting the site).
func RegisterSteps() {
	importkit.Register(wpimport.Source(Name))
}
