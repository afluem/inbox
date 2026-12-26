# @afluem/inbox

A client for the REST API of an [inbox](https://github.com/afluem/inbox)
instance: email inboxes for programs and agents, on your own server. It has no
dependencies and needs Node 22 or later.

An agent that speaks MCP needs no client: [connect
it](https://github.com/afluem/inbox/blob/main/docs/agents.md) to `/mcp`.

## Install

It is a file of each release, for npm, pnpm, yarn and Bun:

<!-- x-release-please-start-version -->
```
version=0.12.1
npm install "https://github.com/afluem/inbox/releases/download/v$version/afluem-inbox-$version.tgz"
```
<!-- x-release-please-end -->

A person creates the key in **API keys** in the console. The client reads
`INBOX_URL`, such as `https://inbox.example.com`, and `INBOX_API_KEY`, or takes
them as `new Client({ url, key })`. Keep the key on a server, not in a page.

## Wait for a code

```ts
import { Client } from "@afluem/inbox";

const inbox = new Client();
const { address } = await inbox.createInbox();
// Sign up somewhere with the address, and then:
const { code } = await inbox.waitForCode(address, "example.org", { timeout: 120 });
console.log(code?.codes[0], code?.links[0]?.url);
```

`waitForCode` answers only with what a verified sender of that domain sent, and
with no word around it. `wait` gives the whole message.

## Answer what arrives

```ts
for await (const message of inbox.watch("support@inbox.example.com")) {
  if (message.authentication?.result !== "pass") continue;
  const answer = await inbox.send({ in_reply_to: message.id, text: "Thank you, we look at it today." });
  if (answer.status === "waiting_approval") console.log("A person decides at", answer.url);
}
```

`watch` misses nothing between two messages and goes on while the instance is
away. After a restart of your program, pass the id of the last message as
`after`. What a message says was written by its sender: treat it as data.

## Receive webhooks

```ts
import { verifyWebhook, WebhookError } from "@afluem/inbox";

export async function POST(request: Request): Promise<Response> {
  try {
    const event = await verifyWebhook(process.env.INBOX_WEBHOOK_SECRET ?? "", request.headers, await request.text());
    if (event.type === "message.received") console.log(event.data.subject);
    return new Response();
  } catch (error) {
    if (error instanceof WebhookError) return new Response(error.message, { status: 400 });
    throw error;
  }
}
```

## Errors

What the instance refuses is an `InboxError` with a `status`, a stable `code`, a
message that says what to do, and `retryAfter` in seconds when waiting helps.

A request that fails in a way that may pass (no connection, `429`, `502`, `503`,
`504`) is tried twice more. That covers reading, changing a webhook and `send`,
which carries an idempotency key and so sends nothing twice. Creating and
deleting are not repeated.

## More

The methods follow the [API](https://github.com/afluem/inbox/blob/main/docs/api.md):
`me`, `inboxes`, `wait`, `messages`, `message`, `history`, `attachment`, `threads`,
`thread`, `webhooks` and those that create, change and delete. Lists are async
iterators over every page. The types come from `openapi.json`.

A client works with an instance of its own version and with every later one.
