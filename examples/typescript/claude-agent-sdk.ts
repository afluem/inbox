import { query } from "@anthropic-ai/claude-agent-sdk";
import { accessToken, LONGEST_CALL, server, task } from "./connect.ts";

const token = await accessToken();
const run = query({
  prompt: await task(),
  options: {
    model: "claude-opus-5-6",
    mcpServers: {
      inbox: {
        type: "http",
        url: server.href,
        headers: token ? { Authorization: `Bearer ${token}` } : {},
        timeout: LONGEST_CALL * 1000,
        alwaysLoad: true,
      },
    },
    tools: [],
    allowedTools: ["mcp__inbox"],
    settingSources: [],
  },
});
for await (const message of run) {
  if (message.type !== "result") continue;
  if (message.subtype !== "success" || message.is_error) throw new Error(`the agent stopped: ${message.subtype}`);
  console.log(message.result);
}
