# Contributing

## Scope

Inbox gives agents email inboxes on one server. IMAP, newsletters and spam
scoring are out of scope; open an issue first if you are unsure.

## Development

Requirements: [mise](https://mise.jdx.dev/), which installs the versions in
`mise.toml`, and [just](https://github.com/casey/just). Docker only for the
image.

```
mise install     # Go, Node, pnpm, uv and the linters
just setup       # dependencies
just dev         # the instance and the console at http://localhost:5174
just demo        # an instance full of sample mail (samples/README.md)
just site        # the page of the project at http://localhost:5175
just check       # lint and tests of Go, the console, the site and the workflows
just check-ci    # what CI runs: check, scenarios, the build, generated files, govulncheck
just scenarios   # the agent scenarios, with scripted agents
just compatibility  # against the last release: its API, tools, settings and data
just gen         # openapi.json and the types of the console and the clients, after an API change
just clients-check  # the clients and the examples, against an instance on this machine
just image       # the container image; just image-check runs it
```

`just dev` keeps its data in `data/` and reloads the console; restart it
after a change in Go. Coding agents should read [AGENTS.md](../AGENTS.md).

`just check` needs no network: DNS comes from `inboxtest.Zone`, and the SMTP and
HTTP servers they use listen on the loopback address.

## Pull requests

- One change per pull request, with a test that fails without it.
- A title in [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/)
  form, such as `fix: keep held mail out of threads`. CI checks it with
  `just title-check`.
- The docs updated in the same pull request.
- Up to date with `main` before the merge: CI runs on the pull request and not
  again on `main`.

## Releases

[release-please](https://github.com/googleapis/release-please) keeps a
release pull request open with the next version and its changelog, computed
from the titles on `main`: `feat` raises the minor version, `fix` and `perf`
the patch version, and before 1.0 a breaking change (`!` after the type)
raises the minor version. Merging it tags the version, runs
`just check-ci`, and publishes the archives, the packages of the clients, the image
`ghcr.io/afluem/inbox`, their attestations and the GitHub release.

It also writes the version into the files that `release-please-config.json`
names. Between `x-release-please` marks it replaces the first thing on each line that looks
like a version, also a part of an IP address: keep one on a line.

The workflow uses the token GitHub gives it and needs no secrets. GitHub does
not start CI by itself on a pull request opened with that token, so
`just check-ci` runs on the tag before anything is published.
