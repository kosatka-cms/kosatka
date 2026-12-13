// Package csvimport - the CSV import module: the source "app import csv"
// (tableimport) - the rows of a table as items of a content type, the table
// read by the package table. It runs from the command line: the site's
// parts are none.
package csvimport

import "github.com/kosatka-cms/kosatka/modulekit"

// Wire - nothing for the running site: the import is a command
// (manifest.RegisterSteps registers its source).
func Wire(modulekit.Deps) modulekit.Parts { return modulekit.Parts{} }
