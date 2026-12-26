import assert from "node:assert/strict";
import { createHmac, randomUUID } from "node:crypto";
import { once } from "node:events";
import { createServer, type IncomingHttpHeaders, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { after, test } from "node:test";
import { Client, InboxError, verifyWebhook, WebhookError } from "../src/index.ts";

const inbox = new Client();
const open = process.env.CHECK_OPEN_INBOX ?? "";
const own = await inbox.createInbox({ name: "TypeScript client" });
after(() => inbox.deleteInbox(own.address));

interface Asked {
  url: string;
  headers: IncomingHttpHeaders;
  body: string;
}

/** Serves answers one after the other, the last one again and again. */
async function serve(...answers: ((response: ServerResponse) => void)[]) {
  const asked: Asked[] = [];
  const server = createServer(async (request, response) => {
    let body = "";
    for await (const part of request) body += part;
    asked.push({ url: request.url ?? "", headers: request.headers, body });
    answers[Math.min(asked.length, answers.length) - 1]?.(response);
    server.emit("asked");
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  after(() => server.close().closeAllConnections());
  return { asked, server, url: `http://127.0.0.1:${(server.address() as AddressInfo).port}` };
}

const accept = (body: unknown) => (response: ServerResponse) => void response.end(JSON.stringify(body));
const refuse =
  (status: number, headers = {}) =>
  (response: ServerResponse) =>
    void response.writeHead(status, headers).end(JSON.stringify({ code: "daily_limit", detail: "Wait a day." }));

test("a message goes from one inbox to another with its code and its file", async () => {
  const sent = await inbox.send({
    from: open,
    to: [own.address],
    subject: "Your code",
    text: "Your verification code is 482913.",
    attachments: [{ filename: "note.txt", content: btoa("hello"), content_type: "text/plain" }],
  });
  assert.ok(["queued", "sending", "sent"].includes(sent.status), sent.status);
  const filter = { from: open, subject: "code" };
  const { message, timed_out, cursor } = await inbox.wait(own.address, filter, { timeout: 30 });
  assert.equal(timed_out, false);
  assert.ok(message);
  assert.deepEqual(message.codes, ["482913"]);
  assert.equal(new TextDecoder().decode(await inbox.attachment(message.id, 0)), "hello");
  assert.equal((await inbox.history(message.id))[0]?.kind, "received");
  assert.equal((await inbox.message(sent.id, { wait: 30 })).status, "sent");
  assert.equal((await inbox.thread(message.thread_id)).data[0]?.id, message.id);
  const later = await inbox.wait(own.address, { after: cursor }, { timeout: 1 });
  assert.equal(later.timed_out, true);
  const service = open.split("@")[1] ?? "";
  const { code, ...asked } = await inbox.waitForCode(own.address, service, { timeout: 30 });
  assert.deepEqual(code?.codes, ["482913"]);
  assert.equal(code?.message_id, message.id);
  const none = await inbox.waitForCode(own.address, service, { after: asked.cursor, timeout: 1 });
  assert.equal(none.timed_out, true);
  assert.match(none.detail ?? "", /nothing with a code/);
});

test("watching gives each message once, and ends with its signal", async () => {
  const { address } = await inbox.createInbox();
  after(() => inbox.deleteInbox(address));
  const texts = ["one", "two", "three"];
  const stop = new AbortController();
  const came: string[] = [];
  const watching = (async () => {
    for await (const { text } of inbox.watch(address, {}, { signal: stop.signal })) {
      came.push(text.trim());
      if (came.length === texts.length) setTimeout(() => stop.abort(), 300);
    }
  })();
  for (const text of texts) {
    const { id } = await inbox.send({ from: open, to: [address], subject: text, text });
    await inbox.message(id, { wait: 30 });
  }
  await watching;
  assert.deepEqual(came, texts);
});

test("a message that needs approval waits, and a repeated one is the same", async () => {
  const message = { from: own.address, to: ["ana@example.com"], subject: "Hello", text: "Hi" };
  const idempotencyKey = randomUUID();
  const first = await inbox.send(message, { idempotencyKey });
  assert.equal(first.status, "waiting_approval");
  assert.match(first.url, /threads/);
  assert.equal((await inbox.send(message, { idempotencyKey })).id, first.id);
  const waiting: string[] = [];
  for await (const { id } of inbox.messages({ inbox: own.address, status: "waiting_approval" })) waiting.push(id);
  assert.deepEqual(waiting, [first.id]);
});

test("a list goes on past its first page", async () => {
  const pages = await serve(accept({ data: [{ id: "a" }], next_cursor: "n" }), accept({ data: [{ id: "b" }] }));
  const seen: string[] = [];
  for await (const { id } of new Client({ url: pages.url, key: "k" }).messages({ q: "x" })) seen.push(id);
  assert.deepEqual(seen, ["a", "b"]);
  assert.match(pages.asked[1]?.url ?? "", /q=x.*cursor=n/);
  const addresses: string[] = [];
  for await (const { address } of inbox.inboxes()) addresses.push(address);
  assert.ok(addresses.includes(own.address) && addresses.includes(open));
});

test("a refusal says what is wrong", async () => {
  await assert.rejects(inbox.message("msg_none"), (error) => {
    assert.ok(error instanceof InboxError);
    assert.equal(error.status, 404);
    assert.equal(error.code, "not_found");
    return true;
  });
  await assert.rejects(new Client({ key: "wrong" }).me(), { code: "unauthorized" });
  assert.throws(() => new Client({ url: "", key: "" }), TypeError);
});

test("what may pass is tried again, and what does not pass is not", async () => {
  const busy = await serve(refuse(503), refuse(429, { "Retry-After": "1" }), accept({ id: "m" }));
  assert.equal((await new Client({ url: busy.url, key: "k" }).send({ text: "x" })).id, "m");
  assert.equal(busy.asked.length, 3);
  const keys = busy.asked.map(({ headers }) => headers["idempotency-key"]);
  assert.ok(keys[0] && keys.every((key) => key === keys[0]));

  const full = await serve(refuse(429, { "Retry-After": "3600" }));
  await assert.rejects(new Client({ url: full.url, key: "k" }).send({ text: "x" }), {
    code: "daily_limit",
    retryAfter: 3600,
  });
  assert.equal(full.asked.length, 1);

  const down = await serve(refuse(503));
  await assert.rejects(new Client({ url: down.url, key: "k" }).createInbox(), { status: 503 });
  assert.equal(down.asked.length, 1);

  const elsewhere = await serve((response) => void response.writeHead(302, { Location: busy.url }).end());
  await assert.rejects(new Client({ url: elsewhere.url, key: "k", retries: 0 }).me());
  assert.equal(busy.asked.length, 3);
});

test("a watch goes on while the instance is away, and fails when it was never there", async () => {
  const message = (id: string) => accept({ timed_out: false, cursor: id, message: { id, text: "" } });
  const back = await serve(message("a"), refuse(503), refuse(502), refuse(503), message("b"));
  const came: string[] = [];
  for await (const { id } of new Client({ url: back.url, key: "k", retries: 0 }).watch("x")) {
    came.push(id);
    if (came.length === 2) break;
  }
  assert.deepEqual(came, ["a", "b"]);
  assert.match(back.asked[4]?.url ?? "", /after=a/);
  const nowhere = new Client({ url: "http://127.0.0.1:9", key: "k", retries: 0 });
  await assert.rejects(nowhere.watch("x").next());
});

test("a webhook of the instance is signed, and a changed request is refused", async () => {
  const hook = await serve(accept({}));
  const created = await inbox.createWebhook({
    url: `${hook.url}/hook`,
    events: ["message.received"],
    inboxes: [own.address],
  });
  after(() => inbox.deleteWebhook(created.id));
  assert.equal((await inbox.updateWebhook(created.id, { enabled: true })).status, "on");
  const came = once(hook.server, "asked");
  await inbox.testWebhook(created.id);
  await came;
  const [{ headers, body } = { headers: {}, body: "" }] = hook.asked;
  assert.equal((await verifyWebhook(created.secret, headers, body)).type, "webhook.test");
  await assert.rejects(verifyWebhook(created.secret, headers, `${body} `), WebhookError);
  const other = `whsec_${btoa("the secret of another webhook")}`;
  await assert.rejects(verifyWebhook(other, headers, body), WebhookError);
  await assert.rejects(verifyWebhook("whsec_", headers, body), TypeError);
});

test("one signature that holds is enough, and an old request is refused", async () => {
  const key = Buffer.from("a secret for this test alone");
  const secret = `whsec_${key.toString("base64")}`;
  const body = JSON.stringify({ type: "message.received", data: { text: "\u{e9}" } });
  const signed = (at: number) => {
    const signature = createHmac("sha256", key).update(`evt_1.${at}.${body}`).digest("base64");
    return {
      "webhook-id": "evt_1",
      "webhook-timestamp": String(at),
      "webhook-signature": `v1,AAAA v2,x v1,${signature}`,
    };
  };
  const now = Math.floor(Date.now() / 1000);
  const event = await verifyWebhook(secret, new Headers(signed(now)), Buffer.from(body));
  assert.equal(event.type, "message.received");
  await assert.rejects(verifyWebhook(secret, signed(now - 400), body), WebhookError);
  const unsigned = { ...signed(now), "webhook-signature": undefined };
  await assert.rejects(verifyWebhook(secret, unsigned, body), WebhookError);
});
