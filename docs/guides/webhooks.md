---
title: Telling other services of changes
description: Webhooks - a post in Telegram, a static site rebuilt, a CDN's cache cleared when content is published or changed; a receiver that checks the requests' signature, in JavaScript, Python, Go and PHP.
sidebar:
  order: 17
---

When content is published, changed or deleted, or a comment is posted,
edited or hidden, the site can tell other programs at once: an
automation service posts the news to Telegram, a static site rebuilds,
a CDN clears the page from its cache. It does it with *webhooks*: a `POST` request with JSON,
signed, to an address you give.

This guide sets a webhook up, writes a receiver that checks the
requests' signature, and goes through common recipes. Every event,
header and field is described on the module's page,
[Webhooks](../modules/builtin/webhooks.md).

## 1. A webhook

1. On **Modules** (`/admin/config/modules`) enable *Webhooks*. Its page
   is then **Configuration → Webhooks** (`/admin/config/webhooks`); it
   takes the *Administer webhooks* permission, which an administrator
   has.
2. **+ Add webhook**: a name, the receiver's address, the events it
   wants (say *Published*, *Updated*, *Unpublished*, *Deleted*), the
   content types (none ticked - every type). **Make webhook**.
3. On the webhook's page, open **Show secret** and **Copy** it: the
   receiver checks the signature with it.
4. **Send test**: the site sends a `ping` at once and shows what the
   receiver answered; the webhook's **Deliveries** keep it, with the
   request and the answer.

From then on every event is sent right after the change is saved, in
the background. A receiver that is down gets it again later, for about
two days (see [Delivery](../modules/builtin/webhooks.md#delivery)).

## 2. A receiver

What a receiver does with a request:

1. **Reads the body as it came**, before parsing it: the signature is
   over those exact bytes. A JSON parsed and written again has other
   bytes, and its signature doesn't check out.
2. **Checks the signature** with the secret and refuses a request
   without a good one (`401`). A receiver that can't check it - an
   automation service, a gateway - may check a key in a header instead:
   the webhook's **Headers** send it (see
   [Headers](../modules/builtin/webhooks.md#headers)).
3. **Skips a message it has handled**: the same `webhook-id` may come
   twice when the answer to the first was lost.
4. **Answers `2xx` within 10 seconds.** Anything slower is a failure,
   and the request comes again. Slow work - a build, a post to a chat -
   goes after the answer or to a queue of the receiver's own.
5. **Acts by `type`**: `content.published`, `comment.published`,
   `ping`…

The examples below check the signature themselves, with only the
language's standard library. The [Standard
Webhooks](https://www.standardwebhooks.com/) libraries do the same in
one call; their use is shown after each example.

### Node.js

With [Express](https://expressjs.com/): `express.raw` keeps the body as
it came.

```js
import crypto from "node:crypto";
import express from "express";

// verify - whether the request is the site's: headers - its headers,
// body - its body as it came (a string or a Buffer), secret - "whsec_…".
function verify(secret, headers, body) {
  const key = Buffer.from(secret.replace(/^whsec_/, ""), "base64");
  const id = headers["webhook-id"];
  const ts = headers["webhook-timestamp"];
  if (!id || !ts || Math.abs(Date.now() / 1000 - Number(ts)) > 5 * 60) return false;
  const expected = crypto.createHmac("sha256", key).update(`${id}.${ts}.`).update(body).digest();
  return (headers["webhook-signature"] ?? "").split(" ").some((part) => {
    const [version, signature] = part.split(",");
    const given = Buffer.from(signature ?? "", "base64");
    return version === "v1" && given.length === expected.length && crypto.timingSafeEqual(given, expected);
  });
}

const app = express();
app.post("/hook", express.raw({ type: "application/json" }), (req, res) => {
  if (!verify(process.env.WEBHOOK_SECRET, req.headers, req.body)) return res.sendStatus(401);
  const event = JSON.parse(req.body);
  res.sendStatus(204); // answered: the rest takes its time
  if (event.type === "content.published") {
    console.log("published:", event.data.title, event.data.url);
  }
});
app.listen(3000);
```

With the library (`npm install standardwebhooks`):

```js
import { Webhook } from "standardwebhooks";

const wh = new Webhook(process.env.WEBHOOK_SECRET); // the whole "whsec_…"
// in the handler: throws WebhookVerificationError, else gives the parsed body
const event = wh.verify(req.body, req.headers);
```

### Python

With [Flask](https://flask.palletsprojects.com/): `request.get_data()`
is the body as it came.

```python
import base64, hashlib, hmac, os, time
from flask import Flask, request

def verify(secret: str, headers, body: bytes) -> bool:
    """Whether the request is the site's: headers - its headers,
    body - its body as it came (bytes), secret - "whsec_..."."""
    key = base64.b64decode(secret.removeprefix("whsec_"))
    msg_id, ts = headers.get("webhook-id"), headers.get("webhook-timestamp")
    if not msg_id or not ts or abs(time.time() - int(ts)) > 5 * 60:
        return False
    mac = hmac.new(key, f"{msg_id}.{ts}.".encode() + body, hashlib.sha256)
    expected = base64.b64encode(mac.digest()).decode()
    return any(
        version == "v1" and hmac.compare_digest(signature, expected)
        for version, _, signature in (part.partition(",") for part in headers.get("webhook-signature", "").split())
    )

app = Flask(__name__)

@app.post("/hook")
def hook():
    if not verify(os.environ["WEBHOOK_SECRET"], request.headers, request.get_data()):
        return "", 401
    event = request.get_json()
    if event["type"] == "content.published":
        print("published:", event["data"]["title"], event["data"]["url"])
    return "", 204
```

With the library (`pip install standardwebhooks`, Python 3.10 or newer):

```python
from standardwebhooks.webhooks import Webhook

wh = Webhook(os.environ["WEBHOOK_SECRET"])  # the whole "whsec_..."
# in the handler: raises WebhookVerificationError, else gives the parsed body
event = wh.verify(request.get_data(), dict(request.headers))
```

### Go

```go
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// verify - whether the request is the site's: h - its headers, body - its
// body as it came, secret - "whsec_…".
func verify(secret string, h http.Header, body []byte) bool {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil {
		return false
	}
	id, ts := h.Get("webhook-id"), h.Get("webhook-timestamp")
	sent, err := strconv.ParseInt(ts, 10, 64)
	if id == "" || err != nil || math.Abs(float64(time.Now().Unix()-sent)) > 5*60 {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + ts + "."))
	mac.Write(body)
	expected := mac.Sum(nil)
	for _, part := range strings.Fields(h.Get("webhook-signature")) {
		version, signature, _ := strings.Cut(part, ",")
		given, err := base64.StdEncoding.DecodeString(signature)
		if version == "v1" && err == nil && hmac.Equal(given, expected) {
			return true
		}
	}
	return false
}

func main() {
	secret := os.Getenv("WEBHOOK_SECRET")
	http.HandleFunc("POST /hook", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
		if err != nil || !verify(secret, r.Header, body) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var event struct {
			ID   string          `json:"id"`
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body, &event); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		log.Printf("%s %s", event.Type, event.Data)
	})
	log.Fatal(http.ListenAndServe(":3000", nil))
}
```

With the library (`go get github.com/standard-webhooks/standard-webhooks/libraries`):

```go
import standardwebhooks "github.com/standard-webhooks/standard-webhooks/libraries/go"

wh, err := standardwebhooks.NewWebhook(secret) // the whole "whsec_…"
// in the handler: an error (errors.Is: ErrNoMatchingSignature, ErrMessageTooOld…) - not the site's
err = wh.Verify(body, r.Header)
```

### PHP

`php://input` is the body as it came; the headers are in `$_SERVER` as
`HTTP_WEBHOOK_ID` and so on.

```php
<?php
// verify - whether the request is the site's: $id, $ts, $signatures - its
// webhook-* headers, $body - its body as it came, $secret - "whsec_…".
function verify(string $secret, string $id, string $ts, string $signatures, string $body): bool
{
    $key = base64_decode(preg_replace('/^whsec_/', '', $secret));
    if ($id === '' || !ctype_digit($ts) || abs(time() - (int) $ts) > 5 * 60) {
        return false;
    }
    $expected = base64_encode(hash_hmac('sha256', "$id.$ts.$body", $key, true));
    foreach (explode(' ', $signatures) as $part) {
        [$version, $signature] = array_pad(explode(',', $part, 2), 2, '');
        if ($version === 'v1' && hash_equals($expected, $signature)) {
            return true;
        }
    }
    return false;
}

$body = file_get_contents('php://input');
$ok = verify(
    getenv('WEBHOOK_SECRET'),
    $_SERVER['HTTP_WEBHOOK_ID'] ?? '',
    $_SERVER['HTTP_WEBHOOK_TIMESTAMP'] ?? '',
    $_SERVER['HTTP_WEBHOOK_SIGNATURE'] ?? '',
    $body
);
if (!$ok) {
    http_response_code(401);
    exit;
}
$event = json_decode($body, true);
http_response_code(204);
if ($event['type'] === 'content.published') {
    error_log('published: ' . $event['data']['title'] . ' ' . $event['data']['url']);
}
```

With the library (`composer require standard-webhooks/standard-webhooks`, PHP 8 with
the `sodium` extension). It reads the headers by their lowercase names:

```php
$wh = new \StandardWebhooks\Webhook(getenv('WEBHOOK_SECRET')); // the whole "whsec_…"
// throws StandardWebhooks\Exception\WebhookVerificationException, else gives the parsed body
$event = $wh->verify($body, array_change_key_case(getallheaders(), CASE_LOWER));
```

### Trying it on your computer

The site won't send to `localhost` or a private network (see
[Addresses](../modules/builtin/webhooks.md#addresses)). For a receiver
on your machine while the site runs elsewhere, give the receiver a
public address with a tunnel (`cloudflared tunnel --url
http://localhost:3000`, `ngrok http 3000`) and use it as the webhook's
URL. A site on the same machine or network - a development site, n8n
in the next container - may call it directly once its config allows:
`OUTBOUND_ALLOW_PRIVATE_NETWORKS=true`.

## 3. Recipes

### A post in Telegram

[n8n](https://n8n.io/) - an automation service, in its cloud or on your
server - receives the webhook and posts the published content's title
and link to a Telegram channel. n8n lets the request in by a header of
the webhook's own (*Header Auth*); checking the signature instead is
below.

1. **A bot.** In Telegram, message [@BotFather](https://t.me/BotFather),
   send `/newbot` and keep the token it gives. Add the bot to the
   channel as an administrator allowed to post.
2. **A workflow** in n8n, of four nodes:
   - **Webhook**: *HTTP Method* `POST` (the node's default is `GET`),
     *Path* `kosatka`, *Respond* `Immediately`, *Authentication*
     `Header Auth` with a new credential: *Name* `X-Webhook-Token`,
     *Value* a long random string (`openssl rand -hex 32` makes one). A
     request without it is refused.
   - **Code** (JavaScript) - makes the message's text:

     ```js
     const event = $input.first().json.body;
     const html = (s) => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
     return [{ json: { ...event, text: `<b>${html(event.data.title)}</b>\n${html(event.data.url)}` } }];
     ```

   - **If**: `{{ $json.type }}` *is equal to* `content.published`.
   - **Telegram** on its *true* branch: *Resource* Message, *Operation*
     Send Message, the bot's token as its credential, *Chat ID* - the
     channel's `@name` (a private group's numeric ID, with its `-`),
     *Text* `{{ $json.text }}`; under *Additional Fields* *Parse Mode*
     HTML, and *Append n8n Attribution* off.
3. **Publish** the workflow and copy the Webhook node's **production**
   URL (`…/webhook/kosatka`; the test one, `…/webhook-test/kosatka`,
   works only while the editor listens for a test event).
4. **On the site**, a webhook with that URL, the *Published* event
   (*Content types*: the news, say) and, under *Headers*,
   `X-Webhook-Token` with the credential's value. **Send test**: n8n's
   *Executions* show the `ping`, stopped at the If node.

Publish a news item: it is in the channel a few seconds later. n8n in a
container next to the site's, called by its private address
(`http://n8n:5678/webhook/kosatka`), needs
`OUTBOUND_ALLOW_PRIVATE_NETWORKS=true` in the site's config.

#### Checking the signature instead

The header is a static key: whoever sees one request - in a proxy's
log, say - can send n8n others with it. The signature binds the body
and the time. To check it, the Webhook node takes *Authentication*
`None` and, under *Options*, *Raw Body* - the body as it came; the Code
node checks the signature before it makes the text (the webhook's
secret pasted into it):

```js
const crypto = require('crypto');
const secret = 'whsec_…'; // the webhook's secret
const headers = $input.first().json.headers;
const body = await this.helpers.getBinaryDataBuffer(0, 'data');

const key = Buffer.from(secret.replace(/^whsec_/, ''), 'base64');
const id = headers['webhook-id'];
const ts = headers['webhook-timestamp'];
const expected = crypto.createHmac('sha256', key).update(`${id}.${ts}.`).update(body).digest();
const signed = (headers['webhook-signature'] ?? '').split(' ').some((part) => {
  const [version, signature] = part.split(',');
  const given = Buffer.from(signature ?? '', 'base64');
  return version === 'v1' && given.length === expected.length && crypto.timingSafeEqual(given, expected);
});
if (!signed || Math.abs(Date.now() / 1000 - Number(ts)) > 5 * 60) {
  throw new Error('Not the site\'s request');
}

const event = JSON.parse(body.toString('utf8'));
const html = (s) => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
return [{ json: { ...event, text: `<b>${html(event.data.title)}</b>\n${html(event.data.url)}` } }];
```

n8n's cloud lets a Code node use `crypto`. On your own server allow it
first: `NODE_FUNCTION_ALLOW_BUILTIN=crypto` in n8n's environment (with
external task runners - in theirs). The webhook then needs no header.

### A static site rebuilt

A site built by a static site generator from the [content
API](./content-api.md) - on Netlify, Vercel or Cloudflare Pages - is
rebuilt by a *deploy hook*: a secret address that starts a build when
it gets a `POST`. Make one on the host and give it to a webhook as its
URL; no receiver of your own is needed.

| Host | Where the hook is made | Its address |
|---|---|---|
| Netlify | The project's *Project configuration → Developer settings → Continuous deployment → Build hooks* | `https://api.netlify.com/build_hooks/<id>` |
| Vercel | The project's *Settings → Git → Deploy Hooks* | `https://api.vercel.com/v1/integrations/deploy/<project>/<id>` |
| Cloudflare Pages | The project's settings, *Deploy hooks* | as the dashboard shows it |

On the site, a webhook with that address and the events that change
what the static site shows: *Published*, *Updated*, *Unpublished*,
*Deleted*, *Restored*; the content types it shows. **Send test** starts
a build - and shows that the host answers `2xx`.

- A deploy hook doesn't check the signature: its address is the secret.
  Keep it as you keep the webhook's.
- Netlify gives the build the request's body (`INCOMING_HOOK_BODY`): a
  build can read which content changed. `?trigger_title=Content+changed`
  on the address names the deploy.
- Vercel starts at most 60 deployments an hour for a project, from all
  its hooks. An editor saving a text over and over can spend that: leave
  *Updated* out, or rebuild on a schedule instead.

### A CDN's cache cleared

When the site lets a CDN keep its pages for guests (`PAGE_CACHE_MAX_AGE`,
see [Running in production](./production.md)), a changed page stays old
there until it expires. A webhook can clear it at once: on Cloudflare,
through n8n.

1. **A token.** In Cloudflare, *My Profile → API Tokens → Create Token*,
   with the zone permission *Cache Purge* for the site's zone. The
   zone's *Overview* shows its *Zone ID*.
2. **A workflow** in n8n: the **Webhook** node of [A post in
   Telegram](#a-post-in-telegram), with *Header Auth*, then:
   - **If**: `{{ $json.body.data.url }}` *is not empty* - public
     content changed, or a public page left the site; a draft has no
     address.
   - **HTTP Request** on its *true* branch: `POST`
     `https://api.cloudflare.com/client/v4/zones/<Zone ID>/purge_cache`,
     header `Authorization: Bearer <token>`, JSON body
     `{"files": ["{{ $json.body.data.url }}", "https://example.com/"]}` -
     the page and the home page, which lists it.
3. **On the site**, a webhook to the workflow's production URL with
   *Updated*, *Unpublished*, *Deleted*, and the header of *Header Auth*.

With the signature checked by a Code node instead (it returns the event
alone: `return [{ json: event }]`), the address is `{{ $json.data.url }}`.
One request clears up to 100 addresses; list there the pages that show
the content too - its section's page, a feed.

## When it doesn't work

The webhook's **Deliveries** show each attempt: the answer's code and
the first lines of its body, or the error when there was no answer.

| What you see | Why |
|---|---|
| *A webhook can't call the server itself or a private network* on saving | The address is `localhost` or a private network's. Allow it in the config (`OUTBOUND_ALLOW_PRIVATE_NETWORKS=true`) or use a public address |
| No answer, *the address is the server's own or a private network's* | The address's name resolves to a private network's address: the same |
| No answer, a timeout or *connection refused* | The receiver is down, or the site's server can't reach it (a firewall, DNS) |
| `301`, `302`, `307`, `308` | A redirect isn't followed: use the address it points to - `https://` instead of `http://`, with or without the trailing `/` |
| `401` from your receiver | The signature doesn't check out: another secret (a new one was made), the body parsed and written again before the check, the receiver's clock more than five minutes off |
| `404` from n8n | The workflow isn't published, or the webhook has its test address (`/webhook-test/`) |
| n8n refuses the request (*Header Auth*) | The webhook's header has another name or value than n8n's credential: type the value again in the webhook's **Headers** |
| *The URL names another host* on saving | The address's host changed: the headers' values are typed again |
| *pending*, tried again and again | The receiver answers, but not `2xx` in 10 seconds: answer first, then work |
| The webhook is *turned off: failing* | Every delivery failed for 3 days. Fix the receiver, **Send test**, then turn it on |
| Nothing in the deliveries after a change | The event or the content type isn't ticked, or the webhook is off; a draft is `content.created` / `content.updated` only, not `content.published` |
