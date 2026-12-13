// Package csvimport - the CSV import module: its source (tableimport) makes
// items of a content type of a table's rows, and a table of the items; the
// table is read by the package table. The commands and the pages in the
// admin are the core's, so the running site gets no parts of it.
package csvimport

import "github.com/kosatka-cms/kosatka/modulekit"

// Wire - nothing for the running site: the manifest registers the source
// (manifest.RegisterSteps), the core runs it.
func Wire(modulekit.Deps) modulekit.Parts { return modulekit.Parts{} }
