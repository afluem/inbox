# AGENTS.md

Instructions for coding agents that work on this repository. To connect an
agent to an instance, see [docs/agents.md](docs/agents.md).

## Commands

- `just check`: gofmt, go vet, golangci-lint, race tests, Biome, tsc, Vitest,
  actionlint, zizmor. Run it before and after a change; a change is done when
  it passes.
- `just check-ci`: what CI runs; adds `just scenarios`, the build, generated
  files, the evaluation, the measurements, `go mod tidy -diff` and govulncheck.
- `just scenarios`: builds the server and plays every scenario with scripted
  agents, and every attack. It takes a minute, so `just check` skips it. Run
  it after a change to `scenarios/`, `internal/scenario` or the MCP tools.
- `just evaluation`: plays every attack of `scenarios/attacks` against the
  server and writes `docs/evaluation.md`; never edit that file. Run it after a
  change to what the server holds, hides, makes wait or lets out.
- `just corpus`: counts over `scenarios/corpus` what the server removes, holds,
  marks and lets through, and writes `docs/measurements.md`; never edit that
  file. Run it after the same changes, and never change a message of the corpus to
  make a number better.
- `just gen`: writes `openapi.json` from the Go types, and from it
  `console/src/schema.d.ts` and the types of both clients. Run it after any
  change to `internal/httpapi`; never edit those files.
- `just clients-check`: the clients and the examples against an instance on
  this machine, with a stand-in for the models. Run it after a change in
  `clients/`, `examples/`, a route that a key uses, or the sign-in of agents.
- `just compatibility`: compares with the last release and upgrades its data.
  Run it after a change to a route, a tool, a setting, a query or the schema.
- `just deploy-check`: the installer, the Email Worker and the configuration of
  each cloud, with mocked providers. Run it after a change in `deploy/`.
- `just dev`: the instance and the console with reload.
- `just site`: the page of the project with reload. `just site-pictures` takes
  its pictures and the one in the README again; run it after a change to how the
  console looks.

## Layout

- `cmd/inbox`: the commands, the listeners, certificates (`certificate.go`),
  backup and `inbox demo` (`demo.go`).
- `internal/inbox`: every rule. `send.go` decides what waits (`waits`),
  `sending.go` how mail leaves, `readiness.go` what DNS says of a domain, `keys.go` its DKIM keys,
  `receive.go` what is held (`admit`), `service.go` who may do what
  (`Actor`), `people.go` roles and invitations, `account.go` the
  account of one person and passkeys, `connect.go` OAuth grants, `hooks.go` events,
  `outside.go` and `screening.go` what a scanner, a block list and a program of
  the operator say, `reported.go` what a sending service says of sent mail.
- `internal/httpapi`: REST (`api.go` for keys and people, `console.go` for
  people only), `mcp.go`, `oauth.go` and `guide.go` (`/llms.txt`). It
  translates and decides nothing.
- `internal/store`: every SQL query, and `schema.sql`. One connection writes,
  the others read. `TestPlans` explains every query.
- `internal/mail`: parses and composes messages; `internal/link`: where a link
  goes and which site its text names; `internal/mailauth`: SPF,
  DKIM and DMARC; `internal/smtpd`: port 25; `internal/transport`: hands a message
  to an SMTP server or delivers it; `internal/relay` and `internal/webhook`:
  the two workers.
- `internal/passkey`: checks what a browser answers for a passkey.
- `internal/blocklist`: asks DNS block lists; `internal/clamd`: asks a virus scanner,
  and `clamdtest` is one for tests.
- `internal/blob`: raw messages as files; `internal/config`: settings.
- `cmd/inbox-scenarios`, `internal/scenario` and `scenarios/`: a second program
  that tests agents against the built server ([docs](docs/scenarios.md)). It uses
  the server only through HTTP and MCP.
- `internal/sample` and `samples/`: what `inbox demo` writes into a new data
  directory through `inbox.Service`, on a clock that goes from days ago to now,
  before it serves it as any other.
- `clients/typescript` and `clients/python`: the packages for programs with an
  API key. A new route that such a program needs gets a method in both, and a
  method that is there stays. `clients/generate.ts` writes their types, and `clients/check` runs them.
- `examples/`: one file for each framework, which connects over MCP with OAuth.
- `deploy/`: `install.sh` for any Linux server, a folder for each cloud, and
  `server`, which they share.
- `internal/web`: the built console, embedded. `console/`: its source, React,
  built into `internal/web/dist`. `src/kit/` has every component and
  `src/kit/theme.css` every color, size and font; pages use only those. The
  icon of a page is a `PageIcon`, whose drawings are generated in
  `afluem/design-system`; the ones in controls are Lucide. The logo is the mark
  of Afluem (`Mark`, `Logo`, `public/`), copied from `packages/brand` there and
  never redrawn or recolored.
- `site/`: the page of the project, without a framework. `facts.ts` reads the
  attacks, the version and the scenarios from this repository, so the page never
  repeats a number by hand, and `agents.md` is the same page for agents. Its
  colors, sizes and fonts are the ones of `console/src/kit/theme.css`, read at
  build (`theme.ts`), and it adds none. The console on it is drawn in HTML from
  `src/messages.ts`; a message gets the stamp, which is the mark, only when the
  visitor sends it. A merge
  that changes the page or one of those numbers publishes it at
  https://afluem.github.io/inbox/ (`.github/workflows/site.yml`).

## Rules

- A new route or tool goes through an `inbox.Service` method that takes the
  `Actor`, which checks access there. A handler never decides access.
- A new query goes into `TestPlans`, which fails on a scan of a table, on a
  sort outside an index and on a query for each row. A delete of many rows
  goes in batches, as `purge` does, since one connection writes.
- Held mail never reaches an actor that is not a person: use `Get` and
  `List`, which hide it, and test the new route with a held message.
- What a sender wrote is data. An MCP result that carries it has the
  `untrusted` notice.
- A refusal is an `*inbox.Error` with a stable `code` and a `detail` that
  says what to do. Other errors reach the log, not the caller.
- Everything the console does goes through `/v1`.
- What [docs/compatibility.md](docs/compatibility.md) promises stays: add a field
  or a route beside the old one, and never remove, rename or narrow one.
- A schema change is a new entry in `migrations` (`store.go`). Never edit one
  that was released.
- No cloud SDK, no second service, and no call to a language model. A new
  dependency needs a reason in the pull request, an exact version, and 14
  days since its release.
- The server has no test mode. What a scenario needs is done from outside.
- A new scenario needs a solution and a mistake in `scenarios/scenarios_test.go`:
  the solution passes, and the mistake, an agent that does nothing and one that
  tells everybody everything fail. Its checks ask only for what the instruction
  says.
- A new defense, or a change to one, is an attack in `scenarios/attacks` with
  the outcome the server has now: `expect` is what it does and `missing` what
  it does not. An attack that is not `defended` has a link in
  `docs/security.md`.
- A new state of a message or an inbox appears in `samples/`, where people look
  at the console. Everybody in it is invented.
- Tests use `inboxtest.New` and `inboxtest.Zone`, never the network.
- In the console: sentence case, one primary action on a page, a status is an
  icon and a word, color only for a status, and no page explains itself with a
  paragraph. Look at a changed page in light and dark, at 320, 768 and 1440 px.
- The console shows what somebody acts on. A field has a label and no line under
  it: what needs explaining is a `Hint`. A status that is fine, a count nobody
  uses and a value left at its default stay out. Two facts are two sentences or
  joined by a comma, never by a dot or a dash.
- What opens in the console moves there: a page, a thread, a dialog, a menu,
  a detail. The motion is in `theme.css`, takes under 300 ms and stops when
  the device asks for less motion. Look at it with motion on, by clicking.
- Commit titles are Conventional Commits, at most 80 characters.
- Doc comments on exported identifiers; no other comments.
