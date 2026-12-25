import { Agent, MCPServerStreamableHttp, run } from "@openai/agents";
import { INSTRUCTIONS, LONGEST_CALL, server, signIn, task } from "./connect.ts";

const inbox = new MCPServerStreamableHttp({
  name: "inbox",
  url: server.href,
  authProvider: await signIn(),
  clientSessionTimeoutSeconds: 30,
  timeout: LONGEST_CALL * 1000,
});
await inbox.connect();
try {
  const agent = new Agent({ name: "Inbox agent", instructions: INSTRUCTIONS, mcpServers: [inbox] });
  const { finalOutput } = await run(agent, await task());
  console.log(finalOutput);
} finally {
  await inbox.close();
}
