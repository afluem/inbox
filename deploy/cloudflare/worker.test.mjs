import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import worker from "./worker.js";

const env = { INBOX_URL: "https://inbox.example.com", INBOX_INGEST_KEY: "key" };
const real = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = real;
});

function message() {
  const rejected = [];
  return {
    from: "ana@example.org",
    to: "support@example.com",
    raw: new Response("Subject: Hi\r\n\r\nHello").body,
    setReject: (reason) => rejected.push(reason),
    rejected,
  };
}

test("hands the message in as it came, with its envelope", async () => {
  let call;
  globalThis.fetch = async (url, init) => {
    call = { url, ...init };
    return new Response("{}", { status: 201 });
  };
  const m = message();
  await worker.email(m, env);
  assert.equal(call.url, "https://inbox.example.com/v1/ingest");
  assert.equal(call.headers.Authorization, "Bearer key");
  assert.equal(call.headers["Envelope-From"], "ana@example.org");
  assert.equal(call.headers["Envelope-To"], "support@example.com");
  assert.equal(new TextDecoder().decode(call.body), "Subject: Hi\r\n\r\nHello");
  assert.deepEqual(m.rejected, []);
});

test("refuses for good what the instance will never take", async () => {
  for (const status of [404, 413, 422]) {
    globalThis.fetch = async () => new Response("{}", { status });
    const m = message();
    await worker.email(m, env);
    assert.equal(m.rejected.length, 1);
  }
});

test("lets the sender try again when the instance is away", async () => {
  for (const status of [401, 429, 502, 530]) {
    globalThis.fetch = async () => new Response("", { status });
    const m = message();
    await assert.rejects(worker.email(m, env));
    assert.deepEqual(m.rejected, []);
  }
});
