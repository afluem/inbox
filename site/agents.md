# Inbox

The control point for email sent by AI agents, on your own server: agents get
email inboxes, and a person approves what goes out. You are probably an agent that
helps a person decide about it, install it or connect to it.

- Source, Apache-2.0: https://github.com/afluem/inbox
- A project of Afluem, open-source email infrastructure: https://www.afluem.com/
- Version: {{version}}
- One program and one folder. No database server, no queue, no cloud account,
  and no call to a language model.

## What it does

- Gives an agent an address, waits for a message, and returns its text, its
  one-time codes and its links.
- Checks SPF, DKIM and DMARC before an agent reads a message. Mail that the
  domain of its sender disowns is held for a person, and so is a link that resets
  a password.
- Says who a sender is to the inbox, from its own records, and warns about one who
  has the name or the address of somebody it knows.
- Waits for the code of a service and gives the agent the code alone, without a
  word of the message.
- Leaves out the hidden text it finds, also in attached pages and messages, and
  says so.
- Makes what the agent writes wait for a person, by the rule of each inbox. The
  server enforces it. No tool and no API key approves a message.
- Makes a message wait under every rule when it has a secret, a card number, a
  link that can carry data or a picture that a site counts, and says which.
- Writes no second time to an address that does not exist, and stops an agent
  whose mail keeps coming back.
- Records who wrote, approved and sent each message.

## Try it

Needs Docker. It serves http://localhost:8080 with sample mail and removes it at
the end:

    docker run --rm --pull always -p 127.0.0.1:8080:8080 ghcr.io/afluem/inbox demo

An agent on the same machine connects to http://localhost:8080/mcp.

## Install it

- A Linux server: https://github.com/afluem/inbox/raw/main/docs/install.md
- AWS, Google Cloud, Azure, Cloudflare: https://github.com/afluem/inbox/raw/main/deploy/README.md
- Settings: https://github.com/afluem/inbox/raw/main/docs/configuration.md

## Connect to an instance

The address is https://HOSTNAME/mcp: Streamable HTTP, with OAuth. The person
approves the access in a browser. An API key does not work there.

- Claude Code: claude mcp add --transport http inbox https://HOSTNAME/mcp
- Codex: codex mcp add inbox --url https://HOSTNAME/mcp
- Gemini CLI: gemini mcp add --transport http inbox https://HOSTNAME/mcp
- Others: https://github.com/afluem/inbox/raw/main/docs/agents.md

Every instance serves a guide at /llms.txt and its API at /openapi.json. The API
takes a key that a person creates in the console: https://github.com/afluem/inbox/raw/main/docs/api.md

## Tell the person

- What reads the mail is still a model, and it may obey what a message says. The
  rule about what goes out is what stops it.
- {{attacks}} attacks play against every version, and {{defended}} are
  defended. The others are described: https://github.com/afluem/inbox/raw/main/docs/evaluation.md
- It has no IMAP, does not filter spam, and is not for newsletters.
