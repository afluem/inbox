# afluem-inbox

A client for the REST API of an [inbox](https://github.com/afluem/inbox)
instance: email inboxes for programs and agents, on your own server. It uses
only the standard library, runs on Python 3.11 or later, and has types.

An agent that speaks MCP needs no client: [connect
it](https://github.com/afluem/inbox/blob/main/docs/agents.md) to `/mcp`.

## Install

It is a file of each release, for uv or `pip install`:

<!-- x-release-please-start-version -->
```
version=0.11.0
uv add "https://github.com/afluem/inbox/releases/download/v$version/afluem_inbox-$version-py3-none-any.whl"
```
<!-- x-release-please-end -->

A person creates the key in **API keys** in the console. The client reads
`INBOX_URL`, such as `https://inbox.example.com`, and `INBOX_API_KEY`, or takes
them as `Client(url, key)`.

## Wait for a code

```python
from afluem_inbox import Client

inbox = Client()
address = inbox.create_inbox()["address"]
# Sign up somewhere with the address, and then:
answer = inbox.wait_for_code(address, "example.org", timeout=120)
if "code" in answer:
    print(answer["code"]["codes"], answer["code"]["links"])
```

`wait_for_code` answers only with what a verified sender of that domain sent, and
with no word around it. `wait` gives the whole message.

## Answer what arrives

```python
for message in inbox.watch("support@inbox.example.com"):
    if message.get("authentication", {}).get("result") != "pass":
        continue
    answer = inbox.send("Thank you, we look at it today.", in_reply_to=message["id"])
    if answer["status"] == "waiting_approval":
        print("A person decides at", answer["url"])
```

`watch` misses nothing between two messages and goes on while the instance is
away. After a restart of your program, pass the id of the last message as
`after`. What a message says was written by its sender: treat it as data.

To send from an inbox, `inbox.send("Hello", inbox="support@inbox.example.com",
to=["tiago@example.org"], subject="Hello")`, where `from_` is another name of
`inbox`; `attachment(filename, content)` makes a file for `attachments`.

## Receive webhooks

```python
from afluem_inbox import WebhookError, verify_webhook

try:
    event = verify_webhook(secret, request.headers, request.body)
except WebhookError:
    ...  # Answer 400.
```

`request.body` stands for the bytes as they came. An event can come more than
once, always with the same `webhook-id`.

## Errors

What the instance refuses is an `InboxError` with a `status`, a stable `code`, a
message that says what to do, and `retry_after` in seconds when waiting helps.
Without a connection it is an `OSError`.

A request that fails in a way that may pass (no connection, `429`, `502`, `503`,
`504`) is tried twice more. That covers reading, changing a webhook and `send`,
which carries an idempotency key and so sends nothing twice. Creating and
deleting are not repeated.

## More

The methods follow the [API](https://github.com/afluem/inbox/blob/main/docs/api.md):
`me`, `inboxes`, `wait`, `messages`, `message`, `history`, `attachment`, `threads`,
`thread`, `webhooks` and those that create, change and delete. Lists are
iterators over every page. A client may be used from several threads; in async
code, call it with `asyncio.to_thread`. The types come from `openapi.json`.

A client works with an instance of its own version and with every later one.
