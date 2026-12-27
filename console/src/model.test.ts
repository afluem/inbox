import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import type { Message } from "./api.ts";
import { ApiError, errorText } from "./api.ts";
import {
  checksOf,
  DECIDED,
  decidedOf,
  decisionOf,
  EVENT,
  evidenceOf,
  insideOf,
  lasted,
  marksOfLink,
  reasonOf,
  relationOf,
  STATUS,
  sameLine,
  senderStatus,
  size,
  stamp,
  warningsOf,
  warningWord,
  when,
} from "./format.ts";
import { MARK } from "./kit/drawings.ts";
import { guides } from "./pages/agents-model.ts";
import { parseRequest } from "./pages/consent.tsx";
import { snippets } from "./pages/keys.tsx";
import { draftOf, limitsOf, limitsText, NO_LIMITS, withLimits } from "./pages/limits.tsx";
import { PRESETS, regionOf, senderOf } from "./pages/sending-model.ts";
import { addressesOf, wrongAddresses } from "./pages/write.tsx";
import {
  inboxPath,
  placeOf,
  queueOf,
  rememberReturn,
  reviewPath,
  splitHref,
  takeReturn,
  threadPath,
} from "./paths.ts";

test("the console, its icon and the page of the project carry one mark", () => {
  const icon = readFileSync("public/icon.svg", "utf8");
  expect(icon).toContain(` d="${MARK.circle}"`);
  expect(readFileSync("../site/public/icon.svg", "utf8")).toBe(icon);
  expect(readFileSync("../site/src/afluem.svg", "utf8")).toContain(` d="${MARK.name}"`);
});

test("a list shows the hour today, the day this year and the date before it", () => {
  const now = new Date("2026-12-23T15:44:00Z");
  expect(when("2026-12-23T01:02:03Z", now, "UTC")).toBe("01:02");
  expect(when("2026-12-01T01:02:03Z", now, "UTC")).toBe("Dec 1");
  expect(when("2025-12-31T23:59:00Z", now, "UTC")).toBe("2025-12-31");
});

test("times are on the clock of the reader", () => {
  const now = new Date("2026-12-23T15:44:00Z");
  expect(stamp("2026-12-23T01:02:03Z", "America/Sao_Paulo")).toBe("2026-12-22 22:02");
  expect(when("2026-12-23T01:02:03Z", now, "America/Sao_Paulo")).toBe("Dec 22");
  expect(when("2026-12-23T14:02:03Z", now, "America/Sao_Paulo")).toBe("11:02");
});

test("how long a test took", () => {
  expect(lasted("2026-12-23T15:44:00.000Z", "2026-12-23T15:44:00.200Z")).toBe("1 s");
  expect(lasted("2026-12-23T15:44:00Z", "2026-12-23T15:47:10Z")).toBe("3 min");
});

test("every service names its server and where its credential is made", () => {
  for (const preset of PRESETS) {
    const region = regionOf(preset, undefined);
    expect(preset.host(region)).toMatch(/^[a-z0-9.-]+\.[a-z]+$/);
    expect(preset.create.href(region)).toMatch(/^https:\/\//);
    expect(regionOf(preset, preset.host(region))).toBe(region);
    expect(senderOf({ mode: "relay", host: preset.host(region) })).toBe(preset.label);
  }
  expect(senderOf({ mode: "relay", service: "smtp", host: "mail.example.com" })).toBe(
    "mail.example.com",
  );
});

test("sizes", () => {
  expect([0, 1023, 1024, 5 * 1024 * 1024].map(size)).toEqual(["0 B", "1023 B", "1 KB", "5.0 MB"]);
});

test("errors read as sentences", () => {
  expect(errorText(new ApiError(409, "x", "the address is taken"))).toBe("The address is taken.");
  expect(errorText(new ApiError(422, "x", "test@localhost is not an inbox"))).toBe(
    "test@localhost is not an inbox.",
  );
  expect(errorText(new TypeError("fetch failed"))).toBe("The instance did not answer.");
});

test("a link survives the router: an address, a query and an anchor", () => {
  expect(splitHref(inboxPath("a+b@example.com", "rules"))).toMatchObject({
    to: "/inboxes/a%2Bb%40example.com",
    search: { tab: "rules" },
  });
  expect(splitHref(threadPath("thr_1", "msg_2", { review: "approve" }))).toMatchObject({
    to: "/threads/thr_1",
    search: { review: "approve" },
    hash: "msg_2",
  });
});

test("a URL says which list a thread is read from", () => {
  expect(placeOf({})).toEqual({ view: "threads", q: "", review: undefined });
  expect(placeOf({ tab: "held", q: 4821 })).toEqual({ view: "held", q: "4821", review: undefined });
  expect(placeOf({ review: "approve", q: "x" })).toEqual({
    view: "approve",
    q: "x",
    review: "approve",
  });
  expect(threadPath("thr_1", "msg_2", { review: "held", q: "x" })).toBe(
    "/threads/thr_1?review=held&q=x#msg_2",
  );
  expect(reviewPath("approve")).toBe("/review");
  expect(reviewPath("approve", "x", true)).toBe("/review?tab=approve&q=x");
  expect(reviewPath("held", "x")).toBe("/review?tab=held&q=x");
  expect(placeOf({ tab: "nothing", review: "nothing" }).view).toBe("threads");
});

test("only the consent page is a place to return to after Log in", () => {
  rememberReturn("/authorize?client_id=x");
  expect(takeReturn()).toBe("/authorize?client_id=x");
  expect(takeReturn()).toBeUndefined();
  rememberReturn("//evil.example/authorize?x");
  expect(takeReturn()).toBeUndefined();
  sessionStorage.setItem("inbox.return", "https://evil.example");
  expect(takeReturn()).toBeUndefined();
});

test("a consent request needs the client, its address and the PKCE challenge", () => {
  const whole = {
    client_id: "c",
    redirect_uri: "http://127.0.0.1/cb",
    code_challenge: "x",
    code_challenge_method: "S256",
  };
  expect(parseRequest({ ...whole, state: "s", other: "o" })).toEqual({ ...whole, state: "s" });
  expect(parseRequest({ ...whole, code_challenge: undefined })).toBeUndefined();
});

test("every client gets the URL of the instance, and no guide asks for a key", () => {
  for (const guide of guides("https://inbox.example.com/mcp")) {
    const text = JSON.stringify(guide.steps);
    expect(text).toContain("https://inbox.example.com/mcp");
    expect(text).not.toMatch(/ibx_|Bearer/);
  }
});

test("Cursor and VS Code log in as their documentation says, in the browser", () => {
  const all = guides("https://inbox.example.com/mcp");
  const stepsOf = (id: string) => all.find((guide) => guide.id === id)?.steps ?? [];
  const [cursor, code] = [stepsOf("cursor"), stepsOf("vscode")];
  expect(cursor[0]?.code?.file).toBe("~/.cursor/mcp.json");
  expect(cursor[1]?.title).toBe("Log in to this instance in the browser");
  expect(code[0]?.help).toContain("MCP: Add Server");
  expect(code[0]?.code?.file).toBe(".vscode/mcp.json");
  expect(code[1]?.title).toBe("Log in when the browser window opens");
  expect(JSON.stringify([cursor, code])).not.toMatch(/Cursor Settings|Choose Start/);
});

test("a key's calls stay within its access and never carry the key", () => {
  const ids = (access: Parameters<typeof snippets>[1]) =>
    snippets("https://inbox.example.com", access, "a@inbox.example.com").map((c) => c.id);
  expect(ids("read")).toEqual(["wait"]);
  expect(ids("send")).toEqual(["wait", "send"]);
  expect(ids("ingest")).toEqual(["ingest"]);
  for (const call of snippets("https://inbox.example.com", "manage", "a@inbox.example.com"))
    expect(call.code).toContain("$INBOX_API_KEY");
});

const mail: Message = {
  id: "msg_1",
  thread_id: "thr_1",
  inbox: "agent@inbox.example.com",
  inbox_id: "inb_1",
  direction: "inbound",
  status: "received",
  from: { address: "marina@partnner.example", name: "Marina Duarte" },
  to: [{ address: "agent@inbox.example.com" }],
  subject: "Entry code",
  text: "Which entry code do I use?",
  created_at: "2026-12-23T15:44:00Z",
  url: "https://inbox.example.com/threads/thr_1#msg_1",
  size: 900,
  authentication: { result: "pass", spf: "pass", dkim: "pass", dmarc: "reject", exact: true },
};

test("a received message warns about what only looks right", () => {
  expect(warningsOf(mail)).toEqual([]);
  expect(senderStatus(mail).word).toBe("Verified sender");
  expect(senderStatus({ ...mail, relation: "notice" }).word).toBe("Notice about sent mail");
  expect(relationOf(mail)).toBeUndefined();
  expect(relationOf({ ...mail, relation: "unverified" })).toBeUndefined();
  expect(relationOf({ ...mail, relation: "first" })).toBe("Never wrote to this inbox before");
  const found = (check: string, detail = "it is so") => ({ check, detail });
  expect(senderStatus({ ...mail, warnings: [found("name_with_address")] }).kind).toBe("warn");
  expect(senderStatus({ ...mail, warnings: [found("hidden_text")] }).kind).toBe("ok");
  const lookalike = { ...mail, lookalike_of: "partner.example" };
  expect(senderStatus(lookalike)).toEqual({ kind: "warn", word: "Lookalike sender" });
  expect(senderStatus({ ...lookalike, trusted: true }).word).toBe("Trusted sender");
  const links = [
    { url: "https://example.com/a", text: "Our shop" },
    {
      url: "https://www.harborbooks-login.example/c?t=1",
      text: "https://harborbooks.example/confirm",
      names: "harborbooks.example",
    },
    { url: "https://tracker.example/c", text: "harborbooks.example", names: "harborbooks.example" },
  ];
  expect(
    warningsOf({
      ...mail,
      links,
      warnings: [
        found("misleading_link"),
        found("lookalike", "the domain of its sender looks like partner.example, a trusted domain"),
        found("hidden_text"),
        found("hidden_text_possible"),
      ],
    }),
  ).toEqual([
    "A link shows harborbooks.example and goes to harborbooks-login.example. 1 other link does the same.",
    "The domain of its sender looks like partner.example, a trusted domain.",
    "This mail hides text from people. The text version leaves it out.",
    "A style sheet may hide parts of this mail from people. The text version has them.",
  ]);
  const warnings = [found("misleading_link", "a link shows one site and goes to another")];
  expect(warningsOf({ ...mail, links: links.slice(0, 2), warnings })).toEqual([
    "A link shows harborbooks.example and goes to harborbooks-login.example.",
  ]);
  expect(warningsOf({ ...mail, warnings })).toEqual(["A link shows one site and goes to another."]);
});

test("a file says what it is when its name promises something else", () => {
  const inside = (filename: string, detected_type?: string) =>
    insideOf({ filename, ...(detected_type ? { detected_type } : {}) });
  expect(inside("terms.txt")).toBeUndefined();
  expect(inside("terms.txt", "text/html")).toBe("Contains HTML");
  expect(inside("terms.html", "text/html")).toBeUndefined();
  expect(inside("", "text/html")).toBe("Contains HTML");
  expect(inside("photo.jpg", "image/svg+xml")).toBe("Contains an SVG image");
  expect(inside("photo.jpg", "image/png")).toBeUndefined();
  expect(inside("invoice.pdf", "application/zip")).toBe("Contains an archive");
  expect(inside("invoice.pdf", "application/octet-stream")).toBeUndefined();
});

test("the checks say when another domain of the organization proved the sender", () => {
  const checks = { result: "pass", spf: "none", dkim: "pass", dmarc: "reject" } as const;
  expect(checksOf({ ...checks, exact: true })).toBe("SPF none, DKIM pass, DMARC policy reject");
  expect(checksOf(checks)).toBe(
    "SPF none, DKIM pass, DMARC policy reject, proved by a related domain",
  );
  expect(checksOf({ ...checks, result: "fail", dkim: "fail" })).toBe(
    "SPF none, DKIM fail, DMARC policy reject",
  );
  expect(
    evidenceOf({
      at: "2026-12-23T15:44:00Z",
      kind: "received",
      actor_kind: "system",
      actor: "instance",
      evidence: {
        via: "smtp",
        authentication: { ...checks, exact: true },
        lookalike_of: "partner.example",
        misleading_link: true,
        hidden_text_possible: true,
        checks: ["name_with_address"],
      },
    }),
  ).toEqual([
    "SPF none, DKIM pass, DMARC policy reject",
    "Looks like partner.example",
    "A link names another site",
    "A style sheet may hide text",
    "Its name shows another address",
  ]);
});

test("limits leave out what a person left empty, and come back as they were typed", () => {
  expect(limitsOf({ ...NO_LIMITS, recipients: " ", domains: "\n" })).toEqual({});
  const limits = limitsOf({
    ...NO_LIMITS,
    messages: "20",
    recipients: "0",
    domains: "example.org,\n*.example.com ",
  });
  expect(limits).toEqual({
    daily_messages: 20,
    daily_new_recipients: 0,
    recipient_domains: ["example.org", "*.example.com"],
  });
  expect(limitsOf(draftOf(limits))).toEqual(limits);
  expect(withLimits(NO_LIMITS, true)).toEqual({});
  const facts = { ...draftOf(limits), reads: "facts" } as const;
  expect(withLimits(facts, true)).toEqual({ limits: { ...limits, reads: "facts" } });
  expect(withLimits(facts, false)).toEqual({ limits: { reads: "facts" } });
});

test("a row says what was written against the limit", () => {
  const usage = { messages: 3, new_recipients: 1 };
  expect(limitsText({}, usage)).toBe("");
  expect(limitsText({ daily_messages: 1 }, usage)).toBe("3 of 1 message in 24 hours");
  expect(
    limitsText({ daily_new_recipients: 2, recipient_domains: ["a.example", "b.example"] }, usage),
  ).toBe("1 of 2 new recipients, only to 2 domains");
  expect(limitsText({ reads: "text" }, usage)).toBe("Reads only text");
});

test("a message in practice says what would have happened, in the thread and in its history", () => {
  expect(reasonOf({ status: "failed", reason: "550 No such user" })).toBe("550 No such user");
  expect(reasonOf({ status: "practice", would_have: "sent" })).toBe(
    "Written in practice, so it did not leave. It would have been sent.",
  );
  const at = "2026-12-23T15:44:00Z";
  const event = { at, actor_kind: "system", actor: "Inbox" } as const;
  expect(
    evidenceOf({
      ...event,
      kind: "practice",
      evidence: { would_have: "waited", reason: "This inbox sends only after a person approves" },
    }),
  ).toEqual(["Would have waited: This inbox sends only after a person approves"]);
  expect(
    evidenceOf({
      ...event,
      kind: "redacted",
      evidence: { reader: "Claude Code", redacted: ["card", "custom"] },
    }),
  ).toEqual(["Read by Claude Code", "card numbers, listed words"]);
});

test("Review opens the queue that has something waiting, unless its address names one", () => {
  expect(queueOf(undefined, { waiting_approval: 2, held: 3 })).toBe("approve");
  expect(queueOf(undefined, { waiting_approval: 0, held: 3 })).toBe("held");
  expect(queueOf(undefined, { waiting_approval: 0, held: 0 })).toBe("approve");
  expect(queueOf("approve", { waiting_approval: 0, held: 3 })).toBe("approve");
  expect(queueOf("held", { waiting_approval: 2, held: 0 })).toBe("held");
});

test("going back to a list keeps its scroll, and going on after a decision adds no step to the history", () => {
  expect(splitHref("/review").resetScroll).toBe(true);
  expect(splitHref("/review", { keep: true }).resetScroll).toBe(false);
  expect(splitHref("/threads/thr_2#msg_3", { replace: true })).toMatchObject({ replace: true });
  expect(splitHref("/threads/thr_2#msg_3")).not.toHaveProperty("replace");
});

test("a rejection has one sign, and a message that waits one name", () => {
  expect(STATUS.rejected.kind).toBe("declined");
  expect(DECIDED.reject.kind).toBe(STATUS.rejected.kind);
  expect(EVENT.rejected.kind).toBe(STATUS.rejected.kind);
  expect(STATUS.waiting_approval.word).toBe("To approve");
  expect(EVENT.handed.word).toBe("Sent");
});

test("a decision of somebody else is read from what the message turned into", () => {
  expect(decisionOf({ status: "waiting_approval" }, { status: "rejected" })).toBe("reject");
  expect(decisionOf({ status: "waiting_approval" }, { status: "sent" })).toBe("approve");
  expect(decisionOf({ status: "held" }, { status: "received" })).toBe("release");
  expect(decidedOf({ decided_by: "marina@example.com" }, "reject")).toBe(
    "marina@example.com rejected it",
  );
  expect(decidedOf({}, "release")).toBe("Somebody else released it");
});

test("a link with a query says that it carries data", () => {
  expect(
    marksOfLink({
      url: "https://a.example/?x=1",
      site: "a.example",
      origin: "new",
      doubt: "with values after its ?",
    }),
  ).toEqual([{ kind: "warn", word: "Carries data in its address" }]);
});

test("the addresses of a new message are apart by commas, semicolons and lines only", () => {
  expect(addressesOf(" tiago@example.org; bia@example.org,\ncaio@example.org ")).toEqual([
    "tiago@example.org",
    "bia@example.org",
    "caio@example.org",
  ]);
  expect(addressesOf("not an address")).toEqual(["not an address"]);
  const refused = new ApiError(
    422,
    "invalid",
    'to: "not an address" is not an email address\nto: "x y" is not an email address',
    "to",
    '"not an address" is not an email address',
  );
  expect(wrongAddresses(refused)).toBe("Not an email address: not an address, x y");
  expect(wrongAddresses(refused, ["not an address", "x y", "ana@example.org"])).toBe(
    "Not an email address: not an address, x y",
  );
  expect(wrongAddresses(refused, ["not an address", "x y"])).toBe("Not email addresses");
  expect(wrongAddresses(new ApiError(409, "daily_limit", "no"))).toBeUndefined();
});

test("two lines say the same whatever their capitals and their full stop", () => {
  expect(sameLine("The scanner found X in it.", "the scanner found X in it")).toBe(true);
  expect(sameLine("A", "B")).toBe(false);
});

test("a row names what a check found in words", () => {
  expect(warningWord("name_of_another")).toBe("Has the name of another sender");
  expect(warningWord("virus")).toBe("Has a virus");
  expect(warningWord("some_new_check")).toBe("Some new check");
});
