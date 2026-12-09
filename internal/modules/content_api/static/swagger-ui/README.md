# Swagger UI

The API reference page (`templates/admin/content_api_reference.html`)
shows the API's OpenAPI document with Swagger UI, served from here: the
engine's pages load nothing from other servers.

- Package: `swagger-ui-dist` 5.36.0 (npm), Apache-2.0 (`LICENSE`,
  `NOTICE`; the bundled libraries' licenses -
  `swagger-ui-bundle.js.LICENSE.txt`).
- `swagger-ui-bundle.min.js` - the package's `swagger-ui-bundle.js` as it
  is; `swagger-ui.min.css` - its `swagger-ui.css` without the source map
  comment (the maps aren't here). Named `.min.*` for the template
  functions `moduleJS` and `moduleCSS`.

Updating: take the two files of a new version the same way, check the
page (the document loads, Authorize and Try it out send a request).
