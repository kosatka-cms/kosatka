---
title: Content for apps and other sites
description: Give the site's content to a frontend of its own, a mobile app or a static site generator through the content API - an account and a role for the reader, a token, the requests a frontend makes, keeping up with changes, a preview of drafts.
sidebar:
  order: 16
---

A site's content can be shown by more than its own pages: by a frontend
written separately (with Next.js, Nuxt, Astro…), a mobile app, a static
site generator, another site. Editors keep working in the admin, and
the other program reads what they publish as JSON, from the *Content
API* module.

This guide sets the API up for such a reader, step by step: an account
for it, a token, the requests it makes, and a preview of drafts. Every
endpoint, parameter and field is described on the module's page,
[Content API](../modules/builtin/content-api.md).

## What the reader gets

- the content types and their fields;
- lists of content - by type, taxonomy term, author, language, changed
  since a moment - sorted and in parts;
- a content item by its ID or by its page's address, with every field's
  value: texts rendered as on their pages, images with their styles,
  references, files;
- the taxonomy's vocabularies and terms, and the menus as trees;
- a description of all that in OpenAPI, to generate a typed client
  from.

The addresses in the answers are absolute, the site's. The API only
reads: content is written in the admin.

## 1. Enable the module

On **Modules** (`/admin/config/modules`) enable *Content API*. Its page
is then **Configuration → Content API** (`/admin/config/content-api`);
it takes the *Administer the content API* permission, which an
administrator has.

Until there is a token, every request to `/api/v1/` is answered
*401*:

```sh
curl -i https://example.com/api/v1/types
```

## 2. An account for the reader

A token reads the site as an account: it gets what the account may
view, as the account's role allows at the moment of the request.
Whoever has the token reads as that account. So make the token not for
a person's account, but for an account of the reader's own, with only
what the reader should read.

1. **A role.** In `/admin/users/roles` add one, say *API reader*
   (`api_reader`). A role without any permissions reads what any
   signed-in user reads: the published content of the types open to
   everyone. If some types are only for some roles (a type's *Who may
   view*, see [Content types](./content-types.md#type-settings)), tick
   the new role there for those the reader should have. Give it no
   other permissions: the API needs none.
2. **An account.** In `/admin/users/create` add a user, say
   *api-frontend*, with that role and the status *Active*. It needs an
   e-mail address: use one of yours (`api@example.com`). Choose *Set a
   password now* and type a long random password you don't keep: nobody
   signs in as this account, and its token doesn't use the password.

Make an account for each reader - the frontend, the app, a partner's
site: each one's access is then set, and stopped, by itself.

## 3. A token

On **Configuration → Content API** fill in **New token**:

| Field | |
|---|---|
| *Name* | Who uses it: *Frontend* |
| *Account* | *api-frontend* |
| *Unpublished content* | Off (see [A preview of drafts](#6-a-preview-of-drafts)) |
| *Works, days* | Empty - until revoked; or the days until you mean to replace it |
| *Rate, requests a minute* | Empty - the settings' rate, 120 a minute; more for a reader making many requests at once, such as a static site's build |

Make it as an administrator. A user may make tokens only for their own
account or for one whose role they have too, so that a token never sees
more than its maker; only full access makes them for any account.

The page shows the token (`kapi_…`) once: copy it then. Keep it where
the reader's server keeps its secrets - an environment variable such as
`KOSATKA_API_TOKEN`, a CI secret - and not in its code.

Check it:

```sh
curl -H "Authorization: Bearer $KOSATKA_API_TOKEN" https://example.com/api/v1/types
```

Or open **API reference** on the module's page, press **Authorize**,
paste the token and try any endpoint with **Try it out**.

:::caution
A token in a browser or in a mobile app is everyone's: anyone can take
it from the page's code or the app. Keep tokens on servers - the one
that renders the pages, builds the static site or stands between the
app and the site. JavaScript that reads the site right in the visitor's
browser uses no token: turn on *Reading without a token* in the
module's settings, and it reads as a guest - the published content
guests may view.
:::

## 4. The requests

Every request carries the token in its `Authorization` header. A small
helper in JavaScript (any language does the same):

```js
const site = "https://example.com";

// api("/content?type=article") or an address from links.next
async function api(path) {
  const url = path.startsWith("http") ? path : `${site}/api/v1${path}`;
  const res = await fetch(url, {
    headers: {Authorization: `Bearer ${process.env.KOSATKA_API_TOKEN}`},
  });
  if (res.status === 404) return null;
  const body = await res.json();
  if (!res.ok) throw new Error(`${body.error.code}: ${body.error.message}`);
  return body;
}
```

What a frontend usually asks for:

| For | Request |
|---|---|
| A page, by its address | `/content/by-path?path=/news/an-article` |
| The newest articles, ten at a time | `/content?type=article&limit=10`, then its `links.next` |
| A section's or a tag's page | `/content?term=4&limit=10` |
| The site's menu | `/menus/main` |
| A vocabulary's terms, for a tree (with their [fields](./taxonomy.md#term-fields)) | `/vocabularies/2/terms` |
| What the content types' fields are | `/types` |

**A page by its address.** The frontend takes the address the visitor
opened and asks the API what is there:

```js
const item = await api("/content/by-path?path=" + encodeURIComponent(path));
if (!item) return notFound(); // nothing there, or not for this reader
render(item.data);            // item.data.type picks the template
```

`item.data.fields` holds the fields by their machine names. A text with
HTML is `{"html", "format"}`, ready to insert: rendered as on the
site's page, with absolute addresses. The value of each field type is
in [the module's table](../modules/builtin/content-api.md#get-apiv1contentby-pathpath).

**A list in parts.** `meta.total` is how many items the list has, and
`links.next` is the address of the next part, `null` at the end:

```js
for (let next = "/content?type=article&limit=50"; next; ) {
  const part = await api(next);
  part.data.forEach(save);
  next = part.links.next;
}
```

### A typed client

The API describes itself in OpenAPI, with the content types and fields
its reader may view. Generate types from that, for example for
TypeScript:

```sh
curl -H "Authorization: Bearer $KOSATKA_API_TOKEN" -o kosatka-api.json \
  https://example.com/api/v1/openapi.json
npx openapi-typescript kosatka-api.json -o kosatka-api.d.ts
```

An item of a type is `Content.<type>` there (see
[The API's description](../modules/builtin/content-api.md#the-apis-description)).
Generate the types again when a content type or a field changes.

## 5. Keeping up with changes

Answers to a token aren't cached anywhere on the way
(`Cache-Control: private, no-store`): the reader decides how long to
keep what it got. Three common ways:

- **Render on request, keep for a while.** A frontend rendering pages
  on its server keeps each answer for a minute or more, then asks
  again.
- **Build, then update.** A static site builds once from the lists,
  then asks only for what changed since the last build, oldest first:
  `/content?updated_since=2026-12-01T10:00:00Z&sort=updated&limit=50`.
  Content unpublished or deleted since isn't in that list: compare the
  IDs, or ask for each one by its ID - *404* means it's gone for the
  reader.
- **Be told.** With the [Webhooks](../modules/builtin/webhooks.md)
  module the site itself tells the reader - or its host's build - when
  content is published, changed or deleted: see [Telling other services
  of changes](./webhooks.md#a-static-site-rebuilt).

A token makes 120 requests a minute by default. A build making more
needs a rate of its own on its token; it also takes fewer requests
when it asks for whole lists, 50 items a request, or for up to 50 items
at once by their IDs (`/content?ids=12,7,30`), rather than for each
item.

## 6. A preview of drafts

Editors may want to see a draft in the frontend before publishing it.
The token above never gives one: without *Unpublished content* a token
reads published content only, even one made for an administrator. A
preview takes an account and a token of its own:

1. **A role** that may view unpublished content: add *API preview*
   (`api_preview`) and tick *View unpublished content* for it on
   `/admin/users/permissions` (and, as for the reader's role, the types
   closed to other roles).
2. **An account** with that role, say *api-preview*.
3. **A token** for that account, with *Unpublished content* on.

The preview token reads what its account may view, published or not:

- `/content/{id}` and `/content/by-path` give a draft or an item on
  moderation too, with `"status": "draft"` or `"moderation"`;
- `/content?status=draft,moderation` lists them (`status=any` - every
  item, published or not);
- the menus keep their links to them.

Keep the preview token on the frontend's server, and use it only for
the frontend's preview pages, behind the frontend's own sign-in:
whoever opens a page made with it sees the drafts. The public pages
keep the reader's token, so a draft never reaches them by mistake.

:::tip
To show a draft on the site itself to someone without an account, make
a [preview link](./content-types.md#preview-links) instead.
:::

## Replacing and stopping a token

A token can't be shown again: a lost one is replaced. To replace a
token without stopping the reader, make a new one for the same account,
put it in the reader's settings, then **Revoke** the old one. A revoked
token is answered *401* from the next request on.

To stop a reader at once, revoke its token, or block its account
(`/admin/users`): that stops every token of the account.

## When it doesn't work

| Answer | Why |
|---|---|
| *401* `unauthorized` | No token in the request, and reading without one is off. Check the header: `Authorization: Bearer kapi_…` |
| *401* `invalid_token` | The token is unknown, revoked or expired, or its account is blocked or deleted |
| *404* for content that exists | The token's account may not view it: a draft (and the token doesn't read unpublished content), a type or an item closed to its role, an item in the trash |
| *400* for `type` | The account may not view that type: it is answered as an unknown one |
| *400* for `status` | The token doesn't read unpublished content, or its account may not view it |
| A field missing from `fields` | The module's settings don't give it (*Fields not given*) |
| *429* `rate_limited` | Over the token's rate: wait `Retry-After` seconds, or give the token a higher rate |
| *503* `maintenance` | The site is in maintenance mode; a token whose account may use the site then reads on |
