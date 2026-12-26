import { AGENTS } from "../paths.ts";

const CLIENTS = [
  "claude-code",
  "codex",
  "cursor",
  "gemini-cli",
  "vscode",
  "chatgpt",
  "claude",
  "other",
] as const;

export type AgentClientId = (typeof CLIENTS)[number];

export interface Guide {
  id: AgentClientId;
  label: string;
  steps: { title: string; detail?: string; code?: { file?: string; code: string } }[];
}

const SIGN_IN = "Sign in to this instance in the browser and choose what the agent may do.";

/**
 * How each client connects to the MCP server and signs in over OAuth; nobody pastes a key.
 * Clients on the person's machine come first, since they also reach an instance on localhost.
 */
export function guides(url: string): Guide[] {
  return [
    {
      id: "claude-code",
      label: "Claude Code",
      steps: [
        {
          title: "Add the server",
          code: { code: `claude mcp add --transport http inbox ${url}` },
        },
        { title: "Sign in", detail: `Run /mcp, pick inbox and choose Authenticate. ${SIGN_IN}` },
      ],
    },
    {
      id: "codex",
      label: "Codex",
      steps: [
        {
          title: "Add the server",
          code: { code: `codex mcp add inbox --url ${url}` },
        },
        {
          title: "Sign in",
          detail: SIGN_IN,
          code: { code: "codex mcp login inbox" },
        },
      ],
    },
    {
      id: "cursor",
      label: "Cursor",
      steps: [
        {
          title: "Add the server",
          code: {
            file: "~/.cursor/mcp.json",
            code: JSON.stringify({ mcpServers: { inbox: { url } } }, null, 2),
          },
        },
        { title: "Sign in", detail: `In Cursor Settings > MCP, connect inbox. ${SIGN_IN}` },
      ],
    },
    {
      id: "gemini-cli",
      label: "Gemini CLI",
      steps: [
        {
          title: "Add the server",
          code: { code: `gemini mcp add --transport http inbox ${url}` },
        },
        { title: "Sign in", detail: `Run /mcp auth inbox. ${SIGN_IN}` },
      ],
    },
    {
      id: "vscode",
      label: "VS Code",
      steps: [
        {
          title: "Add the server",
          code: {
            file: ".vscode/mcp.json",
            code: JSON.stringify({ servers: { inbox: { type: "http", url } } }, null, 2),
          },
        },
        { title: "Sign in", detail: `Choose Start above inbox in mcp.json. ${SIGN_IN}` },
      ],
    },
    {
      id: "chatgpt",
      label: "ChatGPT",
      steps: [
        {
          title: "Add a custom MCP server",
          detail:
            "In Plugins, under the plus button. ChatGPT connects from OpenAI's servers, so the URL must be reachable from the internet.",
          code: { code: url },
        },
        {
          title: "Sign in",
          detail: `Set the authentication to OAuth and select Create as a plugin. ${SIGN_IN}`,
        },
      ],
    },
    {
      id: "claude",
      label: "Claude",
      steps: [
        {
          title: "Add a custom connector",
          detail:
            "In Settings > Connectors. Claude connects from Anthropic's servers, so the URL must be reachable from the internet.",
          code: { code: url },
        },
        { title: "Sign in", detail: `Choose Connect. ${SIGN_IN}` },
      ],
    },
    {
      id: "other",
      label: "Other",
      steps: [
        {
          title: "Add the URL",
          detail: "To any client that speaks Streamable HTTP and OAuth with dynamic registration.",
          code: { code: url },
        },
        { title: "Sign in", detail: SIGN_IN },
      ],
    },
  ];
}

/** What to ask a connected agent first, about an inbox that exists when there is one. */
export const prompts = (address?: string) => [
  ...(address ? [] : ["Create an inbox called signups and tell me its address."]),
  `Wait for the next message in ${address ?? "signups"} and give me the code in it.`,
  `Answer the last message in ${address ?? "signups"} and tell me whether it waits for approval.`,
];

/** The client a URL names, or the first for a name nobody knows; undefined without one. */
export const agentClientOf = (value: unknown): AgentClientId | undefined =>
  value === undefined ? undefined : (CLIENTS.find((id) => id === value) ?? "claude-code");

/** Where a client is connected; without one, the agents that are. */
export const agentsPath = (id?: AgentClientId) => (id ? `${AGENTS}?client=${id}` : AGENTS);
