import { ChatAnthropic } from "@langchain/anthropic";
import { MultiServerMCPClient } from "@langchain/mcp-adapters";
import { createAgent } from "langchain";
import { INSTRUCTIONS, LONGEST_CALL, server, signIn, task } from "./connect.ts";

const mcp = new MultiServerMCPClient({
  mcpServers: {
    inbox: {
      transport: "http",
      url: server.href,
      authProvider: await signIn(),
      defaultToolTimeout: LONGEST_CALL * 1000,
    },
  },
});
try {
  const agent = createAgent({
    model: new ChatAnthropic({ model: "claude-opus-5-6" }),
    systemPrompt: INSTRUCTIONS,
    tools: await mcp.getTools(),
  });
  const { messages } = await agent.invoke({ messages: [{ role: "user", content: await task() }] });
  console.log(messages.at(-1)?.text);
} finally {
  await mcp.close();
}
