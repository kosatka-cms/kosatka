// Package manifest declares the CSV import module (its registry entry): its
// pages in the admin, "app import csv" and "app export csv" make items of a
// table's rows and a table of the items.
package manifest

import (
	"github.com/kosatka-cms/kosatka/internal/modules/csv_import/tableimport"
	"github.com/kosatka-cms/kosatka/modulekit/importkit"
	"github.com/kosatka-cms/kosatka/modulekit/manifestkit"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Name - the module's machine name.
const Name = "csv_import"

// Module - the module's registry entry: no tables of its own (the core
// records what an import brought); its pages are the core's, of its source
// (importkit.Page, importkit.ExportPage). On by default - it does nothing
// until an import or an export runs.
func Module() manifestkit.Module {
	return manifestkit.Module{
		Name: Name, Label: i18n.N("CSV import and export"),
		Description:      i18n.N("Makes content of a table saved as CSV (Excel, Google Sheets, an accounting system): its rows become items of any content type, its columns their fields; the same table again updates them. Writes the items of a type as such a table: to correct many at once or to take them to another site. Configuration → CSV import, CSV export, or the commands app import csv and app export csv."),
		Category:         manifestkit.CategoryIntegrations,
		InstallByDefault: true,
		AdminMenu: []manifestkit.ModuleMenuItem{{Section: manifestkit.AdminSectionConfiguration,
			Item: manifestkit.AdminMenuItem{Label: i18n.N("CSV import"), Path: importkit.PagePath(tableimport.SourceName), Group: manifestkit.AdminGroupModules,
				Permission: manifestkit.PermFullAccess, Keywords: i18n.N("table, Excel, spreadsheet, Google Sheets, upload content, migrate")}},
			{Section: manifestkit.AdminSectionConfiguration,
				Item: manifestkit.AdminMenuItem{Label: i18n.N("CSV export"), Path: importkit.ExportPagePath(tableimport.SourceName), Group: manifestkit.AdminGroupModules,
					Permission: manifestkit.PermFullAccess, Keywords: i18n.N("table, Excel, spreadsheet, Google Sheets, download content, edit many items, migrate")}}},
	}
}

// RegisterSteps registers the module's import source (manifests.Register:
// the commands see it without starting the site).
func RegisterSteps() {
	importkit.Register(tableimport.Source(Name))
}
