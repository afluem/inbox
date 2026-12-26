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
  /** A step says what to do in its title; `help` is what only some people need to know, for who asks. */
  steps: { title: string; help?: string; code?: { file?: string; code: string } }[];
}

const REACHABLE = "so the URL must be reachable from the internet.";

/**
 * How each client connects to the MCP server and logs in over OAuth; nobody pastes a key.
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
        { title: "Run /mcp, pick inbox and choose Authenticate" },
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
        { title: "Log in", code: { code: "codex mcp login inbox" } },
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
        { title: "Log in to this instance in the browser" },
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
        { title: "Run /mcp auth inbox" },
      ],
    },
    {
      id: "vscode",
      label: "VS Code",
      steps: [
        {
          title: "Add the server",
          help: "MCP: Add Server in the Command Palette writes this file for you: choose HTTP and enter the address.",
          code: {
            file: ".vscode/mcp.json",
            code: JSON.stringify({ servers: { inbox: { type: "http", url } } }, null, 2),
          },
        },
        { title: "Log in when the browser window opens" },
      ],
    },
    {
      id: "chatgpt",
      label: "ChatGPT",
      steps: [
        {
          title: "Add a custom MCP server in Plugins, under the plus button",
          help: `ChatGPT connects from OpenAI's servers, ${REACHABLE}`,
          code: { code: url },
        },
        { title: "Set the authentication to OAuth and select Create as a plugin" },
      ],
    },
    {
      id: "claude",
      label: "Claude",
      steps: [
        {
          title: "Add a custom connector in Settings > Connectors",
          help: `Claude connects from Anthropic's servers, ${REACHABLE}`,
          code: { code: url },
        },
        { title: "Choose Connect" },
      ],
    },
    {
      id: "other",
      label: "Other",
      steps: [
        {
          title: "Add the URL to the client",
          help: "Any client that speaks Streamable HTTP and OAuth with dynamic registration connects.",
          code: { code: url },
        },
        { title: "Log in to this instance in the browser" },
      ],
    },
  ];
}

/** What to ask a connected agent first, about an inbox that exists when there is one: a message to the person, which waits for their approval, comes first. */
export const prompts = (address?: string, email = "me") => [
  ...(address ? [] : ["Create an inbox called signups and tell me its address."]),
  `Write to ${email} from ${address ?? "signups"} and tell me whether it waits for approval.`,
  `Wait for the next message in ${address ?? "signups"} and give me the code in it.`,
];

/** The client a URL names, or the first for a name nobody knows; undefined without one. */
export const agentClientOf = (value: unknown): AgentClientId | undefined =>
  value === undefined ? undefined : (CLIENTS.find((id) => id === value) ?? "claude-code");

/** Where a client is connected; without one, the agents that are. */
export const agentsPath = (id?: AgentClientId) => (id ? `${AGENTS}?client=${id}` : AGENTS);
