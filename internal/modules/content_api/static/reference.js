// The content API's reference page (admin/content_api_reference.html):
// Swagger UI over the API's OpenAPI document. No validator badge: it
// would send the document's address to validator.swagger.io, and the
// engine's pages don't call other servers.
(function () {
  var el = document.getElementById('content-api-reference');
  if (!el || typeof window.SwaggerUIBundle !== 'function') {
    return;
  }
  window.SwaggerUIBundle({
    url: el.dataset.openapiUrl,
    domNode: el,
    validatorUrl: null,
    deepLinking: false,
    docExpansion: 'list',
    defaultModelsExpandDepth: 0,
    persistAuthorization: false,
    tryItOutEnabled: false
  });
})();
