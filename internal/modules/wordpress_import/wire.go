// Package wordpressimport - the WordPress import module: the source
// "app import wordpress" (wpimport) - a WordPress site from its export
// file (WXR), read by wxr, its posts' HTML made plain by wpcontent. It
// runs from the command line: the site's parts are none.
package wordpressimport

import "github.com/kosatka-cms/kosatka/modulekit"

// Wire - nothing for the running site: the import is a command
// (manifest.RegisterSteps registers its source).
func Wire(modulekit.Deps) modulekit.Parts { return modulekit.Parts{} }
