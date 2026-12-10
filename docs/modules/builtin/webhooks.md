---
title: Webhooks
description: The site's changes told to other services - content published, changed, deleted, comments posted, edited or hidden - as signed POST requests with JSON, sent in the background with retries.
sidebar:
  order: 18
---

The *Webhooks* module (`webhooks`) tells other services what changes on
the site. A webhook is an address and the events it wants. When one of
them happens, the site sends a `POST` request with JSON to that address:
content published, changed, unpublished, deleted, a comment posted,
edited or hidden.
Typical receivers:

- an automation service (n8n, Zapier, Make): a post to Telegram, a
  message to the team's chat;
- a CDN's cache to clear for a page that changed;
- a static site to rebuild from the [content API](./content-api.md);
- a search index or a CRM of your own.

Every request is signed with the webhook's secret as the
[Standard Webhooks](https://www.standardwebhooks.com/) specification
says, so the receiver knows it comes from the site. The requests go in
the background, right after the change is saved. One that fails is tried
again for about two days, and each webhook has a log of its deliveries.

The module starts disabled, and a new site doesn't install it. Enable
it on the **Modules** page (see [Using modules](../using-modules.md)).

## Where it is

**Configuration → Webhooks** (`/admin/config/webhooks`): the webhooks,
each one's page and its deliveries. The pages need the *Administer
webhooks* permission (an administrator with full access has it anyway).

:::caution
A webhook sends the site's content to the address it names: published
content's full text, comments with their authors. Give the permission
only to those who may decide where it goes. Making, changing and
deleting a webhook and making its new secret are recorded in the
[action log](./action-log.md).
:::

## Making a webhook

**+ Add webhook** opens the form:

- **Name** - what receives it, for you: "n8n", "Cloudflare purge".
- **URL** - where the requests go, `http://` or `https://`. A redirect
  isn't followed. The server itself and private networks are refused
  (see [Addresses](#addresses)).
- **Webhook enabled** - off, nothing is sent, and the deliveries still
  waiting are given up.
- **Events** - the ones the address is told of (at least one; see
  [Events](#events)).
- **Content types** - only the events of content of the types ticked,
  and of comments on it. None ticked - every type.
- **Headers** - up to 10 headers of the webhook's own, sent with each
  request (see [Headers](#headers)).

Once made, the webhook's page shows its **signing secret** (under *Show
secret*, with a *Copy* button). Give it to the receiving side: it checks
the requests' signature with it. **Make new secret** replaces it: the
requests are signed with the new one from then on, the ones still
waiting too, so the receiver needs it at once.

**Send test** sends the webhook a `ping` request at once and shows what
the address answered. It isn't tried again.

## Events

| Event | When |
|---|---|
| `content.created` | Content created, whatever its status: a draft too |
| `content.published` | Content became public: created so, published from its form, the bulk actions or the schedule, approved from moderation |
| `content.updated` | A save that left the content public, or not public, as it was |
| `content.unpublished` | Public content stopped being public: unpublished, or sent to moderation |
| `content.deleted` | Content put in the trash, or deleted for good when it wasn't there (deleting it from the trash later sends nothing) |
| `content.restored` | Content taken out of the trash |
| `comment.published` | A comment posted published, or approved later |
| `comment.updated` | A published comment's text changed - by its author or a moderator - and it stays published |
| `comment.unpublished` | A published comment stopped being shown: sent back to approval (by a moderator, a complaint, or a check of its author's edit) or marked as spam. Approved again, it is `comment.published` |
| `comment.deleted` | A comment deleted (its replies go with it, without events of their own) |
| `ping` | The test of the webhook's page |

Content created public is two events, `content.created` and then
`content.published`; a webhook that wants only "it's on the site now"
picks `content.published`. Every save of content is one event:
published, unpublished or updated.

## The request

```http
POST /hook HTTP/1.1
Content-Type: application/json
User-Agent: Kosatka-Webhooks/1
webhook-id: msg_8b1f0c2e6d3a4f5b9c7e1d2a3b4c5d6e
webhook-timestamp: 1796810400
webhook-signature: v1,K5oZfzN95Z9UVu1EsfQmfVNQhnkZ2pj9o9NDN/H/pI4=
```

The body:

```json
{
  "id": "msg_8b1f0c2e6d3a4f5b9c7e1d2a3b4c5d6e",
  "type": "content.published",
  "created_at": "2026-12-09T10:00:00Z",
  "data": {}
}
```

- `id` - the message's id, the same as `webhook-id`. Every webhook told
  of one event gets the same id, and so does every attempt to deliver
  it.
- `type` - the event.
- `created_at` - when it happened, UTC.
- `data` - what it is about, as below.

### Headers

A receiver that can't check the signature often lets a request in by a
key in a header of its own: n8n's *Header Auth*, `Authorization: Bearer
…` of Supabase's Edge Functions, `CF-Access-Client-Id` and
`CF-Access-Client-Secret` of an address behind Cloudflare Access,
`x-api-key` of an API gateway. The webhook's **Headers** send it: a name
and a value each, up to 10.

- The values are kept sealed, like the secret, and aren't shown again:
  the form shows the names only. A value left empty keeps the one
  saved; a name cleared removes its header.
- Saving the webhook with a **URL on another host** takes every value
  typed again: the saved ones aren't sent to another host, so whoever
  may change a webhook can't point it at their own server and read the
  keys. Another path, port or `https://` on the same host keep them.
- The site's own headers can't be set: `Content-Type`, `User-Agent`,
  `webhook-id`, `webhook-timestamp`, `webhook-signature`, `Host`,
  `Content-Length` and the connection's.
- The [action log](./action-log.md) records the headers' names, and
  marks a value changed, never the values.

A header is a static key: whoever sees one request can send others
with it. The signature binds the body and the time - check it where the
receiver can.

### Content's data

Public content - published, not on moderation, that a guest may view -
is given as the [content API](./content-api.md#get-apiv1contentid)
gives it to a guest: its title, address, dates, every field's value
(rendered texts, images with their styles' addresses), taxonomy terms.
The content API doesn't have to be enabled, and the fields its settings
leave out are given here. It's the content after the change:

```json
{
  "id": 42,
  "type": "article",
  "title": "Launch",
  "url": "https://example.com/news/launch",
  "path": "/news/launch",
  "langcode": "en",
  "status": "published",
  "created": "2026-12-09T13:00:00+03:00",
  "updated": "2026-12-09T13:00:00+03:00",
  "fields": {}
}
```

Content a guest can't see - a draft, content on moderation, of a type
only some roles may view - and deleted content are given by what names
them only, so a request never carries what a guest couldn't read:

```json
{ "id": 42, "type": "article", "status": "draft" }
```

When a public page has just left the site - `content.unpublished` of
content that was public, `content.deleted` of public content - `url` is
added: the address whose cached copy to clear.

```json
{ "id": 42, "type": "article", "status": "published", "url": "https://example.com/news/launch" }
```

### Comments' data

`comment.published` and `comment.updated` of a comment on content a
guest may view:

```json
{
  "id": 7,
  "parent_id": 5,
  "content": { "id": 42, "type": "article", "title": "Launch", "url": "https://example.com/news/launch" },
  "author": { "id": 3, "name": "reader", "url": "https://example.com/users/reader" },
  "created": "2026-12-09T13:05:00+03:00",
  "body": { "html": "<p>Great news!</p>" },
  "url": "https://example.com/comment/7"
}
```

`parent_id` - the comment it replies to, left out for one that replies
to none. `comment.unpublished`, `comment.deleted`, and a comment on
content a guest can't see: `{"id": 7, "content": {"id": 42}}` - a
receiver showing the comment removes it.

### The test's data

```json
{ "webhook": { "id": 1, "label": "n8n" } }
```

## Checking the signature

The receiver checks that a request is the site's before it acts on it:

1. The key: the secret's part after `whsec_`, decoded from base64.
2. The signed text: `webhook-id`, `.`, `webhook-timestamp`, `.`, and the
   request's body exactly as it came (not parsed and serialized again).
3. HMAC-SHA256 of the text with the key, in base64, is the signature:
   `webhook-signature` has it after `v1,` (the header may list several,
   separated by spaces - any one matching is enough). Compare them in
   constant time.
4. A `webhook-timestamp` more than five minutes from the receiver's
   clock is refused: an old request sent again by someone who caught it.

The Standard Webhooks libraries do all of it (JavaScript, Python, Go,
PHP, Ruby, Java, C#, Rust...): give them the secret, the headers and the
body. Without one, in Node.js:

```js
import crypto from "node:crypto";

function verify(secret, headers, body) {
  const key = Buffer.from(secret.slice("whsec_".length), "base64");
  const id = headers["webhook-id"];
  const ts = headers["webhook-timestamp"];
  if (Math.abs(Date.now() / 1000 - Number(ts)) > 300) return false;
  const expected = crypto.createHmac("sha256", key).update(`${id}.${ts}.${body}`).digest();
  return headers["webhook-signature"].split(" ").some((s) => {
    const [version, sig] = s.split(",");
    const given = Buffer.from(sig ?? "", "base64");
    return version === "v1" && given.length === expected.length && crypto.timingSafeEqual(given, expected);
  });
}
```

The guide [Telling other services of changes](../../guides/webhooks.md)
has whole receivers - in JavaScript, Python, Go and PHP, with and
without the libraries - and recipes: a post in Telegram through n8n, a
static site rebuilt by its host's deploy hook, a CDN's cache cleared.

## Delivery

- **When.** The events are queued in the save's own transaction: a
  save that fails sends nothing. Right after it is committed the site
  sends them in the background - the editor doesn't wait for the
  receivers. A minute's background job sends what is due later.
- **Delivered** means the address answered `2xx` within 10 seconds.
  Anything else - another code, a redirect, no answer, a timeout - is a
  failure.
- **Retries.** A failed delivery is tried again after 1 minute, then 5
  and 30 minutes, 2, 6, 12 and 24 hours: 8 attempts in about two days.
  Then it fails.
- **Once, or more.** A delivery whose answer was lost (the site stopped
  in the middle) is sent again: the receiver skips a `webhook-id` it has
  already handled.
- **Order.** Several deliveries go at once, so they may come in another
  order than they happened: use `created_at`, or read the content's
  current state from the content API.
- **A failing webhook is turned off.** When every delivery of a webhook
  has failed for 3 days, the site turns it off, gives up its waiting
  deliveries and records it in the action log; its list shows *turned
  off: failing*. Fix the receiver, **Send test**, then turn it on: it
  starts afresh. A webhook that fails now and then isn't turned off - one
  delivery that goes is enough.

## The deliveries' log

**Deliveries** on the webhook's page (and on the list) shows them, the
newest first:

- when, the event and what it was about;
- the state: *delivered*, *pending* with its next attempt's time, or
  *failed*;
- the attempts and the address's answer code;
- under *Request and answer*: the request's body and the first 1000
  characters of the answer (or the error, when there was none).

**Send again** makes a failed delivery pending again, its attempts
afresh. Deliveries are kept 30 days; the pending ones until they are
done.

## Addresses

A webhook's address can't be the server itself or a private network:
`localhost`, `127.0.0.1`, `10.x`, `172.16-31.x`, `192.168.x`, the
cloud's metadata address `169.254.169.254` and the like. It is checked
when the address is saved, and again each time a request connects,
after its name is resolved - a public name pointing there is refused
too. So an administrator's account can't be used to probe the network
behind the site.

A receiver on the same server or in the same private network (n8n in
the next container) needs the config's
[`outbound.allow_private_networks`](../../reference/configuration.md#outgoing-requests-outbound)
(`OUTBOUND_ALLOW_PRIVATE_NETWORKS=true`).

## The secrets

The signing secrets and the headers' values are kept in the database,
sealed with the site's `SECRETS_KEY` like the site's other secrets (see
[Secrets in the database](../../guides/security.md#secrets-in-the-database)).
A secret the key no longer opens - the key was lost - shows as such on
the webhook's page, and nothing is sent until **Make new secret**; the
headers - until they are entered again.

## Uninstalling

Uninstalling the module on the **Modules** page deletes its tables:
`webhooks` and `webhook_deliveries`.
