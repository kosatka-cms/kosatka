---
title: Content API
description: The site's content as JSON at /api/v1/ - for apps and other sites, read with tokens made for the site's accounts, or by anyone if the settings allow.
sidebar:
  order: 17
---

The *Content API* module (`content_api`) gives the site's content as
JSON at `/api/v1/`. A mobile app, a static site generator or another
site reads it: the content types, lists of content, a content item by
its ID or by its page's address, with every field's value, the taxonomy
and the menus. The API is read-only.

A request reads the site as an account: the one its token was made
for, or a guest when it has no token (if the settings allow that). It
gets what that account sees on the site, and nothing more:

- content it may not view is not found;
- unpublished content only for a token made to read it;
- texts are rendered as on their pages;
- addresses are absolute.

The module starts disabled, and a new site doesn't install it. Enable
it on the **Modules** page (see [Using modules](../using-modules.md)).
Until you make a token or allow reading without one, every request is
answered *401 Unauthorized*. Setting it up for a frontend, step by
step, is in the guide
[Content for apps and other sites](../../guides/content-api.md).

## Where it is

**Configuration → Content API** (`/admin/config/content-api`): the
tokens and the settings. **API reference** on it opens the API's
reference (see [The API's description](#the-apis-description)). Both
pages need the *Administer the content API* permission (an administrator
with full access has it anyway).

:::caution
Whoever has a token reads the site as its account. Make tokens for
accounts of their own, with only the roles they need (see
[Tokens](#tokens)), and give the permission only to those you would
trust with that.
:::

## Tokens

**New token** makes one:

| Field | |
|---|---|
| *Name* | Who or what uses it: an app, a site |
| *Account* | The account the token reads as. Pick it by typing its name; it must be active. Yours, or one whose role you have too; an administrator with full access picks any |
| *Unpublished content* | For a preview: the token reads the drafts and the content on moderation its account may view too. Off by default: published content only, whatever the account |
| *Works, days* | How many days the token works, 1 to 3 650. Empty means until revoked |
| *Rate, requests a minute* | The token's own rate. Empty means the settings' rate for tokens |

The page then shows the token, for example
`kapi_3f9c…` (`kapi_` and 48 hexadecimal digits). Copy it at once. It
is shown only this time, and the site keeps only a hash of it: a lost
token can't be shown again, only replaced. The list shows each token's
name, its first characters (and *unpublished too* for a token reading
unpublished content), its account, rate and term, and when it was last
used (to the hour).

**Revoke** deletes a token. Whatever uses it gets *401* from the next
request on. A token also stops working when it expires, or when its
account is blocked or deleted (deleting the account deletes its
tokens). The action log records tokens made and revoked.

### What a token's account means

A token is a key, not a person: the API doesn't know who sends the
request, only which token. With each request it checks that the token
is one it made (it keeps the token's hash), that it hasn't expired, and
that its account is active; then the request reads the site with that
account's roles, as they are now: the content types and the content
they may view, whether they may view unpublished content, whether they
use the site in maintenance mode. The account doesn't sign in, its
password plays no part, and its owner may not know of the token.

So:

- **Whoever has the token reads as the account**, from anywhere, until
  the token expires or is revoked. A token shipped in an app or a
  page's JavaScript is everyone's.
- **The account's roles are the token's.** Give the account another
  role, and its tokens read what that role may view from the next
  request on; block or delete it, and they stop working.
- **A token never sees more than its maker.** It can read as its maker,
  or as an account whose role its maker has too; only an administrator
  with full access makes tokens for any account. A user with the
  permission can't make a token reading as an administrator.

Make tokens for accounts of their own, not people's. Make a user for
each app or site (say, *api-frontend*), give it a role with only what
the token should read, and make the token for that user. A person's
account changes with their work, an app's stays as the app needs it.

### Unpublished content

A token reads published content only, even an administrator's, unless
*Unpublished content* is on. With it on, the token gets what its account
may view of the rest too: a draft or an item on moderation by its ID or
its address, the menus' links to them, and - for an account that may
view unpublished content - lists in any status (`status` in
[the list of content](#get-apiv1content)). Make such a token for a
preview, and keep it on the server that renders the preview.

## Settings

| Setting | |
|---|---|
| *Reading without a token* | Anyone reads the API as a guest: the published content guests may view. Off by default: every request needs a token |
| *Rate of a token, requests a minute* | Of each token without a rate of its own. 120 by default |
| *Rate without a token, requests a minute* | Of each address reading without a token. 60 by default |
| *Fields not given* | Fields the API never gives, to anyone, by content type. The field sets are listed too: their fields are those of components fields' components |

A rate is from 1 to 100 000 requests a minute. Half of a minute's
requests may come at once; after that they are allowed evenly. The
settings apply at once.

## Using the API

Send the token in the `Authorization` header:

```sh
curl -H "Authorization: Bearer kapi_…" https://example.com/api/v1/content/12
```

The token goes only in this header, never in the address, so it doesn't
end up in server logs or browser history. The API never looks at the
site's session cookie: without a token, a request is a guest's even
from a browser signed in to the site.

### Answers

An answer is JSON (`application/json; charset=utf-8`). What was asked
for is under `data`:

```json
{"data": {"id": 12, "type": "article", "title": "…", "fields": {…}}}
```

An error is under `error`, with a code to check and a message for
people:

```json
{"error": {"code": "not_found", "message": "No such content."}}
```

| Status | Code | When |
|---|---|---|
| 400 | `bad_request` | A required parameter is missing, or a parameter's value isn't one the endpoint takes (the message says which) |
| 401 | `unauthorized` | No token, and reading without one isn't allowed |
| 401 | `invalid_token` | The token is unknown, revoked or expired, or its account is blocked or deleted |
| 404 | `not_found` | No such content for this reader (missing, unpublished, not for its roles), no such vocabulary, term or menu, or no such address in the API |
| 429 | `rate_limited` | Over the rate: try again after `Retry-After` seconds |
| 503 | `maintenance` | The site is in maintenance mode. A token whose account may use the site then reads on |
| 500 | `internal` | Something went wrong on the site |

The `401` answers have a `WWW-Authenticate: Bearer` header,
with `error="invalid_token"` for a token that doesn't work.

### Rate

Every answer tells the reader's rate and what is left of it:
`X-RateLimit-Limit` (requests a minute) and `X-RateLimit-Remaining`. A
token is counted by itself; a guest is counted by address (behind a
proxy, the visitor's address comes from a
[trusted proxy](../../reference/configuration.md#the-server)). Over the
rate, the answer is *429* with `Retry-After`.

The counts are kept in the memory of the site's process. Several
processes behind one address each count on their own, and a restart
starts the counts over.

### Browsers and caching

The API answers any origin (`Access-Control-Allow-Origin: *`) and the
browsers' preflight requests (`OPTIONS`), with the `Authorization`
header allowed. It never takes cookies, so a page of another site can't
read through a visitor's session.

A reader with a token gets `Cache-Control: private, no-store`: its
answers are never cached. A guest's answers may be cached for a minute
(`public, max-age=60`). Every answer has `Vary: Authorization`. Errors
are never cached.

`robots.txt` asks crawlers to skip `/api/v1/` while the module is
enabled.

## Endpoints

### GET /api/v1/types

The content types the reader may view, with the fields the API gives,
in their order. A group field holds no value and isn't listed.

```json
{"data": [
  {"type": "article", "label": "Article", "description": "…", "fields": [
    {"name": "body", "label": "Body", "type": "text", "multiple": false, "html": true},
    {"name": "tags", "label": "Tags", "type": "taxonomy", "multiple": true}
  ]}
]}
```

`name` is the field's key in a content item's `fields`. `type` is the
field type; the value of each is in the table below. `multiple: true`
means the value is a list. `html: true` marks a text with HTML, whose
value is `{"html", "format"}` rather than a string.

### GET /api/v1/openapi.json

The API's description, an OpenAPI 3.1 document - see
[The API's description](#the-apis-description). It is the document
itself, not in `data`.

### GET /api/v1/content

A list of content: the published content the reader may view, of every
content type or those asked for, a part of it. Drafts and content on
moderation are listed only when asked for (`status`), the trash never.

| Parameter | |
|---|---|
| `type` | Of these content types, separated by commas: `type=article,news`. A type the reader may not view is answered *400*, as an unknown one |
| `status` | In these statuses, separated by commas: `published` (the default), `draft`, `moderation`, or `any` for every one. Other than `published` only with a token reading [unpublished content](#unpublished-content) whose account may view unpublished content; else *400* |
| `ids` | These items only, up to 50: `ids=12,7,30` |
| `term` | With any of these taxonomy terms (in any taxonomy field): `term=4,9` |
| `author` | By this account (its ID) |
| `langcode` | In this language: `langcode=en` |
| `promote`, `sticky` | Promoted to the front page or not, sticky or not: `true` or `false` |
| `updated_since` | Changed at or after it: a moment in RFC 3339 (`2026-12-01T10:00:00Z`), or a date (`2026-12-01`) - its start in the site's time zone |
| `sort` | The order: `created`, `updated`, `title` or `id`, with `-` descending; several separated by commas sort by the first, then the next. Default: `-created`, the newest first |
| `limit` | The items asked for: 20 by default, at most 50 |
| `offset` | The items skipped from the list's start: 0 by default |

```sh
curl -H "Authorization: Bearer kapi_…" \
  "https://example.com/api/v1/content?type=article&term=4&sort=-updated&limit=10"
```

```json
{"data": [{"id": 30, "type": "article", "title": "…", "fields": {…}}, …],
 "meta": {"limit": 10, "offset": 0, "count": 10, "total": 134},
 "links": {"next": "https://example.com/api/v1/content?limit=10&offset=10&sort=-updated&term=4&type=article", "prev": null}}
```

Each item is the whole content item, as `GET /api/v1/content/{id}` gives
it. In `meta`, `limit` and `offset` are those of the request, `count` is
the items given (fewer than `limit` at the list's end) and `total`
counts the whole list, and only what the reader may view.
`links.next` and `links.prev` are the next and the previous part of as
many items, with the request's other parameters, or `null`. An offset
past the end gives an empty list.

To keep a copy of the site's content up to date, ask for what changed
since the last time, oldest first:
`/api/v1/content?updated_since=2026-12-01T10:00:00Z&sort=updated`.
Unpublished or deleted content isn't in the list: compare the IDs, or
ask for each one by its ID (*404* means it's gone for the reader).

### GET /api/v1/content/{id}

The content item `id`.

### GET /api/v1/content/by-path?path=…

The content item whose page is at `path`: `/news/an-article`, the same
in another language (`/de/news/ein-artikel`), `/node/12`, or the full
address of the page.

Both give the content item:

```json
{"data": {
  "id": 7,
  "type": "film",
  "title": "Whale",
  "url": "https://example.com/films/whale",
  "path": "/films/whale",
  "langcode": "en",
  "status": "published",
  "created": "2026-11-01T07:00:00Z",
  "updated": "2026-11-20T05:15:00Z",
  "promote": true,
  "sticky": false,
  "author": {"id": 5, "name": "editor", "url": "https://example.com/users/editor"},
  "meta": {"title": "Whale", "description": "A film about a whale."},
  "fields": {
    "body": {"html": "<p>Read <a href=\"https://example.com/films/sea\">the sea</a>.</p>", "format": "full_html"},
    "subtitle": "Of the deep",
    "rating": 8.5,
    "released": true,
    "premiere": {"start": "2026-12-25", "end": null, "with_time": false},
    "genre": {"value": "drama", "label": "Drama"},
    "tags": [{"id": 30, "name": "Ocean", "url": "https://example.com/tags/ocean"}],
    "cover": {"id": 100, "url": "https://example.com/uploads/films/cover.jpg", "alt": "A whale",
      "width": 1200, "height": 800, "mime": "image/jpeg",
      "styles": {"thumb": {"url": "https://example.com/uploads/styles/thumb/films/cover.webp", "width": 150, "height": 100}}},
    "related": [{"id": 12, "type": "film", "title": "Sea", "url": "https://example.com/films/sea"}],
    "script": {"id": 200, "url": "https://example.com/uploads/films/script.pdf", "name": "Script.pdf", "size": 52344, "mime": "application/pdf"},
    "links": [{"url": "https://example.org/trailer", "title": "Trailer"}],
    "quotes": [{"id": 9, "type": "quote", "fields": {"said": "Hello"}}],
    "poster": null
  }
}}
```

- `url` is the page's full address and `path` is its path. `status` is
  `published`, or - for a token reading
  [unpublished content](#unpublished-content) - `draft` or `moderation`.
  `created` and `updated` are in the site's time zone. `author` is `null` when the
  content has no author.
- `meta` is the page's title and description, with the site's SEO
  templates applied.
- `fields` holds every field the API gives, by machine name. A field of
  several values holds a list (`[]` when empty). A field of one value
  holds the value, or `null`.

| Field type | Value |
|---|---|
| text | A string. A text with HTML: `{"html", "format"}`, rendered as on its page (images in their styles, the text format's filters, embeds), with absolute addresses; `format` is the text format's machine name, or `null` |
| email | A string. An address the field hides from harvesters is given only to a reader with a token; a guest gets `null` |
| phone | A string |
| number | A number |
| bool | `true` or `false` |
| date | `{"start", "end", "with_time"}`: a date `2026-12-25`, or with a time in RFC 3339; `end` is `null` without an end |
| list | `{"value", "label"}` |
| taxonomy | `{"id", "name", "url"}`; `url` is `null` when the term has no page |
| reference | `{"id", "type", "title", "url"}`: only published content the reader may view, as on its page |
| image | `{"id", "url", "alt", "width", "height", "mime", "styles"}`: `url` is the original, `styles` - each image style's `{"url", "width", "height"}`. A field's default image isn't given: an empty field is `null` |
| file | `{"id", "url", "name", "size", "mime"}`: `size` in bytes. Private files aren't given |
| link | `{"url", "title"}`, `url` absolute |
| location | `{"lat", "lng", "address"}`: degrees, and the address - an empty string without one |
| user | `{"id", "name", "url"}`: the name and the profile, nothing else of the account |
| components | A list of `{"id", "type", "fields"}`: `type` is the field set, `fields` as an item's |

### Taxonomy and menus

The taxonomy's terms and the menus' links are given in a language:
`langcode`, one of the site's languages (`langcode=de`), or the site's
default without it. Their names and titles are translated, and their
addresses are in that language. A language the site doesn't have is
answered *400*.

### GET /api/v1/vocabularies

The taxonomy vocabularies, by their weight.

```json
{"data": [{"id": 2, "name": "Tags", "description": "…", "term_pages": true}]}
```

`term_pages` says whether the vocabulary's terms have pages on the site.

### GET /api/v1/vocabularies/{id}/terms

The vocabulary's terms, a part of them: `limit` (100 by default, at most
500) and `offset`, with `meta` and `links` as in
[the list of content](#get-apiv1content); and `langcode`. The terms come
in their tree's order: each followed by the terms under it, siblings by
weight, then by name. Build the tree from `parent` and `depth`, or show
the list as it is, indented by `depth`.

```json
{"data": [
  {"id": 30, "vocabulary": 2, "name": "Ocean", "description": "<p>…</p>",
   "url": "https://example.com/tags/ocean", "path": "/tags/ocean", "parent": null, "depth": 0, "weight": 0, "fields": {}},
  {"id": 31, "vocabulary": 2, "name": "Whales", "description": "",
   "url": "https://example.com/tags/whales", "path": "/tags/whales", "parent": 30, "depth": 1, "weight": 0, "fields": {}}
 ],
 "meta": {"limit": 100, "offset": 0, "count": 2, "total": 2},
 "links": {"next": null, "prev": null}}
```

`description` is HTML with absolute addresses, or `""`. `url` and `path`
are the term's page, `null` when its vocabulary's terms have none.
`parent` is `null` for a root term; `depth` is 0 for it.

`fields` holds the term's values of its vocabulary's
[fields](../../guides/taxonomy.md#term-fields) by their machine names,
each as a content item's field of its type
([the table above](#get-apiv1contentby-pathpath)), an empty one `null`;
`{}` for a vocabulary without fields. A field's value is the same in
every `langcode`.

```json
{"id": 40, "vocabulary": 5, "name": "Oakwood", "…": "…",
 "fields": {"country": "Sweden", "logo": {"id": 120, "url": "https://example.com/uploads/logos/oakwood.png", "…": "…"}}}
```

### GET /api/v1/terms/{id}

The term `id`, as in the list, with `langcode`.

### GET /api/v1/menus

The menus, without their links.

```json
{"data": [{"name": "main", "label": "Main menu", "description": "…"}]}
```

### GET /api/v1/menus/{name}

The menu `name` (its machine name) and its links, a tree, with
`langcode`: the enabled links, as the site's pages show them in that
language.

```json
{"data": {"name": "main", "label": "Main menu", "description": "…", "items": [
  {"id": 1, "title": "Films", "url": "https://example.com/films", "path": "/films",
   "target": {"type": "view", "id": 3}, "children": [
    {"id": 2, "title": "Whale", "url": "https://example.com/films/whale", "path": "/films/whale",
     "target": {"type": "content", "id": 7}, "children": []}
  ]},
  {"id": 4, "title": "Code", "url": "https://code.example.org", "path": null,
   "target": {"type": "url", "id": null}, "children": []}
]}}
```

`target` is what the link leads to: `content`, a taxonomy `term` or a
`view` (with its ID), or an address (`url`, no ID). An address of
another site is as entered, without `path`. A link to content the
reader may not view, unpublished (unless the token reads
[unpublished content](#unpublished-content)), or gone, isn't given, nor
the links under it. A link whose term or View is gone has `url` and `path` `null`.

## The API's description

`GET /api/v1/openapi.json` gives the API as an
[OpenAPI 3.1](https://spec.openapis.org/oas/v3.1.0) document: the
endpoints, their parameters and answers, the errors, the token's
scheme, and the schema of each content type's item with every field
typed by its field type (the table above). It is made for its reader: it
has the content types the reader may view and the fields the API gives.
Like any request it needs a token, unless the settings allow reading
without one.

Tools read it: generate a typed client from it (for example, save it
with `curl -H "Authorization: Bearer kapi_…" -o api.json
https://example.com/api/v1/openapi.json`, then `npx openapi-typescript
api.json -o api.d.ts`), or import it into an API client. The
schemas are named `Content.<type>` (an item of the type), `Content`
(an item of any type, told apart by `type`), `Component.<field set>` (a
component of a components field), `Text`, `Image`, `User`… for the values, and
`Vocabulary`, `TaxonomyTerm`, `Menu`, `MenuTree`, `MenuLink` for the
taxonomy and the menus.

**API reference** on the module's page
(`/admin/config/content-api/reference`) shows the document in
[Swagger UI](https://swagger.io/tools/swagger-ui/), as the administrator
would read the site: every endpoint, its parameters and answers, and
the fields of each content type. The endpoints are in sections:
*Content*, *Taxonomy*, *Menus* and *API* (the description itself). To try a request there, press
**Authorize**, paste a token and use **Try it out**: the request goes
to the API with that token, and the answer is what the token's account
gets. The page loads nothing from other servers; Swagger UI comes with
the module.
