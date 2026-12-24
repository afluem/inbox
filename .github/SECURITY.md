# Security policy

## Reporting a vulnerability

Report vulnerabilities privately through GitHub: open the repository's
**Security** tab and choose **Report a vulnerability**. Do not open a public
issue.

Include the version (`inbox version`), what an attacker needs to have, the
steps and the effect. A test on `internal/inbox/inboxtest` helps the most.

This is a volunteer project with no guaranteed response time. Reports are
handled as soon as a maintainer can, and fixes are released before details
are published.

## Supported versions

Only the latest release receives fixes.

## Scope

[docs/security.md](../docs/security.md) says who is trusted with what. In
scope:

- a message that leaves without the approval the rule of its inbox asks for;
- held mail, or mail of an inbox outside its scope, that an API key or an
  agent can read by any route;
- a message shown as verified that its sender's domain did not send;
- script, or a request to a remote address, from a message opened in the
  console;
- a webhook that reaches a private address;
- access without a valid session, key, token or link, or beyond the
  [role](../docs/people.md) of a person;
- memory, disk or CPU exhausted by someone without access, beyond the
  documented limits.

Out of scope: an agent that follows instructions of a message with its other
tools, and anything that needs access to the server or its data directory.
