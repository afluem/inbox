# Compatibility

From version 0.8.0 on, a new version keeps what the one before had working.
CI compares every change with the last release, and stops one that takes
something away.

## What stays

| Part | The promise |
| --- | --- |
| API, `/v1` | No route, parameter or field goes away, changes its type or becomes required. The `operationId` of each route stays, so a generated client keeps its names |
| Errors | The `code` of a refusal keeps its meaning |
| [Webhooks](api.md#webhooks) | The events, the fields of their bodies and the signature stay |
| [Tools](agents.md) | The address `/mcp`, the name of each tool and what it takes stay |
| [Clients](api.md) | A client works with an instance of its own version and with every later one |
| Access | Keys, connected agents, webhook secrets, passkeys and sessions go on working after an upgrade |
| [Settings](configuration.md) | The variables and the commands stay |
| [Metrics](operations.md#metrics) | The names and the labels stay |
| Data | A new version opens the data directory and the backups of every earlier one. To go back, [restore a backup](operations.md#backup) |

An API that cannot keep this would be `/v2`, beside `/v1`.

## What a client has to allow

These come in any version:

- new routes, tools, events and optional parameters;
- new fields in an answer, and new values in a field such as `status`,
  `code` or `kind`. Treat a value you do not know as one that needs a look;
- another order of the fields, and other words in `title`, `detail`,
  `reason`, the descriptions of the tools and the log;
- changes in the console;
- mail that is held, masked or waits for a person where it did not before,
  when an attack asks for it. The [evaluation](evaluation.md) says what each
  version does.

## When something has to go

It is marked `deprecated` in `/openapi.json` and named in the
[changelog](../CHANGELOG.md), with what to use in its place. It works for at
least six months more, and the version that removes it says so in its number:
the second number before 1.0, the first one after.

A hole in security can be closed at once. The changelog then starts with it.

Fixes go into the next version, not into earlier ones.

## How it is checked

`just compatibility` takes the last release from the repository and:

1. compares the two `openapi.json`, webhooks included, with
   [oasdiff](https://github.com/oasdiff/oasdiff);
2. looks for each setting of that release in this one;
3. runs that release, uses it as a person, a program and an agent do, puts this
   version on the same data, and reads everything again: each value is still
   there, the key, the agent and the webhook go on, the tools take what
   they took, and the same requests work.
