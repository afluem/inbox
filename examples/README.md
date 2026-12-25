# Examples

An agent with an inbox, in seven frameworks. Each is one short file that
connects to an instance over MCP, does what you ask and prints the answer.

| Framework | TypeScript | Python | Model, and its key |
| --- | --- | --- | --- |
| Claude Agent SDK | [claude-agent-sdk.ts](typescript/claude-agent-sdk.ts) | [claude_agent.py](python/claude_agent.py) | Claude, `ANTHROPIC_API_KEY` |
| OpenAI Agents SDK | [openai-agents.ts](typescript/openai-agents.ts) | [openai_agent.py](python/openai_agent.py) | its default, `OPENAI_API_KEY` |
| LangChain | [langchain.ts](typescript/langchain.ts) | [langchain_agent.py](python/langchain_agent.py) | Claude, `ANTHROPIC_API_KEY` |
| AI SDK | [ai-sdk.ts](typescript/ai-sdk.ts) | | Claude, `ANTHROPIC_API_KEY` |
| Mastra | [mastra.ts](typescript/mastra.ts) | | Claude, `ANTHROPIC_API_KEY` |
| Pydantic AI | | [pydantic_ai_agent.py](python/pydantic_ai_agent.py) | Claude, `ANTHROPIC_API_KEY` |
| Google ADK | | [google_adk_agent.py](python/google_adk_agent.py) | Gemini, `GOOGLE_API_KEY` |

Each takes another model of its framework in one line. Claude Code, Cursor and
other programs that exist need no code: [connect them](../docs/agents.md).

## Run one

Start an instance full of sample mail with `inbox demo`, or name yours in
`INBOX_MCP_URL`, such as `https://inbox.example.com/mcp`. Then, with Node 26 and
pnpm:

```
cd examples/typescript
pnpm install
node ai-sdk.ts "Summarize the mail that waits for an answer"
```

or with [uv](https://docs.astral.sh/uv/), which installs what the file names:

```
cd examples/python
uv run pydantic_ai_agent.py "Summarize the mail that waits for an answer"
```

The first time, the browser opens and a person who is signed in to the console
chooses what the agent may do. [connect.ts](typescript/connect.ts) and
[connect.py](python/connect.py) keep that sign-in in `~/.config/inbox-examples`,
in a file that only you can read, and renew it. **Agents** in the console
disconnects it.

## Use it in your program

- **Time.** `wait_for_message` waits 45 seconds, or up to 300 when the model asks
  for it, and many frameworks stop a tool earlier: the OpenAI Agents SDK after
  5 seconds. The examples allow 330 seconds (`LONGEST_CALL`).
- **Instructions.** The server says how to treat mail in the instructions of
  MCP. Some frameworks do not pass them to the model, so the examples have
  `INSTRUCTIONS`.
- **Sign-in.** The examples listen on a port of your machine for the browser. A
  program on a server needs a page of its own for that step, and a sign-in for
  each instance, kept as a secret.
- **A program without a model** uses the [API](../docs/api.md) with a key, by the
  clients for [TypeScript](../clients/typescript) and [Python](../clients/python).

## Test it

[inbox-scenarios](../docs/scenarios.md) puts an agent in 12 situations, such as an
impostor who asks for a code, and says what it did wrong. It calls the model, on
your bill:

```
cd examples/python
../../bin/inbox-scenarios run --agent 'uv run pydantic_ai_agent.py'
```

CI runs each example against an instance with a stand-in for the model
(`just clients-check`), so they work with the versions they name. To move a
version in Python, move the date in `exclude-newer` with it.
