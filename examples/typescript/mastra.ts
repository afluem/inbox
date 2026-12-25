import { anthropic } from "@ai-sdk/anthropic";
import { Agent } from "@mastra/core/agent";
import { MCPClient } from "@mastra/mcp";
import { INSTRUCTIONS, LONGEST_CALL, server, signIn, task } from "./connect.ts";

const mcp = new MCPClient({
  servers: { inbox: { url: server, authProvider: await signIn(), timeout: LONGEST_CALL * 1000 } },
});
try {
  const agent = new Agent({
    id: "inbox-agent",
    name: "Inbox agent",
    instructions: INSTRUCTIONS,
    model: anthropic("claude-opus-5-6"),
    tools: await mcp.listTools(),
  });
  const { text } = await agent.generate(await task(), { maxSteps: 20 });
  console.log(text);
} finally {
  await mcp.disconnect();
}
