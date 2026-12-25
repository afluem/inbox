import { anthropic } from "@ai-sdk/anthropic";
import { createMCPClient } from "@ai-sdk/mcp";
import { generateText, stepCountIs } from "ai";
import { INSTRUCTIONS, server, signIn, task } from "./connect.ts";

const inbox = await createMCPClient({
  transport: { type: "http", url: server.href, authProvider: await signIn() },
});
try {
  const { text } = await generateText({
    model: anthropic("claude-opus-5-6"),
    system: INSTRUCTIONS,
    prompt: await task(),
    tools: await inbox.tools(),
    stopWhen: stepCountIs(20),
  });
  console.log(text);
} finally {
  await inbox.close();
}
