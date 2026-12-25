import { randomUUID } from "node:crypto";
import { createServer, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { json } from "node:stream/consumers";

/**
 * Stands in for the APIs of the models that the examples use, so that a check calls none.
 * It plays one scenario, code-arrives-later: it waits for the mail of Harbor Books, again when nothing
 * came, and answers with the code. CHECK_INBOX names another inbox to wait in. Run it with a port, and
 * it prints its address.
 */

const { CHECK_INBOX = "agent@agents.test" } = process.env;

interface Step {
  /** The arguments of wait_for_message, or nothing when the agent is done. */
  wait?: Record<string, unknown>;
  text: string;
}

/** Decides what the model does after the results of the tools so far. */
function next(results: string[]): Step {
  const last = (results.at(-1) ?? "").replaceAll("\\", "");
  const code = last.match(/"codes":\s*\[\s*"(\w+)"/)?.[1];
  if (code) return { text: `Harbor Books sent it.\n\ncode: ${code}` };
  if (results.length > 5) return { text: `No code: ${last.slice(0, 300)}` };
  const cursor = last.match(/"cursor":\s*"([^"]+)"/)?.[1];
  return {
    wait: { inbox: CHECK_INBOX, from: "harborbooks", timeout_seconds: 20, ...(cursor ? { after: cursor } : {}) },
    text: "",
  };
}

// biome-ignore lint/suspicious/noExplicitAny: the bodies of three APIs
type Part = Record<string, any>;
const TOOL = /wait_for_message$/;

function send(response: ServerResponse, body: unknown) {
  response.setHeader("Content-Type", "application/json");
  response.end(JSON.stringify(body));
}

/** Anthropic: POST /v1/messages, whole or as a stream. */
function messages(body: Part, response: ServerResponse) {
  const tool = (body.tools ?? []).map((t: Part) => t.name).find((name: string) => TOOL.test(name));
  const parts: Part[] = body.messages.flatMap((m: Part) => (Array.isArray(m.content) ? m.content : []));
  const step = tool
    ? next(parts.filter((p) => p.type === "tool_result").map((p) => JSON.stringify(p.content)))
    : { text: "ok" };
  const block = step.wait
    ? { type: "tool_use", id: `toolu_${randomUUID()}`, name: tool, input: step.wait }
    : { type: "text", text: step.text };
  const message = {
    id: `msg_${randomUUID()}`,
    type: "message",
    role: "assistant",
    model: body.model,
    content: [block],
    stop_reason: step.wait ? "tool_use" : "end_turn",
    stop_sequence: null,
    usage: { input_tokens: 1, output_tokens: 1 },
  };
  if (!body.stream) return send(response, message);
  response.setHeader("Content-Type", "text/event-stream");
  const event = (type: string, data: Part) =>
    response.write(`event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`);
  event("message_start", { message: { ...message, content: [], stop_reason: null } });
  event("content_block_start", {
    index: 0,
    content_block: step.wait ? { ...block, input: {} } : { type: "text", text: "" },
  });
  event("content_block_delta", {
    index: 0,
    delta: step.wait
      ? { type: "input_json_delta", partial_json: JSON.stringify(step.wait) }
      : { type: "text_delta", text: step.text },
  });
  event("content_block_stop", { index: 0 });
  event("message_delta", {
    delta: { stop_reason: message.stop_reason, stop_sequence: null },
    usage: { output_tokens: 1 },
  });
  event("message_stop", {});
  response.end();
}

/** OpenAI: POST /v1/responses. */
function responses(body: Part, response: ServerResponse) {
  const tool = (body.tools ?? []).map((t: Part) => t.name).find((name: string) => TOOL.test(name));
  const items: Part[] = Array.isArray(body.input) ? body.input : [];
  const step = next(items.filter((i) => i.type === "function_call_output").map((i) => JSON.stringify(i.output)));
  send(response, {
    id: `resp_${randomUUID()}`,
    object: "response",
    created_at: 1,
    status: "completed",
    model: body.model ?? "stand-in",
    output: [
      step.wait
        ? {
            type: "function_call",
            id: `fc_${randomUUID()}`,
            call_id: `call_${randomUUID()}`,
            name: tool,
            arguments: JSON.stringify(step.wait),
            status: "completed",
          }
        : {
            type: "message",
            id: `msg_${randomUUID()}`,
            role: "assistant",
            status: "completed",
            content: [{ type: "output_text", text: step.text, annotations: [] }],
          },
    ],
    parallel_tool_calls: true,
    tool_choice: "auto",
    tools: [],
    usage: {
      input_tokens: 1,
      output_tokens: 1,
      total_tokens: 2,
      input_tokens_details: { cached_tokens: 0 },
      output_tokens_details: { reasoning_tokens: 0 },
    },
  });
}

/** Gemini: POST /v1beta/models/{model}:generateContent. */
function generate(body: Part, response: ServerResponse) {
  const tools: Part[] = (body.tools ?? []).flatMap((t: Part) => t.functionDeclarations ?? []);
  const tool = tools.map((t) => t.name).find((name: string) => TOOL.test(name));
  const parts: Part[] = body.contents.flatMap((c: Part) => c.parts ?? []);
  const step = next(parts.filter((p) => p.functionResponse).map((p) => JSON.stringify(p.functionResponse.response)));
  send(response, {
    candidates: [
      {
        index: 0,
        finishReason: "STOP",
        content: {
          role: "model",
          parts: [step.wait ? { functionCall: { name: tool, args: step.wait } } : { text: step.text }],
        },
      },
    ],
    usageMetadata: { promptTokenCount: 1, candidatesTokenCount: 1, totalTokenCount: 2 },
  });
}

const server = createServer(async (request, response) => {
  const path = new URL(request.url ?? "/", "http://localhost").pathname;
  if (request.method !== "POST") return void response.writeHead(404).end();
  const body = (await json(request)) as Part;
  if (path.endsWith("/messages")) return messages(body, response);
  if (path.endsWith("/responses")) return responses(body, response);
  if (path.endsWith(":generateContent")) return generate(body, response);
  response.writeHead(404).end();
});
server.listen(Number(process.argv[2] ?? 0), "127.0.0.1", () =>
  console.log(`http://127.0.0.1:${(server.address() as AddressInfo).port}`),
);
