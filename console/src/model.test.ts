import { expect, test } from "vitest";
import { ApiError, errorText } from "./api.ts";
import { size, when } from "./format.ts";
import { guides } from "./pages/agents-model.ts";
import { parseRequest } from "./pages/consent.tsx";
import { snippets } from "./pages/keys.tsx";
import { inboxPath, rememberReturn, splitHref, takeReturn, threadPath } from "./paths.ts";

test("a list shows the hour today, the day this year and the date before it", () => {
  const now = new Date("2026-12-23T15:44:00Z");
  expect(when("2026-12-23T01:02:03Z", now)).toBe("01:02");
  expect(when("2026-12-01T01:02:03Z", now)).toBe("Dec 1");
  expect(when("2025-12-31T23:59:00Z", now)).toBe("2025-12-31");
});

test("sizes", () => {
  expect([0, 1023, 1024, 5 * 1024 * 1024].map(size)).toEqual(["0 B", "1023 B", "1 KB", "5.0 MB"]);
});

test("errors read as sentences", () => {
  expect(errorText(new ApiError(409, "x", "the address is taken"))).toBe("The address is taken.");
  expect(errorText(new TypeError("fetch failed"))).toBe("The instance did not answer.");
});

test("a link survives the router: an address, a query and an anchor", () => {
  expect(splitHref(inboxPath("a+b@example.com", "rules"))).toMatchObject({
    to: "/inboxes/a%2Bb%40example.com",
    search: { tab: "rules" },
  });
  expect(splitHref(threadPath("thr_1", "msg_2", "approve"))).toMatchObject({
    to: "/threads/thr_1",
    search: { review: "approve" },
    hash: "msg_2",
  });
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

test("a key's calls stay within its access and never carry the key", () => {
  const ids = (access: Parameters<typeof snippets>[1]) =>
    snippets("https://inbox.example.com", access, "a@inbox.example.com").map((c) => c.id);
  expect(ids("read")).toEqual(["wait"]);
  expect(ids("send")).toEqual(["wait", "send"]);
  expect(ids("ingest")).toEqual(["ingest"]);
  for (const call of snippets("https://inbox.example.com", "manage", "a@inbox.example.com"))
    expect(call.code).toContain("$INBOX_API_KEY");
});
