// Package manifest declares the CSV import module (its registry entry):
// its page in the admin and "app import csv" make items of a table's rows.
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
// records what an import brought); its page is the core's, of its source
// (importkit.Page). On by default - it does nothing until an import runs.
func Module() manifestkit.Module {
	return manifestkit.Module{
		Name: Name, Label: i18n.N("CSV import"),
		Description:      i18n.N("Makes content of a table saved as CSV (Excel, Google Sheets, an accounting system): its rows become items of any content type, its columns their fields; the same table again updates them. Configuration → CSV import, or the command app import csv."),
		Category:         manifestkit.CategoryIntegrations,
		InstallByDefault: true,
		AdminMenu: []manifestkit.ModuleMenuItem{{Section: manifestkit.AdminSectionConfiguration,
			Item: manifestkit.AdminMenuItem{Label: i18n.N("CSV import"), Path: importkit.PagePath(tableimport.SourceName), Group: manifestkit.AdminGroupModules,
				Permission: manifestkit.PermFullAccess, Keywords: i18n.N("table, Excel, spreadsheet, Google Sheets, upload content, migrate")}}},
	}
}

// RegisterSteps registers the module's import source (manifests.Register:
// the commands see it without starting the site).
func RegisterSteps() {
	importkit.Register(tableimport.Source(Name))
}
