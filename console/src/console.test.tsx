import { QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import type {
  HistoryEvent,
  Inbox,
  Instance,
  Message,
  Person,
  ScreeningHook,
  Sending,
  SendingTest,
  Summary,
} from "./api.ts";
import { Button, CopyButton, ShortcutsProvider, ToastProvider } from "./kit/index.ts";
import { thisBrowser } from "./passkey.ts";
import { createQueryClient } from "./queries.ts";
import { createConsoleRouter } from "./router.tsx";
import { LoadFailed } from "./ui.tsx";

const AT = "2026-12-23T15:44:00Z";

const instance: Instance = {
  email: "ana@example.com",
  role: "admin",
  version: "test",
  hostname: "inbox.example.com",
  public_url: "https://inbox.example.com",
  local: false,
  sending: "relay",
  relay: "smtp.example.net:587",
  waiting_approval: 1,
  held: 1,
  default_send_policy: "approval",
  passkeys_required: false,
};

const inbox: Inbox = {
  id: "inb_1",
  address: "support@inbox.example.com",
  domain: "inbox.example.com",
  name: "Support",
  created_at: AT,
  created_by: "ana@example.com",
  send_policy: "approval",
  outgoing: {
    links: [],
    answers_carry: false,
    after_reading: "unverified",
    kinds: ["card", "iban", "cpf", "contacts"],
    words: [],
    label: { when: "unattended" },
  },
  incoming: { hold_account_mail: true, hold_senders: [] },
  approvals: 1,
  receive_policy: "anyone",
  hold_warnings: false,
  trusted: [],
  daily_limit: 100,
  practice: false,
  redactions: { kinds: [], patterns: [] },
  practice_messages: 0,
  held: 1,
  waiting_approval: 1,
  last_message_at: AT,
};

const received: Message = {
  id: "msg_1",
  thread_id: "thr_1",
  inbox: inbox.address,
  inbox_id: inbox.id,
  direction: "inbound",
  status: "received",
  from: { address: "tiago@example.org", name: "Tiago Ferraz" },
  to: [{ address: inbox.address }],
  subject: "Order 4821",
  text: "Two glasses are broken.",
  codes: ["771234"],
  created_at: AT,
  url: "https://inbox.example.com/threads/thr_1#msg_1",
  size: 900,
  authentication: { result: "pass", spf: "pass", dkim: "none", dmarc: "reject" },
};

const waiting: Message = {
  ...received,
  id: "msg_2",
  direction: "outbound",
  status: "waiting_approval",
  from: { address: inbox.address, name: "Support" },
  to: [{ address: "tiago@example.org" }],
  text: "I sent two new ones.",
  codes: [],
  created_by: "Claude Code",
  reason: "This inbox sends only after a person approves",
  authentication: undefined,
};

const summary = (m: Message): Summary => ({
  id: m.id,
  thread_id: m.thread_id,
  inbox: m.inbox,
  direction: m.direction,
  status: m.status,
  from: m.from,
  to: m.to.map((a) => a.address),
  subject: m.subject,
  preview: m.text,
  attachments: 0,
  created_at: m.created_at,
  ...(m.approvals ? { approvals: m.approvals } : {}),
  ...(m.approvals_needed ? { approvals_needed: m.approvals_needed } : {}),
});

const page = <T,>(...data: T[]) => ({ data });

const screening: ScreeningHook = {
  url: "",
  inboxes: [],
  timeout: 5,
  unanswered: "let",
  shadow: false,
};

type Reply = unknown | ((request: Request) => unknown);

let replies: Record<string, Reply>;
let calls: { route: string; url: URL; body: unknown }[];

/** What the instance refuses with. */
const problem = (status: number, code: string, detail: string) =>
  new Response(JSON.stringify({ title: code, status, code, detail }), {
    status,
    headers: { "Content-Type": "application/problem+json" },
  });

beforeEach(() => {
  calls = [];
  sessionStorage.clear();
  replies = {
    "GET /v1/instance": instance,
    "GET /v1/state": { setup_required: false },
    "GET /v1/inboxes": page(inbox),
    "GET /v1/inboxes/support%40inbox.example.com": inbox,
    "GET /v1/agents": page(),
    "GET /v1/keys": page(),
    "GET /v1/screening": screening,
    "GET /v1/domains": page({
      name: instance.hostname,
      inboxes: 1,
      main: true,
      status: "ok",
      records: [],
    }),
    "GET /v1/messages": page(summary(waiting)),
    "POST /v1/messages/check": { findings: [] },
    "GET /v1/threads": page({ id: "thr_1", messages: 2, last: summary(waiting) }),
    "GET /v1/threads/thr_1": { id: "thr_1", data: [received, waiting] },
  };
  vi.stubGlobal("fetch", async (request: Request) => {
    const url = new URL(request.url);
    const route = `${request.method} ${url.pathname}`;
    const text = await request.clone().text();
    calls.push({ route, url, body: text ? JSON.parse(text) : undefined });
    const known = replies[route];
    if (known === undefined) return problem(404, "not_found", `no reply for ${route}`);
    const reply = typeof known === "function" ? await known(request) : known;
    return reply instanceof Response
      ? reply
      : new Response(JSON.stringify(reply), { headers: { "Content-Type": "application/json" } });
  });
});

function open(path: string) {
  const router = createConsoleRouter(createMemoryHistory({ initialEntries: [path] }));
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ShortcutsProvider>
        <ToastProvider>
          <RouterProvider router={router} />
        </ToastProvider>
      </ShortcutsProvider>
    </QueryClientProvider>,
  );
  return router;
}

const bodyOf = (route: string) => calls.find((c) => c.route === route)?.body;
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole("button", { name }));
const type = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

test("a person approves a message and Review goes on to the next one", async () => {
  replies["GET /v1/instance"] = { ...instance, held: 0 };
  replies["POST /v1/messages/msg_2/approve"] = () => {
    replies["GET /v1/messages"] = page();
    return { ...waiting, status: "queued" };
  };
  const router = open("/review");
  fireEvent.click(await screen.findByRole("link", { name: /Order 4821/ }));
  expect(await screen.findByText("Two glasses are broken.")).toBeTruthy();
  expect(screen.getByText("I sent two new ones.")).toBeTruthy();
  press("Approve and send");
  expect(await screen.findByText("Sending to tiago@example.org")).toBeTruthy();
  expect(screen.getByText("Approved")).toBeTruthy();
  expect(
    screen.getByText("This inbox sends only after a person approves").getAttribute("aria-hidden"),
  ).toBe("true");
  expect(screen.queryByRole("button", { name: "Approve and send" })).toBeNull();
  expect(router.state.location.pathname).toBe("/threads/thr_1");
  expect(await screen.findByText("Nothing waits for approval.")).toBeTruthy();
  expect(router.state.location.pathname).toBe("/review");
});

test("a decision goes on to the message below it, and its line says so before it leaves", async () => {
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: media.includes("min-width"),
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  const at = (id: string, thread: string, subject: string): Message => ({
    ...waiting,
    id,
    thread_id: thread,
    subject,
  });
  const [above, below] = [at("msg_4", "thr_4", "Lamps"), at("msg_5", "thr_5", "Invoice 2214")];
  replies["GET /v1/messages"] = page(summary(above), summary(waiting), summary(below));
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [waiting] };
  replies["GET /v1/threads/thr_5"] = { id: "thr_5", data: [below] };
  replies["POST /v1/messages/msg_2/approve"] = () => {
    replies["GET /v1/messages"] = page(summary(above), summary(below));
    return { ...waiting, status: "queued" };
  };
  const router = open("/threads/thr_1?review=approve#msg_2");
  fireEvent.click(await screen.findByRole("button", { name: "Approve and send" }));
  const row = await screen.findByRole("link", { name: /Order 4821/ });
  expect(await within(row).findByText("Approved")).toBeTruthy();
  await waitFor(() => expect(router.state.location.pathname).toBe("/threads/thr_5"));
  expect(screen.queryByRole("link", { name: /Order 4821/ })).toBeNull();
});

test("who goes elsewhere after a decision is not taken to the next message", async () => {
  replies["POST /v1/messages/msg_2/approve"] = { ...waiting, status: "queued" };
  const router = open("/threads/thr_1?review=approve#msg_2");
  fireEvent.click(await screen.findByRole("button", { name: "Approve and send" }));
  await screen.findByText("Sending to tiago@example.org");
  await router.navigate({ to: "/settings" });
  await new Promise((done) => setTimeout(done, 1600));
  expect(router.state.location.pathname).toBe("/settings");
});

test("on a wide window the list stays beside the thread, and J and K go through it", async () => {
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: media.includes("min-width"),
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  const other = { ...received, id: "msg_3", thread_id: "thr_2", subject: "Invoice 2214" };
  replies["GET /v1/threads"] = page(
    { id: "thr_1", messages: 2, from: received.from, last: summary(waiting) },
    { id: "thr_2", messages: 1, from: received.from, last: summary(other) },
  );
  replies["GET /v1/threads/thr_2"] = { id: "thr_2", data: [other] };
  const router = open("/inboxes/support@inbox.example.com");
  fireEvent.click(await screen.findByRole("link", { name: /Order 4821/ }));
  await screen.findByRole("heading", { name: "Order 4821" });
  expect(screen.getByRole("link", { name: /Invoice 2214/ })).toBeTruthy();
  fireEvent.keyDown(document.body, { key: "j" });
  await screen.findByRole("heading", { name: "Invoice 2214" });
  fireEvent.keyDown(document.body, { key: "k" });
  await screen.findByRole("heading", { name: "Order 4821" });
  fireEvent.keyDown(document.body, { key: "Escape" });
  await waitFor(() =>
    expect(router.state.location.pathname).toBe("/inboxes/support%40inbox.example.com"),
  );
});

test("a thread names who it is with after the inbox answered", async () => {
  replies["GET /v1/threads"] = page({
    id: "thr_1",
    messages: 2,
    from: received.from,
    last: summary(waiting),
  });
  open("/inboxes/support@inbox.example.com");
  const row = await screen.findByRole("link", { name: /Order 4821/ });
  expect(row.getAttribute("href")).toBe("/threads/thr_1#msg_2");
  expect(row.textContent).toMatch(/^Tiago Ferraz/);
  expect(within(row).getByLabelText("Answered:")).toBeTruthy();
});

test("an inbox that does not exist offers the others and nothing to do in it", async () => {
  open("/inboxes/nobody@inbox.example.com");
  expect(await screen.findByText("The inbox does not exist.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Compose" })).toBeNull();
});

test("a button that works keeps the focus and takes no second press", () => {
  const onClick = vi.fn();
  const { rerender } = render(<Button onClick={onClick}>Save</Button>);
  const button = screen.getByRole("button", { name: "Save" });
  button.focus();
  rerender(
    <Button loading onClick={onClick}>
      Save
    </Button>,
  );
  expect(document.activeElement).toBe(button);
  expect(button).toHaveProperty("disabled", false);
  expect(button.getAttribute("aria-disabled")).toBe("true");
  expect(button.getAttribute("aria-busy")).toBe("true");
  fireEvent.click(button);
  expect(onClick).not.toHaveBeenCalled();
});

test("a copy button can be off, and what did not load takes what to do about it", () => {
  render(<CopyButton value="secret" label="Copy key" disabled />);
  expect(screen.getByRole("button", { name: "Copy key" })).toHaveProperty("disabled", true);
  render(
    <LoadFailed
      what="The thread"
      error={new Error("offline")}
      action={<Button>Try again</Button>}
    />,
  );
  expect(screen.getByText("The thread did not load.")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
});

test("the first stop of Tab skips to the page, and a page that opens is named and takes the focus", async () => {
  const router = open("/inboxes");
  await screen.findByRole("heading", { name: /Inboxes/ });
  const skip = screen.getByRole("button", { name: "Skip to content" });
  expect(document.body.querySelector("button")).toBe(skip);
  fireEvent.click(skip);
  expect(document.activeElement?.id).toBe("content");
  fireEvent.keyDown(document.body, { key: "k", metaKey: true });
  const field = await screen.findByRole("combobox");
  fireEvent.change(field, { target: { value: "domai" } });
  fireEvent.keyDown(field, { key: "Enter" });
  await waitFor(() => expect(document.activeElement?.tagName).toBe("H1"));
  expect(document.activeElement?.textContent).toBe("Domains");
  expect(document.querySelector('span[role="status"]')?.textContent).toBe("Domains");
  await router.navigate({ to: "/nowhere" });
  await waitFor(() => expect(document.title).toBe("Page not found - Inbox"));
});

test("Command K finds a page by what is on it, and does what a page does", async () => {
  replies["GET /v1/webhooks"] = page();
  const router = open("/inboxes");
  await screen.findByRole("heading", { name: /Inboxes/ });
  fireEvent.keyDown(document.body, { key: "k", metaKey: true });
  const field = await screen.findByRole("combobox");
  fireEvent.change(field, { target: { value: "dkim" } });
  expect(screen.getByRole("option", { name: /Domains/ })).toBeTruthy();
  fireEvent.change(field, { target: { value: "suppress" } });
  expect(screen.getByRole("option", { name: /^Sending/ })).toBeTruthy();
  fireEvent.change(field, { target: { value: "screening" } });
  fireEvent.click(screen.getByRole("option", { name: /^Screening/ }));
  await waitFor(() => expect(router.state.location.href).toBe("/webhooks#screening"));
  expect(await screen.findByRole("heading", { name: "Screening program" })).toBeTruthy();
  fireEvent.keyDown(document.body, { key: "k", metaKey: true });
  const again = await screen.findByRole("combobox");
  fireEvent.change(again, { target: { value: "create key" } });
  fireEvent.keyDown(again, { key: "Enter" });
  expect(await screen.findByRole("dialog", { name: "Create API key" })).toBeTruthy();
  expect(router.state.location.pathname).toBe("/keys");
});

test("Command K goes to a page by its name", async () => {
  const router = open("/inboxes");
  await screen.findByRole("heading", { name: /Inboxes/ });
  fireEvent.keyDown(document.body, { key: "k", metaKey: true });
  const field = await screen.findByRole("combobox");
  fireEvent.change(field, { target: { value: "domai" } });
  fireEvent.keyDown(field, { key: "Enter" });
  await waitFor(() => expect(router.state.location.pathname).toBe("/domains"));
});

test("the account menu leads to the account, and holds neither a label nor the look", async () => {
  const router = open("/inboxes");
  fireEvent.click(await screen.findByRole("button", { name: /ana@example.com/ }));
  const account = await screen.findByRole("menuitem", { name: "Account" });
  expect(screen.queryByRole("menuitemradio")).toBeNull();
  expect(screen.queryByRole("separator")).toBeNull();
  expect(screen.queryByText("Appearance")).toBeNull();
  fireEvent.click(account);
  await waitFor(() => expect(router.state.location.pathname).toBe("/settings"));
});

test("the sidebar groups its pages without naming the groups", async () => {
  open("/inboxes");
  const nav = await screen.findByRole("navigation", { name: "Console" });
  expect(within(nav).getByRole("link", { name: /Webhooks/ })).toBeTruthy();
  expect(within(nav).queryByText("Connect")).toBeNull();
  expect(within(nav).queryByText("Instance")).toBeNull();
});

const twice: Message = {
  ...waiting,
  approvals_needed: 2,
  reason: "This inbox sends only after two people approve",
};
const mine = [{ by: instance.email, at: AT }];

test("who decides on a message with a code opens the message that gave the code", async () => {
  const found = {
    ...waiting,
    reason: "This message has a one-time code that arrived in this inbox",
    found_in: { id: "msg_9", thread_id: "thr_9" },
  };
  const source = { ...received, id: "msg_9", thread_id: "thr_9", text: "The code is 771234." };
  replies["GET /v1/messages"] = page(summary(found));
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [found] };
  replies["GET /v1/threads/thr_9"] = { id: "thr_9", data: [source] };
  const router = open("/threads/thr_1?review=approve");
  fireEvent.click(await screen.findByRole("link", { name: "Show where it arrived" }));
  expect(await screen.findByText("The code is 771234.")).toBeTruthy();
  expect(router.state.location.pathname).toBe("/threads/thr_9");
  expect(router.state.location.hash).toBe("msg_9");
});

test("the first of two approvals keeps the message, and Review goes on to one still to approve", async () => {
  const other = { ...twice, id: "msg_3", thread_id: "thr_2", subject: "Invoice 2214" };
  replies["GET /v1/messages"] = page(summary(twice), summary(other));
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [twice] };
  replies["GET /v1/threads/thr_2"] = { id: "thr_2", data: [other] };
  replies["POST /v1/messages/msg_2/approve"] = () => {
    replies["GET /v1/messages"] = page(summary({ ...twice, approvals: mine }), summary(other));
    return { ...twice, approvals: mine };
  };
  const router = open("/review");
  fireEvent.click(await screen.findByRole("link", { name: /Order 4821/ }));
  expect(await screen.findByText("Another person approves it after you.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Approve and send" })).toBeNull();
  press("Approve");
  expect(await screen.findByText("Approved. Another person has to approve it too")).toBeTruthy();
  await waitFor(() => expect(router.state.location.pathname).toBe("/threads/thr_2"));
});

test("who approved a message sees that it waits for somebody else, and may still reject it", async () => {
  const approved = { ...twice, approvals: mine };
  replies["GET /v1/messages"] = page(summary(approved));
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [approved] };
  open("/review");
  const row = await screen.findByRole("link", { name: /Order 4821/ });
  expect(within(row).getByText("Approved by you")).toBeTruthy();
  fireEvent.click(row);
  expect(await screen.findByText("You approved it. Another person has to.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: /^Approve/ })).toBeNull();
  expect(screen.getByRole("button", { name: "Reject" })).toBeTruthy();
});

test("the second of two approvals sends the message", async () => {
  const half = { ...twice, approvals: [{ by: "marina@example.com", at: AT }] };
  replies["GET /v1/messages"] = page(summary(half));
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [half] };
  replies["POST /v1/messages/msg_2/approve"] = { ...half, status: "queued" };
  open("/review");
  const row = await screen.findByRole("link", { name: /Order 4821/ });
  expect(within(row).getByText("1 of 2 approved")).toBeTruthy();
  fireEvent.click(row);
  expect(await screen.findByText("marina@example.com approved it.")).toBeTruthy();
  fireEvent.click(await screen.findByRole("button", { name: "Approve and send" }));
  expect(await screen.findByText("Sending to tiago@example.org")).toBeTruthy();
});

test("a message of a person that waits says that somebody else approves it", async () => {
  replies["POST /v1/messages"] = { ...twice, approvals: mine };
  open("/inboxes/support@inbox.example.com");
  fireEvent.click(await screen.findByRole("button", { name: "Compose" }));
  type("To", "tiago@example.org");
  type("Subject", "Order 4821");
  type("Message", "It left today.");
  press("Send message");
  expect(
    await screen.findAllByText("Another person approves it before it leaves"),
  ).not.toHaveLength(0);
});

test("two people approve what an inbox sends once a rule says so", async () => {
  replies["PATCH /v1/inboxes/inb_1"] = () =>
    problem(
      409,
      "too_few_people",
      "1 person can approve in this inbox; invite another approver, who joins first",
    );
  open("/inboxes/support@inbox.example.com?tab=rules");
  fireEvent.click(await screen.findByLabelText("Two people approve each message"));
  press("Save rules");
  await waitFor(() => expect(bodyOf("PATCH /v1/inboxes/inb_1")).toMatchObject({ approvals: 2 }));
  expect(await screen.findByText(/invite another approver, who joins first/)).toBeTruthy();
});

test("a form opened before two people approve does not lift the rule", async () => {
  replies["PATCH /v1/inboxes/inb_1"] = inbox;
  open("/inboxes/support@inbox.example.com?tab=rules");
  const two = await screen.findByLabelText<HTMLInputElement>("Two people approve each message");
  expect(two.checked).toBe(false);
  replies["GET /v1/inboxes/support%40inbox.example.com"] = { ...inbox, approvals: 2 };
  type("Sender name", "Helpdesk");
  press("Save rules");
  await waitFor(() => expect(two.checked).toBe(true));
  type("Sender name", "Help");
  press("Save rules");
  const saved = () => calls.filter((c) => c.route === "PATCH /v1/inboxes/inb_1");
  await waitFor(() => expect(saved()).toHaveLength(2));
  expect(saved()[1]?.body).toMatchObject({ name: "Help" });
  for (const { body } of saved()) expect(body).not.toHaveProperty("approvals");
});

test("the rules of an inbox where two people approve change after the password", async () => {
  const two = { ...inbox, approvals: 2 };
  replies["GET /v1/inboxes/support%40inbox.example.com"] = two;
  wantsProof("PATCH /v1/inboxes/inb_1", inbox);
  open("/inboxes/support@inbox.example.com?tab=rules");
  fireEvent.click(await screen.findByLabelText("Two people approve each message"));
  press("Save rules");
  const dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByLabelText("Password"), {
    target: { value: "correct horse battery" },
  });
  fireEvent.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(await screen.findAllByText("Saved the rules")).not.toHaveLength(0);
});

test("the details of a message name everybody who approved it", async () => {
  const sent: Message = {
    ...waiting,
    status: "sent",
    approvals: [{ by: "marina@example.com", at: AT }, ...mine],
    decided_by: instance.email,
    decided_at: AT,
  };
  const approval = (actor: string, approvals: number): HistoryEvent => ({
    at: AT,
    kind: "approved",
    actor_kind: "person",
    actor,
    evidence: { approvals, approvals_needed: 2 },
  });
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [sent] };
  replies["GET /v1/messages/msg_2/history"] = page(
    approval("marina@example.com", 1),
    approval(instance.email, 2),
  );
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  press(/Details/);
  const history = await screen.findByRole("list", { name: "History" });
  expect(within(history).getByText("marina@example.com")).toBeTruthy();
  expect(within(history).getByText("ana@example.com")).toBeTruthy();
  for (const label of ["Approved by", "Decided by", "Written", "Sent"])
    expect(screen.queryByText(label, { selector: "dt" })).toBeNull();
  expect(await screen.findByText("1 of 2 people")).toBeTruthy();
  expect(screen.getByText("2 of 2 people")).toBeTruthy();
});

test("a rejection carries the note to the agent", async () => {
  replies["POST /v1/messages/msg_2/reject"] = {
    ...waiting,
    status: "rejected",
    note: "Ask for a photo.",
  };
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  press("Reject");
  const dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByLabelText(/Note to the agent/), {
    target: { value: " Ask for a photo. " },
  });
  fireEvent.click(within(dialog).getByRole("button", { name: "Reject message" }));
  await waitFor(() =>
    expect(bodyOf("POST /v1/messages/msg_2/reject")).toEqual({ note: "Ask for a photo." }),
  );
  expect(await screen.findByText("Rejected")).toBeTruthy();
  expect(screen.getByText("Rejected, with your note to Claude Code")).toBeTruthy();
});

test("a refused approval says why and keeps the message", async () => {
  replies["POST /v1/messages/msg_2/approve"] = () =>
    problem(409, "daily_limit", "this inbox sent its 100 messages of today");
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  press("Approve and send");
  expect(await screen.findAllByText("Nothing was decided.")).not.toHaveLength(0);
  expect(screen.getAllByText("This inbox sent its 100 messages of today.")).not.toHaveLength(0);
  expect(screen.getByRole("button", { name: "Approve and send" })).toBeTruthy();
});

test("a message to approve opens on the HTML, and says when the text differs", async () => {
  replies["GET /v1/threads/thr_1"] = {
    id: "thr_1",
    data: [{ ...waiting, has_html: true, text_differs: true }],
  };
  open("/threads/thr_1");
  expect(await screen.findByTitle("HTML of Order 4821")).toBeTruthy();
  expect(screen.getByText(/say different things/)).toBeTruthy();
  fireEvent.click(screen.getByText("Text"));
  expect(await screen.findByText("I sent two new ones.")).toBeTruthy();
});

const drawsPage = (html: string) => {
  const message = {
    ...waiting,
    has_html: true,
    formatted: true,
    text: "The order (https://shop.example/a):\n\n- 2 lamps\n- 1 cable",
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [message] };
  replies["GET /v1/messages/msg_2/html"] = () =>
    new Response(html, { headers: { "Content-Type": "text/html" } });
  open("/threads/thr_1");
};

test("a message that the instance formatted shows its lists, words and links as they leave", async () => {
  drawsPage(
    `<html><body><div style="color:red"><span>An AI agent wrote this.</span></div><div><div dir="ltr"><p><strong>The</strong> <a href="https://shop.example/a">order</a>:</p><ul><li>2 lamps</li><li>1 cable</li></ul><table><tr><th>Item</th></tr><tr><td style="text-align:right">12</td></tr></table></div></div></body></html>`,
  );
  expect((await screen.findByText("2 lamps")).tagName).toBe("LI");
  expect(screen.getByText("1 cable").tagName).toBe("LI");
  expect(screen.getByText("The").tagName).toBe("STRONG");
  expect(screen.getByRole("link", { name: "order" }).getAttribute("href")).toBe(
    "https://shop.example/a",
  );
  expect(screen.getByRole("cell", { name: "12" })).toBeTruthy();
  expect(screen.getByText("An AI agent wrote this.").closest("article [style]")).toBeNull();
  expect(screen.queryByText("HTML")).toBeNull();
});

test.each([
  ["an element that Markdown does not write", "<p>Hello</p><img src='https://t.example/a.png'>"],
  ["a link that runs code", "<p><a href='javascript:alert(1)'>Hello</a></p>"],
])("a page with %s stays in its frame", async (_, html) => {
  drawsPage(html);
  expect(await screen.findByTitle("HTML of Order 4821")).toBeTruthy();
  expect(screen.queryByText("Hello")).toBeNull();
});

test("a thread starts at its end and goes back", async () => {
  replies["GET /v1/threads/thr_1"] = (request: Request) =>
    new URL(request.url).searchParams.get("cursor")
      ? { id: "thr_1", data: [received] }
      : { id: "thr_1", data: [waiting], next_cursor: "2" };
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  expect(screen.queryByText("Two glasses are broken.")).toBeNull();
  press("Show earlier messages");
  const earlier = await screen.findByText("Two glasses are broken.");
  const later = screen.getByText("I sent two new ones.");
  expect(earlier.compareDocumentPosition(later)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  expect(screen.queryByRole("button", { name: "Show earlier messages" })).toBeNull();
});

test("a message that came back is listed with whom it was for", async () => {
  const report: Message = {
    ...received,
    from: { address: "mailer-daemon@example.net", name: "Mail Delivery System" },
    subject: "Undelivered mail returned to sender",
    text: "550 5.1.1 No such user",
  };
  replies["GET /v1/threads"] = page({
    id: "thr_1",
    messages: 2,
    from: report.from,
    last: summary(report),
    returned: {
      id: "msg_2",
      to: [{ address: "eva@example.org", name: "Eva Lind" }],
      subject: "Your order",
    },
  });
  open("/inboxes/support@inbox.example.com");
  const row = (await screen.findByText("To Eva Lind")).closest("a") as HTMLElement;
  expect(within(row).getByText("Your order")).toBeTruthy();
  expect(within(row).getByText("550 5.1.1 No such user")).toBeTruthy();
  expect(within(row).getByText("Bounced")).toBeTruthy();
});

test("a thread says that a message in it waits, also after a later one", async () => {
  replies["GET /v1/threads"] = page({
    id: "thr_1",
    messages: 3,
    from: received.from,
    last: summary(received),
    waiting: "waiting_approval",
  });
  open("/inboxes/support@inbox.example.com");
  expect(await screen.findByText("To approve")).toBeTruthy();
});

test("a message says how many read it in copy", async () => {
  const copied: Message = {
    ...waiting,
    cc: [{ address: "bo@example.org" }, { address: "cy@example.net" }],
    bcc: ["dee@example.org"],
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [copied] };
  open("/threads/thr_1");
  expect(await screen.findByText("+3 in copy")).toBeTruthy();
});

test("a held message says why, and only a person releases it", async () => {
  const held: Message = {
    ...received,
    status: "held",
    reason: "example.org did not send this message, and asks receivers not to trust such mail",
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [held] };
  replies["POST /v1/messages/msg_1/release"] = { ...held, status: "received" };
  open("/threads/thr_1");
  expect(await screen.findByText(/example.org did not send this message/)).toBeTruthy();
  expect(screen.queryByText("771234")).toBeNull();
  expect(screen.queryByRole("button", { name: "Send reply" })).toBeNull();
  press("Release to agents");
  await waitFor(() => expect(bodyOf("POST /v1/messages/msg_1/release")).toBeUndefined());
  await waitFor(() =>
    expect(calls.some((c) => c.route === "POST /v1/messages/msg_1/release")).toBe(true),
  );
  expect(await screen.findByText("Released. Agents can read it now")).toBeTruthy();
});

test("the details of a message show its history, asked for when they open", async () => {
  const reason = "example.org did not send this message, and asks receivers not to trust such mail";
  const checks = { result: "fail", spf: "fail", dkim: "none", dmarc: "reject" } as const;
  const events: HistoryEvent[] = [
    {
      at: AT,
      kind: "received",
      actor_kind: "system",
      actor: "instance",
      evidence: { status: "held", via: "smtp", authentication: checks },
    },
    { at: AT, kind: "held", actor_kind: "system", actor: "instance", evidence: { reason } },
    {
      at: "2026-12-23T17:04:00Z",
      kind: "released",
      actor_kind: "person",
      actor: "ana@example.com",
      evidence: { reason, note: "Tiago confirmed it by phone" },
    },
  ];
  const released: Message = {
    ...received,
    authentication: checks,
    held_reason: reason,
    decided_at: "2026-12-23T17:04:00Z",
    decided_by: "ana@example.com",
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [released] };
  replies["GET /v1/messages/msg_1/history"] = page(...events);
  open("/threads/thr_1");
  await screen.findByText("Two glasses are broken.");
  expect(calls.some((c) => c.route === "GET /v1/messages/msg_1/history")).toBe(false);
  press(/Details/);
  const history = await screen.findByRole("list", { name: "History" });
  const items = within(history)
    .getAllByRole("listitem")
    .map((item) => item.textContent ?? "");
  expect(items).toHaveLength(3);
  expect(items[0]).toMatch(/^ReceivedInstance\d{4}-\d\d-\d\d \d\d:\d\d$/);
  expect(items[1]).toMatch(/^HeldInstance.*asks receivers not to trust such mail$/);
  expect(items[2]).toMatch(/^Releasedana@example.com.*Tiago confirmed it by phone$/);
  expect(screen.getAllByText("SPF fail, DKIM none, DMARC policy reject")).toHaveLength(1);
  for (const label of ["Received", "Held", "Released", "Decided by"])
    expect(screen.queryByText(label, { selector: "dt" })).toBeNull();
});

test("a message says what was removed from it and what its files are", async () => {
  const swept: Message = {
    ...received,
    hidden_text: true,
    warnings: [{ check: "hidden_text", detail: "it had text that a person would not see" }],
    removed_characters: 1,
    attachments: [
      { index: 0, filename: "terms.txt", content_type: "text/plain", size: 900 },
      {
        index: 1,
        filename: "offer.txt",
        content_type: "text/plain",
        detected_type: "text/html",
        size: 900,
      },
    ],
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [swept] };
  open("/threads/thr_1");
  expect(await screen.findByText(/This mail hides text from people/)).toBeTruthy();
  const files = within(screen.getByRole("list", { name: "Files" })).getAllByRole("listitem");
  expect(files.map((file) => file.textContent)).toEqual([
    "terms.txt900 B",
    "offer.txt900 BContains HTML",
  ]);
  press(/Details/);
  expect(screen.getByText("1 invisible character")).toBeTruthy();
});

test("the HTML of a message stays in a frame without scripts or the session", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [{ ...received, has_html: true }] };
  open("/threads/thr_1");
  fireEvent.click(await screen.findByText("HTML"));
  const frame = await screen.findByTitle("HTML of Order 4821");
  expect(frame.getAttribute("sandbox")).toBe("");
  expect(frame.getAttribute("src")).toBe("/v1/messages/msg_1/html");
});

test("a new inbox opens at its page", async () => {
  replies["POST /v1/inboxes"] = inbox;
  const router = open("/inboxes");
  await screen.findByRole("link", { name: /support@inbox.example.com/ });
  press("Create inbox");
  type(/^Address/, "support");
  fireEvent.click(
    within(await screen.findByRole("dialog")).getByRole("button", { name: "Create inbox" }),
  );
  await waitFor(() =>
    expect(router.state.location.pathname).toBe("/inboxes/support%40inbox.example.com"),
  );
  expect(bodyOf("POST /v1/inboxes")).toEqual({ address: "support@inbox.example.com" });
});

test("a form says in the words of the console what a field lacks, at the field", async () => {
  replies["GET /v1/webhooks"] = page();
  open("/inboxes");
  await screen.findByRole("link", { name: /support@inbox.example.com/ });
  press("Create inbox");
  const dialog = await screen.findByRole("dialog");
  const address = within(dialog).getByLabelText<HTMLInputElement>("Address (optional)");
  expect(address.placeholder).toBe("");
  expect(within(dialog).getByLabelText("Sender name (optional)")).toBeTruthy();
  fireEvent.click(within(dialog).getByRole("button", { name: "About Address" }));
  expect(await screen.findAllByText("Leave it empty for a random address.")).toHaveLength(2);
  fireEvent.change(address, { target: { value: "sup port" } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Create inbox" }));
  expect(
    await within(dialog).findByText("Use letters, digits, dots, hyphens and underscores."),
  ).toBeTruthy();
  expect(document.activeElement).toBe(address);
  expect(bodyOf("POST /v1/inboxes")).toBeUndefined();
  cleanup();
  open("/webhooks");
  fireEvent.click(await screen.findByRole("button", { name: "Create webhook" }));
  const webhook = await screen.findByRole("dialog");
  fireEvent.click(within(webhook).getByRole("button", { name: "Create webhook" }));
  expect(await within(webhook).findByText("Fill this in.")).toBeTruthy();
  type("URL", "https://example.com/hooks");
  fireEvent.click(within(webhook).getByLabelText("A message arrived"));
  fireEvent.click(within(webhook).getByRole("button", { name: "Create webhook" }));
  expect(await within(webhook).findByText("Choose an event.")).toBeTruthy();
  expect(bodyOf("POST /v1/webhooks")).toBeUndefined();
  fireEvent.keyDown(webhook, { key: "Escape" });
  fireEvent.click(await screen.findByRole("button", { name: "Connect program" }));
  const program = await screen.findByRole("dialog", { name: "Connect screening program" });
  type("URL", "https://example.com/screen");
  type(/^Time to answer/, "11");
  fireEvent.click(within(program).getByRole("button", { name: "Connect program" }));
  expect(await within(program).findByText("Use 1 to 10 seconds.")).toBeTruthy();
  expect(bodyOf("PUT /v1/screening")).toBeUndefined();
});

test("the list of inboxes says what waits in each, and a click beside the address opens it", async () => {
  replies["GET /v1/inboxes"] = page(
    { ...inbox, waiting_approval: 2 },
    { ...inbox, id: "inb_2", address: "quiet@inbox.example.com", held: 0, waiting_approval: 0 },
  );
  const router = open("/inboxes");
  const link = await screen.findByRole("link", { name: "support@inbox.example.com" });
  const [busy, quiet] = screen.getAllByRole("row").slice(1) as HTMLElement[];
  expect(within(busy as HTMLElement).getAllByText("2 to approve, 1 held")).toHaveLength(2);
  expect((quiet as HTMLElement).textContent).not.toMatch(/approve|held/);
  fireEvent.click(link.closest("tr")?.lastElementChild as HTMLElement);
  await waitFor(() =>
    expect(router.state.location.pathname).toBe("/inboxes/support%40inbox.example.com"),
  );
});

test("a table with no rows says so inside its frame", async () => {
  open("/keys");
  const table = await screen.findByRole("table", { name: "API keys" });
  expect(await within(table).findByText("No API keys yet.")).toBeTruthy();
  expect(within(table).getAllByRole("columnheader")).toHaveLength(6);
});

test("the appearance changes in Settings, and one hint says where the rest is set", async () => {
  open("/settings");
  fireEvent.click(await screen.findByLabelText("Dark"));
  expect(document.documentElement.dataset.theme).toBe("dark");
  expect(localStorage.getItem("inbox.theme")).toBe("dark");
  fireEvent.click(screen.getByLabelText("Device"));
  expect(document.documentElement.dataset.theme).toBeUndefined();
  expect(screen.queryByRole("button", { name: "About Hostname" })).toBeNull();
  press("About Instance");
  expect(await screen.findByText("Environment variables set these.")).toBeTruthy();
});

test("the instance searches inboxes and gives them in pages", async () => {
  replies["GET /v1/inboxes"] = (request: Request) => {
    const { searchParams } = new URL(request.url);
    if (searchParams.get("q")) return page();
    return searchParams.get("cursor")
      ? page({ ...inbox, id: "inb_2", address: "z@inbox.example.com" })
      : { ...page(inbox), next_cursor: inbox.address };
  };
  open("/inboxes");
  await screen.findByRole("link", { name: /support@inbox.example.com/ });
  press(/Show more/);
  expect(await screen.findByRole("link", { name: /z@inbox.example.com/ })).toBeTruthy();
  type("Search address or name", "nobody");
  expect(await screen.findByText('No inbox matches "nobody".')).toBeTruthy();
});

test("a webhook is changed without a new secret", async () => {
  const webhook = {
    id: "whk_1",
    url: "https://example.com/a",
    events: ["message.received"],
    inboxes: [],
    created_at: AT,
  };
  replies["GET /v1/webhooks"] = page(webhook);
  replies["PATCH /v1/webhooks/whk_1"] = webhook;
  open("/webhooks");
  const actions = await screen.findByRole("button", { name: /^Actions for/ });
  fireEvent.click(actions);
  fireEvent.click(await screen.findByRole("menuitem", { name: "Edit" }));
  await screen.findByRole("dialog");
  type("URL", "https://example.com/b");
  press("Save webhook");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/webhooks/whk_1")).toEqual({
      url: "https://example.com/b",
      events: ["message.received"],
      inboxes: [],
      originals: false,
    }),
  );
});

test("a webhook gets masked mail until a person sends it originals", async () => {
  const webhook = {
    id: "whk_1",
    url: "https://example.com/a",
    events: ["message.received"],
    inboxes: [],
    created_at: AT,
    originals: false,
  };
  replies["GET /v1/webhooks"] = page(webhook, {
    ...webhook,
    id: "whk_2",
    url: "https://example.com/b",
    originals: true,
  });
  replies["POST /v1/webhooks"] = { ...webhook, id: "whk_3", secret: "whsec_test" };
  open("/webhooks");
  await screen.findByText("https://example.com/b");
  const [, first, second] = screen.getAllByRole("row");
  expect(first?.textContent).not.toContain("Sends what inboxes mask");
  expect(second?.textContent).toContain("Sends what inboxes mask");
  press("Create webhook");
  const dialog = within(await screen.findByRole("dialog"));
  type("URL", "https://example.com/c");
  fireEvent.click(dialog.getByLabelText("Send what inboxes mask"));
  fireEvent.click(dialog.getByRole("button", { name: "Create webhook" }));
  await waitFor(() =>
    expect(bodyOf("POST /v1/webhooks")).toEqual({
      url: "https://example.com/c",
      events: ["message.received"],
      inboxes: [],
      originals: true,
    }),
  );
});

test("a webhook the instance stopped says why and is turned on again", async () => {
  const webhook = {
    id: "whk_1",
    url: "https://example.com/a",
    events: ["message.received"],
    inboxes: [],
    created_at: AT,
    status: "stopped",
    disabled_reason: "An event failed for 34 hours",
    last_error: "the endpoint answered 503",
    failed_tries: 7,
    disabled_at: AT,
    waiting_events: 3,
  };
  replies["GET /v1/webhooks"] = page(webhook);
  replies["PATCH /v1/webhooks/whk_1"] = { ...webhook, status: "on" };
  open("/webhooks");
  const alert = (await screen.findByText("https://example.com/a stopped receiving events")).closest(
    '[role="status"]',
  ) as HTMLElement;
  expect(alert.textContent).toContain(
    "An event failed for 34 hours. The endpoint answered 503. 7 tries failed. It stopped ",
  );
  expect(alert.textContent).toContain("3 events wait for it.");
  expect(screen.getByRole("table").textContent).toContain("Stopped");
  fireEvent.click(within(alert).getByRole("button", { name: "Turn on" }));
  await waitFor(() => expect(bodyOf("PATCH /v1/webhooks/whk_1")).toEqual({ enabled: true }));
});

test("an administrator connects a screening program and gets its secret once", async () => {
  const set = { ...screening, url: "https://example.com/screen", unanswered: "hold", timeout: 3 };
  replies["GET /v1/webhooks"] = page();
  replies["PUT /v1/screening"] = () => {
    replies["GET /v1/screening"] = set;
    return { ...set, secret: "whsec_new" };
  };
  open("/webhooks");
  fireEvent.click(await screen.findByRole("button", { name: "Connect program" }));
  const dialog = within(await screen.findByRole("dialog"));
  type("URL", " https://example.com/screen ");
  type("Time to answer", "3");
  fireEvent.click(dialog.getByLabelText(/Hold the message/));
  fireEvent.click(dialog.getByRole("button", { name: "Connect program" }));
  expect(await screen.findByText("whsec_new")).toBeTruthy();
  expect(bodyOf("PUT /v1/screening")).toEqual({
    url: "https://example.com/screen",
    inboxes: [],
    timeout: 3,
    unanswered: "hold",
    shadow: false,
  });
  expect(await screen.findByText("The message is held")).toBeTruthy();
  expect(screen.queryByText("Last answer")).toBeNull();
});

test("a screening program that does not answer says so, and is revoked after a question", async () => {
  const set = { ...screening, url: "https://example.com/screen", shadow: true };
  const last = { action: "unanswered", at: AT, seconds: 5, problem: "the endpoint answered 503" };
  replies["GET /v1/webhooks"] = page();
  replies["GET /v1/screening"] = set;
  replies["POST /v1/screening/test"] = () => {
    replies["GET /v1/screening"] = { ...set, last };
    return last;
  };
  replies["DELETE /v1/screening"] = () => {
    replies["GET /v1/screening"] = screening;
    return {};
  };
  open("/webhooks");
  expect(await screen.findByText(/Only watches/)).toBeTruthy();
  press("Actions for the screening program");
  fireEvent.click(await screen.findByRole("menuitem", { name: "Send test question" }));
  expect(await screen.findByText("No answer")).toBeTruthy();
  expect(screen.getByText("the endpoint answered 503")).toBeTruthy();
  expect(await screen.findAllByText("The program did not answer")).not.toHaveLength(0);
  press("Actions for the screening program");
  fireEvent.click(await screen.findByRole("menuitem", { name: "Revoke" }));
  fireEvent.click(await screen.findByRole("button", { name: "Revoke program" }));
  expect(await screen.findByRole("button", { name: "Connect program" })).toBeTruthy();
  expect(screen.getByText("No screening program.")).toBeTruthy();
});

test("a message says what the services outside said of it, each by its name", async () => {
  const held: Message = {
    ...received,
    status: "held",
    reason: "Held by the screening program",
    held_reason: "Held by the screening program",
    listed_by: ["list.example"],
    virus: "Sample-1",
    warnings: [
      {
        check: "block_list",
        detail: "the server that sent it is on a block list: list.example",
      },
      { check: "virus", detail: "the virus scanner found Sample-1 in it" },
    ],
    not_scanned: "the scanner was busy",
    screened: true,
    screening: { action: "hold", note: "Asks for a refund", holds: true },
  };
  const evidence = { listed_by: held.listed_by, screening: held.screening };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [held] };
  replies["GET /v1/messages/msg_1/history"] = page<HistoryEvent>({
    at: AT,
    kind: "received",
    actor: "",
    actor_kind: "system",
    evidence,
  });
  open("/threads/thr_1");
  expect(await screen.findByText("The screening program wrote:")).toBeTruthy();
  expect(screen.getByText("Asks for a refund")).toBeTruthy();
  expect(
    screen.getByText("The server that sent it is on a block list: list.example."),
  ).toBeTruthy();
  expect(screen.getByText("The virus scanner found Sample-1 in it.")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: /^to support/ }));
  expect(await screen.findByText("Did not look: the scanner was busy")).toBeTruthy();
  expect(await screen.findByText("On a block list: list.example")).toBeTruthy();
  expect(screen.getByText("Screening program: Held it")).toBeTruthy();
});

test("a key that only reports returned mail comes with the call it makes", async () => {
  const key = { id: "key_1", name: "SES", access: "returns", inboxes: [], hint: "abcd" };
  replies["POST /v1/keys"] = { ...key, secret: "ibx_test", limits: {}, created_at: AT };
  open("/keys");
  await screen.findByText("No API keys yet.");
  press("Create key");
  await screen.findByRole("dialog");
  type("Name", "SES");
  fireEvent.click(screen.getByLabelText(/Report returned mail/));
  expect(screen.queryByText("Limits")).toBeNull();
  press("Create key");
  expect(await screen.findByText(/\/v1\/returns/)).toBeTruthy();
  expect(bodyOf("POST /v1/keys")).toEqual({ name: "SES", access: "returns", inboxes: [] });
});

test("the rules of an inbox are saved as the API takes them", async () => {
  replies["PATCH /v1/inboxes/inb_1"] = { ...inbox, trusted: ["example.org"] };
  open("/inboxes/support@inbox.example.com?tab=rules");
  fireEvent.click(await screen.findByLabelText(/Answers and trusted recipients/));
  expect(screen.getAllByText(/\*\.example\.com covers subdomains/)).toHaveLength(2);
  type(/^Trusted/, "example.org\n\n tiago@example.org, ");
  press("Save rules");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/inboxes/inb_1")).toEqual({
      name: "Support",
      send_policy: "replies",
      receive_policy: "anyone",
      hold_warnings: false,
      trusted: ["example.org", "tiago@example.org"],
      daily_limit: 100,
      practice: false,
      redactions: { kinds: [], patterns: [], unmasked_files: false },
      outgoing: { ...inbox.outgoing, label: { when: "unattended", text: "" } },
      incoming: inbox.incoming,
    }),
  );
});

test("leaving the rules with a change asks first, and a refusal shows at its field", async () => {
  replies["PATCH /v1/inboxes/inb_1"] = () =>
    problem(422, "invalid", "trusted: not-an-address is neither an address nor a domain");
  const router = open("/inboxes/support@inbox.example.com?tab=rules");
  const save = await screen.findByRole("button", { name: "Save rules" });
  expect(save).toHaveProperty("disabled", true);
  const field = screen.getByLabelText(/^Trusted addresses and domains/);
  fireEvent.change(field, { target: { value: "not-an-address" } });
  expect(save).toHaveProperty("disabled", false);
  void router.navigate({ to: "/settings" });
  const asks = await screen.findByRole("dialog", { name: "Leave without saving?" });
  fireEvent.click(within(asks).getByRole("button", { name: "Stay" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(router.state.location.pathname).toContain("/inboxes/");
  press("Save rules");
  expect(
    await screen.findByText("Not-an-address is neither an address nor a domain."),
  ).toBeTruthy();
  expect(screen.queryByText("The rules were not saved.")).toBeNull();
  expect(document.activeElement).toBe(field);
  void router.navigate({ to: "/settings" });
  const again = await screen.findByRole("dialog", { name: "Leave without saving?" });
  fireEvent.click(within(again).getByRole("button", { name: "Leave" }));
  await waitFor(() => expect(router.state.location.pathname).toBe("/settings"));
});

test("what waits under every rule is a rule of an inbox that sends without a person", async () => {
  replies["PATCH /v1/inboxes/inb_1"] = {
    ...inbox,
    send_policy: "replies",
    outgoing: { ...inbox.outgoing, links: ["docs.example.com"], words: ["Heron"] },
  };
  open("/inboxes/support@inbox.example.com?tab=rules");
  await screen.findByLabelText(/^Trusted/);
  expect(screen.queryByLabelText(/^Sites that links may go to/)).toBeNull();
  fireEvent.click(screen.getByLabelText(/Answers and trusted recipients/));
  fireEvent.click(screen.getByLabelText(/^CNPJs/));
  fireEvent.click(
    within(screen.getByRole("group", { name: /^Also needs approval/ })).getByLabelText("IBANs"),
  );
  fireEvent.click(screen.getByLabelText("Mail started after unverified mail"));
  fireEvent.click(screen.getByLabelText("Answers may have new links, files and invitations"));
  type(/^Sites that links may go to/, "Docs.example.com\n\n");
  type(/^Words that need approval/, " Heron \n");
  press("Save rules");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/inboxes/inb_1")).toMatchObject({
      outgoing: {
        links: ["Docs.example.com"],
        answers_carry: true,
        after_reading: "off",
        kinds: ["card", "cpf", "contacts", "cnpj"],
        words: ["Heron"],
      },
    }),
  );
  await waitFor(() =>
    expect(screen.getByLabelText(/^Sites that links may go to/)).toHaveProperty(
      "value",
      "docs.example.com",
    ),
  );
});

test("the rules show what a message says of the agent that wrote it", async () => {
  const text = "An assistant of the shop wrote this.";
  replies["PATCH /v1/inboxes/inb_1"] = {
    ...inbox,
    outgoing: { ...inbox.outgoing, label: { when: "always", text } },
  };
  open("/inboxes/support@inbox.example.com?tab=rules");
  const words = await screen.findByLabelText<HTMLInputElement>(/^In your own words/);
  expect(words.placeholder).toBe(
    "This message was written by an AI agent and approved by a person at Support.",
  );
  type("Sender name", "Shop.example.");
  expect(words.placeholder).toContain("by a person at support@inbox.example.com.");
  type("Sender name", "Shop Inc.");
  fireEvent.click(screen.getByLabelText(/^In everything agents write/));
  fireEvent.click(screen.getByLabelText(/^To anyone/));
  expect(words.placeholder).toContain("sent by an AI agent on behalf of Shop Inc.");
  type(/^In your own words/, `${text} `);
  press("Save rules");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/inboxes/inb_1")).toMatchObject({
      outgoing: { label: { when: "always", text: `${text} ` } },
    }),
  );
  await waitFor(() => expect(words.value).toBe(text));
  fireEvent.click(screen.getByLabelText(/^Never/));
  await waitFor(() => expect(words.closest("[inert]")).toBeTruthy());
});

test("who approves reads the line that says that an agent wrote it", async () => {
  const label = "This message was written by an AI agent and approved by a person at Support.";
  const text = `${label}\n\nI sent two new ones.`;
  replies["GET /v1/threads/thr_1"] = {
    id: "thr_1",
    data: [{ ...waiting, label, text, html_left_out: true }],
  };
  open("/threads/thr_1");
  expect(await screen.findByText(/Its HTML was left out/)).toBeTruthy();
  expect(screen.getByText(label)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: /Details/ }));
  expect(await screen.findByText("AI label")).toBeTruthy();
});

const looked: Message = {
  ...waiting,
  attachments: [{ index: 0, filename: "terms.pdf", content_type: "application/pdf", size: 900 }],
  review: {
    recipients: [
      { address: "tiago@example.org", field: "to", relation: "writer" },
      { address: "bia@new.example", field: "to", relation: "new" },
      { address: "rui@example.org", field: "bcc", relation: "known", trusted: true },
    ],
    links: [
      {
        url: "https://collect.example/p.png?d=482913",
        site: "collect.example",
        origin: "new",
        loads: true,
        doubt: "with values after its ?",
      },
      { url: "https://example.org/order", site: "example.org", origin: "thread" },
    ],
    files: [{ index: 0, sha256: "00", received: { id: "msg_9", thread_id: "thr_9" } }],
    read: [{ id: "msg_8", thread_id: "thr_8", from: "promo@shop.example" }],
    findings: [
      { check: "send_policy", detail: "This starts a conversation with bia@new.example" },
      { check: "remote_content", detail: "This message has content that mail programs load" },
      { check: "forwarded_file", detail: "This message has a file that arrived in this inbox" },
    ],
    sensitive: true,
    digest: "d1",
  },
};

test("who approves sees who gets a message and what is in it before its words, and approves that", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [looked] };
  replies["GET /v1/account"] = { email: instance.email, role: "admin", passkeys: [], sessions: 1 };
  wantsProof("POST /v1/messages/msg_2/approve", { ...looked, status: "queued" });
  open("/threads/thr_1");
  const found = await screen.findByLabelText("What the instance found");
  const rows = within(found)
    .getAllByRole("listitem")
    .map((row) => row.textContent);
  expect(rows).toEqual([
    "bia@new.exampleNew to this inbox",
    "tiago@example.org",
    "rui@example.org",
    "collect.examplehttps://collect.example/p.png?d=482913Loads when the message opensCarries data in its address",
    "example.org",
    "terms.pdfArrived in this inboxShow",
    "promo@shop.exampleUnverified senderShow",
  ]);
  expect(within(found).getByText("Agent read")).toBeTruthy();
  for (const show of within(found).getAllByRole("link", { name: "Show" }))
    expect(show.getAttribute("href")).toMatch(/^\/threads\/thr_[89]#msg_[89]$/);
  expect(within(found).queryByRole("link", { name: /collect/ })).toBeNull();
  expect(screen.getByText("This starts a conversation with bia@new.example")).toBeTruthy();
  expect(screen.queryByText(/content that mail programs load/)).toBeNull();
  const words = screen.getByText("I sent two new ones.");
  expect(found.compareDocumentPosition(words) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  press("Approve and send");
  await screen.findByRole("dialog", { name: "Confirm it is you" });
  type("Password", "correct horse battery");
  press("Continue");
  expect(await screen.findByText("Sending to tiago@example.org")).toBeTruthy();
  expect(bodyOf("POST /v1/messages/msg_2/approve")).toEqual({ digest: "d1" });
});

test("a long list of recipients shows the new ones first, and the rest when asked", async () => {
  const recipients: NonNullable<Message["review"]>["recipients"] = [1, 2, 3, 4, 5, 6, 7, 8].map(
    (n) => ({
      address: `p${n}@example.org`,
      field: "to",
      relation: n === 8 ? "new" : "known",
    }),
  );
  replies["GET /v1/threads/thr_1"] = {
    id: "thr_1",
    data: [{ ...waiting, review: { recipients } }],
  };
  open("/threads/thr_1");
  const found = await screen.findByLabelText("What the instance found");
  const lines = () => within(found).getAllByRole("listitem");
  expect(lines().map((line) => line.textContent)).toEqual([
    "p8@example.orgNew to this inbox",
    "p1@example.org, p2@example.org, p3@example.org, p4@example.org",
  ]);
  press("Show 3 more recipients");
  expect(lines()[1]?.textContent).toMatch(/^p1@example.org, .*, p7@example.org$/);
});

test("a person is told once what they are about to send", async () => {
  replies["POST /v1/messages/check"] = {
    findings: [{ check: "personal_data", detail: "This message has a card number" }],
  };
  replies["POST /v1/messages"] = { ...waiting, status: "queued" };
  open("/inboxes/support@inbox.example.com");
  fireEvent.click(await screen.findByRole("button", { name: "Compose" }));
  type("To", "tiago@example.org");
  type("Subject", "Order 4821");
  type("Message", "Charge 4111 1111 1111 1111.");
  press("Send message");
  expect(await screen.findByText("This message has a card number")).toBeTruthy();
  expect(bodyOf("POST /v1/messages")).toBeUndefined();
  type("Message", "Charge 4111 1111 1111 1111 today.");
  expect(screen.queryByText("This message has a card number")).toBeNull();
  press("Send message");
  await screen.findByText("This message has a card number");
  const fields = screen.getByLabelText("Message");
  const warning = screen.getByText("This message has a card number");
  expect(fields.compareDocumentPosition(warning) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  press("Send anyway");
  await new Promise((done) => setTimeout(done, 100));
  expect(bodyOf("POST /v1/messages")).toBeUndefined();
  await new Promise((done) => setTimeout(done, 600));
  press("Send anyway");
  await waitFor(() =>
    expect(bodyOf("POST /v1/messages")).toMatchObject({
      text: "Charge 4111 1111 1111 1111 today.",
    }),
  );
});

test("Sending says what came back, lets a paused agent send, and lists who gets no mail", async () => {
  replies["GET /v1/sending"] = ses;
  replies["GET /v1/sending/health"] = {
    returns: { hard: 3, disabled: 0, complaints: 1, refusals: 0 },
    pauses: [
      { kind: "actor", subject: "agt_1", name: "Claude Code", reason: "Three came back", at: AT },
    ],
  };
  replies["GET /v1/suppressions"] = page({
    address: "gone@example.org",
    reason: "bounce",
    detail: "550 5.1.1 No such user",
    created_by: "instance",
    created_at: AT,
  });
  replies["DELETE /v1/sending/pauses/actor/agt_1"] = () => new Response(null, { status: 204 });
  replies["DELETE /v1/suppressions/gone%40example.org"] = () => new Response(null, { status: 204 });
  replies["POST /v1/suppressions"] = () =>
    problem(409, "already_suppressed", "ana@example.org gets no mail already");
  open("/sending");
  expect(await screen.findByText(/sends nothing without a person/)).toBeTruthy();
  press("Let it send");
  expect(await screen.findAllByText("Claude Code sends again")).not.toHaveLength(0);
  const why = (await screen.findAllByText("Does not exist"))[0] as HTMLElement;
  expect(why.title).toBe("");
  fireEvent.keyDown(document.body, { key: "Tab" });
  fireEvent.focus(why);
  expect(await screen.findByText("550 5.1.1 No such user")).toBeTruthy();
  expect(screen.getByRole("heading", { name: "Suppressed addresses" })).toBeTruthy();
  press("Allow gone@example.org again");
  expect(await screen.findAllByText("gone@example.org gets mail again")).not.toHaveLength(0);
  press("Suppress an address");
  const dialog = await screen.findByRole("dialog", { name: "Suppress an address" });
  type("Address", "ana@example.org");
  fireEvent.submit(dialog.querySelector("form") as HTMLFormElement);
  expect(await screen.findByText("ana@example.org gets no mail already.")).toBeTruthy();
});

test("Sending warns before Google counts a domain as a bulk sender", async () => {
  replies["GET /v1/sending"] = ses;
  replies["GET /v1/sending/health"] = {
    returns: { hard: 0, disabled: 0, complaints: 0, refusals: 0 },
    pauses: [],
    gmail: [
      { domain: "example.com", messages: 4120, limit: 5000, near: true },
      { domain: "example.net", messages: 12, limit: 5000, near: false },
    ],
  };
  replies["GET /v1/suppressions"] = page();
  open("/sending");
  const title = await screen.findByText("example.com sent 4,120 messages to Gmail in 24 hours");
  expect(title.closest("[role=status]")?.textContent).toContain(
    "Past about 5,000, Google treats it as a bulk sender for good",
  );
  expect(screen.queryByText(/example\.net sent/)).toBeNull();
});

test("practice and what is masked for agents are rules of the inbox", async () => {
  replies["PATCH /v1/inboxes/inb_1"] = {
    ...inbox,
    practice: true,
    redactions: { kinds: ["card"], patterns: ["ACC-*"] },
  };
  open("/inboxes/support@inbox.example.com?tab=rules");
  fireEvent.click(await screen.findByLabelText("Keep everything agents write in Practice"));
  fireEvent.click(screen.getByLabelText("Card numbers"));
  fireEvent.click(screen.getByLabelText("Codes of unverified senders"));
  type(/^Words to mask/, " Project Heron \n\nACC-*");
  press("Save rules");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/inboxes/inb_1")).toMatchObject({
      practice: true,
      redactions: { kinds: ["card", "code"], patterns: ["Project Heron", "ACC-*"] },
    }),
  );
  expect(screen.queryByRole("link", { name: "Practice" })).toBeNull();
});

test("a person says which mail always waits, and which codes agents read", async () => {
  replies["PATCH /v1/inboxes/inb_1"] = {
    ...inbox,
    incoming: { hold_account_mail: false, hold_senders: ["bank.example.org"] },
  };
  open("/inboxes/support@inbox.example.com?tab=rules");
  fireEvent.click(await screen.findByLabelText("Mail that can take over an account"));
  type(/^Hold mail from/, "Bank.example.org\n");
  fireEvent.click(screen.getByLabelText("Codes that no agent waits for"));
  press("Save rules");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/inboxes/inb_1")).toMatchObject({
      incoming: { hold_account_mail: false, hold_senders: ["Bank.example.org"] },
      redactions: { kinds: ["unexpected_code"] },
    }),
  );
  await waitFor(() =>
    expect(screen.getByLabelText(/^Hold mail from/)).toHaveProperty("value", "bank.example.org"),
  );
});

test("mail with a warning is held by a rule, and files that cannot be masked are one while something is", async () => {
  replies["PATCH /v1/inboxes/inb_1"] = {
    ...inbox,
    hold_warnings: true,
    redactions: { kinds: ["card"], patterns: [], unmasked_files: true },
  };
  open("/inboxes/support@inbox.example.com?tab=rules");
  fireEvent.click(await screen.findByLabelText(/^Mail with a warning/));
  expect(screen.queryByLabelText("Agents get files that cannot be masked")).toBeNull();
  fireEvent.click(screen.getByLabelText("Card numbers"));
  fireEvent.click(screen.getByLabelText("Agents get files that cannot be masked"));
  press("Save rules");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/inboxes/inb_1")).toMatchObject({
      hold_warnings: true,
      redactions: { kinds: ["card"], patterns: [], unmasked_files: true },
    }),
  );
});

test("an inbox in practice says so, and lists what would have happened to each message", async () => {
  replies["GET /v1/inboxes/support%40inbox.example.com"] = {
    ...inbox,
    practice: true,
    practice_messages: 2,
  };
  const kept = { ...summary(waiting), status: "practice" as const };
  replies["GET /v1/messages"] = page(
    { ...kept, id: "msg_3", would_have: "waited" },
    { ...kept, id: "msg_4", would_have: "sent" },
  );
  replies["GET /v1/threads/thr_1"] = {
    id: "thr_1",
    data: [
      received,
      {
        ...waiting,
        id: "msg_3",
        status: "practice",
        would_have: "waited",
        reason: "Claude Code reached its limit of 3 messages in 24 hours",
      },
    ],
  };
  open("/inboxes/support@inbox.example.com?tab=practice");
  expect(await screen.findByText("Would have waited")).toBeTruthy();
  expect(screen.getByText("Would have been sent")).toBeTruthy();
  expect(calls.find((c) => c.route === "GET /v1/messages")?.url.searchParams.get("status")).toBe(
    "practice",
  );
  expect(screen.getAllByRole("link", { name: "Practice" }).length).toBe(2);
  fireEvent.click(screen.getByText("Would have waited"));
  expect(
    await screen.findByText(
      "Written in practice, so it did not leave. It would have waited: Claude Code reached its limit of 3 messages in 24 hours",
    ),
  ).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
});

test("a key gets limits where it is created, and none on what it writes when it only reads", async () => {
  const key = {
    id: "key_1",
    name: "Outreach",
    access: "send",
    hint: "abcd",
    inboxes: [],
    limits: { daily_messages: 20, recipient_domains: ["example.org"] },
    usage: { messages: 3, new_recipients: 1 },
    created_at: AT,
  };
  replies["POST /v1/keys"] = { ...key, secret: "ibx_example" };
  open("/keys");
  await screen.findByText("No API keys yet.");
  press("Create key");
  type(/^Name/, "Outreach");
  expect(screen.queryByLabelText(/^Messages a day/)).toBeNull();
  fireEvent.click(screen.getByLabelText("Limit what it writes"));
  type(/^Messages a day/, "20");
  type(/^Recipient domains/, "example.org");
  fireEvent.click(screen.getByLabelText(/^Read(?! and)/));
  expect(screen.queryByLabelText("Limit what it writes")).toBeNull();
  fireEvent.click(screen.getByLabelText("Limit what it reads"));
  fireEvent.click(screen.getByLabelText(/^Facts only/));
  fireEvent.click(screen.getByLabelText(/^Read and send/));
  fireEvent.click(
    within(await screen.findByRole("dialog")).getByRole("button", { name: "Create key" }),
  );
  expect(await screen.findByText("ibx_example")).toBeTruthy();
  expect(bodyOf("POST /v1/keys")).toEqual({
    name: "Outreach",
    access: "send",
    inboxes: [],
    limits: { daily_messages: 20, recipient_domains: ["example.org"], reads: "facts" },
  });
});

test("a key shows what it wrote against its limits, and a person changes them", async () => {
  const key = {
    id: "key_1",
    name: "Outreach",
    access: "send",
    hint: "abcd",
    inboxes: [],
    limits: { daily_messages: 20, recipient_domains: ["example.org"] },
    usage: { messages: 3, new_recipients: 1 },
    created_at: AT,
  };
  replies["GET /v1/keys"] = page(key, { ...key, id: "key_2", name: "Reader", access: "read" });
  replies["PATCH /v1/keys/key_1"] = key;
  open("/keys");
  expect(
    await screen.findAllByText("3 of 20 messages in 24 hours, only to example.org"),
  ).not.toHaveLength(0);
  press("Actions for Outreach");
  fireEvent.click(await screen.findByRole("menuitem", { name: "Limits" }));
  await screen.findByRole("dialog");
  type(/^Messages a day/, "");
  type(/^New recipients a day/, "5");
  fireEvent.click(screen.getByLabelText(/^Text only/));
  press("Save limits");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/keys/key_1")).toEqual({
      limits: { daily_new_recipients: 5, recipient_domains: ["example.org"], reads: "text" },
    }),
  );
});

test("notices go to the address a person sets, and stop without one", async () => {
  replies["PATCH /v1/instance"] = { ...instance, notice_address: "ana@example.com" };
  open("/settings");
  await screen.findByLabelText("Email the instance's notices to");
  expect(screen.getByRole("button", { name: "Save" })).toHaveProperty("disabled", true);
  type("Email the instance's notices to", " ana@example.com ");
  press("Save");
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/instance")).toEqual({ notice_address: "ana@example.com" }),
  );
  expect(await screen.findByText("Notices go to ana@example.com")).toBeTruthy();
});

test("without sending, the notices have no address to enter and lead to Sending", async () => {
  replies["GET /v1/instance"] = { ...instance, sending: "off", relay: undefined };
  open("/settings");
  const link = await screen.findByRole("link", { name: "Set up sending" });
  expect(link.getAttribute("href")).toBe("/sending");
  expect(link.parentElement?.textContent).toContain("Nobody");
  expect(screen.queryByLabelText("Email the instance's notices to")).toBeNull();
});

test("a new key is shown once, with a call to make", async () => {
  replies["POST /v1/keys"] = {
    id: "key_1",
    name: "CI",
    access: "send",
    hint: "abcd",
    inboxes: [],
    created_at: AT,
    secret: "ibx_example",
  };
  open("/keys");
  await screen.findByText("No API keys yet.");
  press("Create key");
  type(/^Name/, "CI");
  fireEvent.click(
    within(await screen.findByRole("dialog")).getByRole("button", { name: "Create key" }),
  );
  expect(await screen.findByText("ibx_example")).toBeTruthy();
  expect(screen.getByText(/wait\?timeout=60/)).toBeTruthy();
  expect(bodyOf("POST /v1/keys")).toEqual({ name: "CI", access: "send", inboxes: [] });
});

const CONSENT =
  "/authorize?client_id=cli_1&redirect_uri=http%3A%2F%2F127.0.0.1%3A9%2Fcb&code_challenge=x&code_challenge_method=S256&state=s";

test("an agent gets the access a person chose", async () => {
  const assign = vi.fn();
  vi.stubGlobal("location", { ...window.location, origin: window.location.origin, assign });
  replies["GET /v1/consent"] = { name: "Claude Code", host: "127.0.0.1:9" };
  replies["POST /v1/consent"] = { redirect_to: "http://127.0.0.1:9/cb?code=c&state=s" };
  open(CONSENT);
  fireEvent.click(await screen.findByLabelText(/^Read\s*Reads/));
  press("Connect");
  await waitFor(() => expect(assign).toHaveBeenCalledWith("http://127.0.0.1:9/cb?code=c&state=s"));
  expect(bodyOf("POST /v1/consent")).toEqual({
    client_id: "cli_1",
    redirect_uri: "http://127.0.0.1:9/cb",
    code_challenge: "x",
    code_challenge_method: "S256",
    state: "s",
    allow: true,
    access: "read",
    inboxes: [],
  });
});

test("an agent gets limits with its access", async () => {
  const assign = vi.fn();
  vi.stubGlobal("location", { ...window.location, origin: window.location.origin, assign });
  replies["GET /v1/consent"] = { name: "Claude Code", host: "127.0.0.1:9" };
  replies["POST /v1/consent"] = { redirect_to: "http://127.0.0.1:9/cb?code=c&state=s" };
  open(CONSENT);
  fireEvent.click(await screen.findByLabelText("Limit what it writes"));
  type(/^Messages a day/, "10");
  type(/^New recipients a day/, "0");
  press("Connect");
  await waitFor(() => expect(assign).toHaveBeenCalled());
  expect(bodyOf("POST /v1/consent")).toMatchObject({
    access: "send",
    limits: { daily_messages: 10, daily_new_recipients: 0 },
  });
});

test("a request that is wrong stays on this instance and says why", async () => {
  open("/authorize?error=invalid_request");
  expect(await screen.findByText(/without PKCE/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Connect" })).toBeNull();
});

test("a person logs in first and comes back to the consent page", async () => {
  replies["GET /v1/instance"] = () => problem(401, "unauthorized", "log in");
  replies["GET /v1/consent"] = { name: "Claude Code", host: "127.0.0.1:9" };
  replies["POST /v1/login"] = () => {
    replies["GET /v1/instance"] = instance;
    return new Response(null, { status: 204 });
  };
  const router = open(CONSENT);
  await screen.findByRole("heading", { name: "Log in" });
  type("Email", "ana@example.com");
  type("Password", "a password of the test");
  press("Log in");
  expect(await screen.findByRole("heading", { name: "Connect Claude Code?" })).toBeTruthy();
  expect(router.state.location.search).toMatchObject({ client_id: "cli_1", state: "s" });
});

test("a new instance asks for its first account, with the code of the URL", async () => {
  replies["GET /v1/state"] = { setup_required: true };
  replies["GET /v1/instance"] = () => problem(401, "unauthorized", "log in");
  replies["POST /v1/setup"] = () => problem(403, "wrong_code", "the setup code is wrong");
  open("/setup#code-of-the-log");
  await screen.findByRole("heading", { name: "Create your account" });
  type("Email", "ana@example.com");
  type(/^Password/, "a password of the test");
  press("Create account");
  expect(await screen.findByText("The setup code is wrong.")).toBeTruthy();
  expect(bodyOf("POST /v1/setup")).toMatchObject({ code: "code-of-the-log" });
  expect(screen.getByLabelText(/^Setup code/)).toHaveProperty("value", "code-of-the-log");
});

test("creating the first account ends at the inboxes, however late the instance says that it has one", async () => {
  for (let round = 0; round < 10; round += 1) {
    let made = false;
    replies["GET /v1/state"] = async () => {
      const known = { setup_required: !made };
      await new Promise((done) => setTimeout(done, round * 4));
      return known;
    };
    replies["GET /v1/instance"] = () => (made ? instance : problem(401, "unauthorized", "log in"));
    replies["POST /v1/setup"] = () => {
      made = true;
      return new Response(null, { status: 204 });
    };
    const router = open("/setup#code-of-the-log");
    await screen.findByRole("heading", { name: "Create your account" });
    expect(document.activeElement).toBe(screen.getByLabelText("Email"));
    type("Email", "ana@example.com");
    type(/^Password/, "a password of the test");
    press("Create account");
    await waitFor(() => expect(router.state.location.pathname).toBe("/inboxes"));
    const title = await screen.findByRole("heading", { name: "Inboxes" });
    await waitFor(() => expect(document.activeElement).toBe(title));
    cleanup();
  }
}, 30_000);

test("an instance with an account asks to log in, also at the setup page", async () => {
  replies["GET /v1/instance"] = () => problem(401, "unauthorized", "log in");
  const router = open("/setup#code-of-the-log");
  expect(await screen.findByRole("heading", { name: "Log in" })).toBeTruthy();
  expect(router.state.location.pathname).toBe("/login");
});

test("a narrow table keeps what a person acts on and says the rest in one line", async () => {
  replies["GET /v1/webhooks"] = page({
    id: "whk_1",
    url: "https://example.com/hooks",
    events: ["message.sent"],
    inboxes: [],
    created_at: AT,
    last_delivery: { state: "failed", attempts: 7, created_at: AT, error: "gone" },
  });
  open("/webhooks");
  await screen.findByText("https://example.com/hooks");
  const leaves = (cell: HTMLElement) => /@max-\[599px\]:hidden/.test(cell.className);
  const headers = screen.getAllByRole("columnheader");
  expect(headers.map((h) => h.textContent)).toEqual(["URL", "Inboxes", "Status", ""]);
  expect(headers.map(leaves)).toEqual([false, true, true, false]);
  const [url, , last] = screen.getAllByRole("cell");
  expect(leaves(last as HTMLElement)).toBe(true);
  const brief = within(url as HTMLElement)
    .getByText("Failed")
    .closest("div") as HTMLElement;
  expect(brief.className).toMatch(/@min-\[600px\]:hidden/);
});

const off: Sending = { mode: "off", fixed: false, has_password: false };

const ses: Sending = {
  mode: "relay",
  service: "ses",
  host: "email-smtp.eu-west-1.amazonaws.com",
  port: 587,
  security: "starttls",
  username: "AKIAEXAMPLE",
  has_password: true,
  fixed: false,
};

test("a person connects a service with only what is theirs, then tests it", async () => {
  replies["GET /v1/instance"] = { ...instance, sending: "off", relay: undefined };
  replies["GET /v1/sending"] = off;
  replies["PUT /v1/sending"] = () => {
    replies["GET /v1/sending"] = ses;
    return ses;
  };
  const router = open("/inboxes");
  fireEvent.click(await screen.findByRole("link", { name: "Sending is off" }));
  fireEvent.click(await screen.findByRole("link", { name: /Amazon SES/ }));
  fireEvent.change(await screen.findByLabelText("Region"), { target: { value: "eu-west-1" } });
  type("SMTP user name", " AKIAEXAMPLE ");
  type("SMTP password", "a secret of the test");
  expect(screen.getByRole("link", { name: /Create SMTP credentials/ }).getAttribute("href")).toBe(
    "https://eu-west-1.console.aws.amazon.com/ses/home?region=eu-west-1#/smtp",
  );
  press("Connect");
  expect(await screen.findByRole("button", { name: "Send test" })).toBeTruthy();
  expect(router.state.location.href).toBe("/sending");
  expect(bodyOf("PUT /v1/sending")).toEqual({
    mode: "relay",
    service: "ses",
    host: "email-smtp.eu-west-1.amazonaws.com",
    port: 587,
    security: "starttls",
    username: "AKIAEXAMPLE",
    password: "a secret of the test",
  });
  const sent: SendingTest = {
    to: "test+x@inbox.example.com",
    returns: true,
    reply: "Ok 0100018f",
    sent_at: new Date().toISOString(),
  };
  replies["POST /v1/sending/test"] = () => {
    replies["GET /v1/sending"] = { ...ses, test: sent };
    return sent;
  };
  press("Send test");
  expect(await screen.findByText("Amazon SES took it")).toBeTruthy();
  expect(screen.getByText("Waiting for it to come back")).toBeTruthy();
  expect(bodyOf("POST /v1/sending/test")).toEqual({ domain: "inbox.example.com" });
});

test("a refused login says why and keeps what a person typed", async () => {
  replies["GET /v1/sending"] = off;
  replies["PUT /v1/sending"] = () =>
    problem(422, "relay_refused", "smtp.resend.com: it refused the user name or the password");
  open("/sending?service=resend");
  await screen.findByLabelText("API key");
  type("API key", "wrong");
  press("Connect");
  expect(
    await screen.findByText("smtp.resend.com: it refused the user name or the password."),
  ).toBeTruthy();
  expect((screen.getByLabelText("API key") as HTMLInputElement).value).toBe("wrong");
  expect(bodyOf("PUT /v1/sending")).toMatchObject({ username: "resend", password: "wrong" });
});

test("a stored password stays with its server and goes to no other", async () => {
  replies["GET /v1/sending"] = {
    ...ses,
    service: "smtp",
    host: "smtp.example.net",
    username: "inbox",
  };
  replies["PUT /v1/sending"] = ses;
  open("/sending?service=smtp");
  const password = (await screen.findByLabelText("Password")) as HTMLInputElement;
  expect(password.required).toBe(false);
  type("Server", "smtp.example.org");
  expect((screen.getByLabelText("Password") as HTMLInputElement).required).toBe(true);
  type("Server", "smtp.example.net");
  type("Port", "2587");
  press("Connect");
  await waitFor(() => expect(bodyOf("PUT /v1/sending")).toMatchObject({ port: 2587 }));
  expect(bodyOf("PUT /v1/sending")).not.toHaveProperty("password");
});

test("what the environment sets does not change in the console", async () => {
  replies["GET /v1/sending"] = { ...ses, service: undefined, fixed: true };
  open("/sending?service=ses");
  expect(await screen.findByText("Amazon SES")).toBeTruthy();
  press("About Server");
  expect(await screen.findByText(/^INBOX_RELAY_URL sets it/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Turn off" })).toBeNull();
});

test("a test that came back says what receivers can verify", async () => {
  const sent_at = new Date().toISOString();
  replies["GET /v1/sending"] = {
    ...ses,
    test: {
      to: "test+x@inbox.example.com",
      returns: true,
      sent_at,
      arrived_at: new Date(Date.parse(sent_at) + 4000).toISOString(),
      authentication: { result: "fail", spf: "softfail", dkim: "none", dmarc: "" },
    },
  };
  open("/sending");
  expect(await screen.findByText("It came back in 4 s")).toBeTruthy();
  expect(screen.getByText("Receivers cannot verify the sender")).toBeTruthy();
  expect(screen.getByText(/SPF softfail, DKIM none/)).toBeTruthy();
});

test("a test whose signature is of the service says what to change", async () => {
  const sent_at = new Date().toISOString();
  replies["GET /v1/sending"] = {
    ...ses,
    test: {
      to: "test+x@inbox.example.com",
      returns: true,
      sent_at,
      arrived_at: sent_at,
      authentication: { result: "pass", spf: "pass", dkim: "pass", dmarc: "none" },
      warning: "The DKIM signature is of example.net and not of inbox.example.com",
    },
  };
  open("/sending");
  expect(await screen.findByText("Only SPF verifies the sender")).toBeTruthy();
  expect(screen.getByText(/signature is of example.net/)).toBeTruthy();
  expect(screen.queryByText("Receivers can verify the sender")).toBeNull();
});

const direct = {
  name: instance.hostname,
  inboxes: 1,
  main: true,
  status: "ok",
  checked_at: AT,
  records: [
    {
      name: "DMARC",
      host: "TXT _dmarc.inbox.example.com",
      expected: "v=DMARC1; p=quarantine",
      found: "v=DMARC1; p=all",
      status: "warn",
      detail: "Receivers cannot read what this record asks for",
    },
    {
      name: "DKIM",
      host: "TXT inbox._domainkey.inbox.example.com",
      expected: "v=DKIM1; k=rsa; p=OLD",
      status: "ok",
    },
  ],
  signing: { selector: "inbox" },
};

test("a person makes a new DKIM key, publishes its record, or deletes it", async () => {
  replies["GET /v1/domains"] = page(direct);
  let proved = false;
  replies["POST /v1/account/proof"] = () => {
    proved = true;
    return new Response(null, { status: 204 });
  };
  replies["POST /v1/domains/inbox.example.com/key"] = () => {
    if (!proved) return problem(403, "proof_required", "give your password");
    const made = {
      ...direct,
      signing: {
        selector: "inbox",
        next: {
          selector: "inbox-20261225",
          host: "TXT inbox-20261225._domainkey.inbox.example.com",
          value: "v=DKIM1; k=rsa; p=NEW",
          created_at: AT,
        },
      },
    };
    replies["GET /v1/domains"] = page(made);
    return made;
  };
  replies["DELETE /v1/domains/inbox.example.com/key"] = () => {
    replies["GET /v1/domains"] = page(direct);
    return new Response(null, { status: 204 });
  };
  open("/domains/inbox.example.com");
  expect(await screen.findByText("Incomplete")).toBeTruthy();
  press("Actions for the DKIM key");
  fireEvent.click(await screen.findByRole("menuitem", { name: "Make new key" }));
  fireEvent.click(await screen.findByRole("button", { name: "Make key" }));
  fireEvent.change(await screen.findByLabelText("Password"), { target: { value: "right" } });
  press("Continue");
  expect(await screen.findByText("v=DKIM1; k=rsa; p=NEW")).toBeTruthy();
  expect(screen.getByText("Waiting for DNS")).toBeTruthy();
  await waitFor(() =>
    expect(screen.queryByRole("button", { name: "Actions for the DKIM key" })).toBeNull(),
  );
  press("Actions for the new DKIM key");
  fireEvent.click(await screen.findByRole("menuitem", { name: "Delete" }));
  fireEvent.click(await screen.findByRole("button", { name: "Delete key" }));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Actions for the DKIM key" })).toBeTruthy(),
  );
  expect(calls.some((c) => c.route === "DELETE /v1/domains/inbox.example.com/key")).toBe(true);
});

test("a record whose value the instance does not know says whose it is, with nothing to copy", async () => {
  replies["GET /v1/sending"] = ses;
  replies["GET /v1/domains"] = page({
    ...direct,
    records: [
      {
        name: "Server",
        host: "A inbox.example.com",
        expected: "The address of this server",
        hint: true,
        status: "fail",
        detail: "No A or AAAA record",
      },
      {
        name: "SPF",
        host: "TXT inbox.example.com",
        expected: "Given by your sending service",
        hint: true,
        status: "ok",
      },
    ],
  });
  open("/domains/inbox.example.com");
  expect(await screen.findByText("The IP address of this server")).toBeTruthy();
  const given = await screen.findByRole("link", { name: /Given by your sending service/ });
  expect(given.getAttribute("href")).toBe(
    "https://docs.aws.amazon.com/ses/latest/dg/creating-identities.html",
  );
  expect(screen.queryByRole("button", { name: /Copy The IP address/ })).toBeNull();
  expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
});

test("what ends sending sits in a menu, away from what a person does every day", async () => {
  replies["GET /v1/sending"] = ses;
  open("/sending");
  await screen.findByRole("button", { name: "Change" });
  expect(screen.queryByRole("button", { name: "Turn off" })).toBeNull();
  press("More actions");
  fireEvent.click(await screen.findByRole("menuitem", { name: "Turn off" }));
  expect(await screen.findByRole("dialog", { name: "Turn sending off?" })).toBeTruthy();
  cleanup();
  open("/sending?service=choose");
  expect(await screen.findByRole("heading", { name: "Change the service" })).toBeTruthy();
  await waitFor(() => expect(document.title).toBe("Change the service - Inbox"));
});

test("the record of an old DKIM key says when it can go", async () => {
  const old = (selector: string, days: number) => ({
    selector,
    host: `TXT ${selector}._domainkey.inbox.example.com`,
    removable_at: new Date(Date.now() + days * 86_400_000).toISOString(),
  });
  replies["GET /v1/domains"] = page({
    ...direct,
    signing: { selector: "inbox-20261225", old: [old("inbox", -1), old("inbox-20261224", 6)] },
  });
  open("/domains/inbox.example.com");
  expect(await screen.findByText("Can go")).toBeTruthy();
  expect(screen.getByText("Keep for now")).toBeTruthy();
  expect(screen.getByText(/^Mail on its way needs this record until \d{4}-/)).toBeTruthy();
});

test("a person writes a new message", async () => {
  replies["POST /v1/messages"] = { ...waiting, status: "queued" };
  const router = open("/inboxes/support@inbox.example.com");
  fireEvent.click(await screen.findByRole("button", { name: "Compose" }));
  type("To", "tiago@example.org, bia@example.org");
  type("Subject", "Order 4821");
  type("Message", "It left today.");
  press("Send message");
  await waitFor(() => expect(router.state.location.pathname).toBe("/threads/thr_1"));
  expect(bodyOf("POST /v1/messages")).toEqual({
    from: "support@inbox.example.com",
    to: ["tiago@example.org", "bia@example.org"],
    subject: "Order 4821",
    text: "It left today.",
  });
});

test("a test message offers no reply, and one that cannot leave says so", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [{ ...received, test: true }] };
  open("/threads/thr_1");
  await screen.findByText("Two glasses are broken.");
  expect(screen.queryByRole("button", { name: "Send reply" })).toBeNull();
});

test("a reply that cannot leave the instance leads to Sending", async () => {
  replies["GET /v1/instance"] = { ...instance, sending: "off", relay: undefined };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [received] };
  open("/threads/thr_1");
  expect(await screen.findByText(/a reply cannot reach tiago@example.org/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Send reply" })).toBeNull();
});

test("a reply goes to the sender alone, and to everyone when a person asks", async () => {
  const copied = {
    ...received,
    to: [{ address: "Support+orders@inbox.example.com" }, { address: "bia@example.org" }],
    cc: [{ address: "caio@example.org" }, { address: "tiago@example.org" }],
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [copied] };
  replies["POST /v1/messages"] = waiting;
  open("/threads/thr_1");
  await screen.findByLabelText("Reply to tiago@example.org");
  type("Reply to tiago@example.org", "They are on the way.");
  press("Send reply");
  await waitFor(() =>
    expect(bodyOf("POST /v1/messages")).toEqual({
      in_reply_to: "msg_1",
      text: "They are on the way.",
    }),
  );
  calls = [];
  type("Reply to tiago@example.org", "And the invoice is attached.");
  fireEvent.click(
    screen.getByRole("checkbox", { name: "Reply also to bia@example.org, caio@example.org" }),
  );
  press("Send reply");
  await waitFor(() =>
    expect(bodyOf("POST /v1/messages")).toEqual({
      in_reply_to: "msg_1",
      text: "And the invoice is attached.",
      reply_all: true,
    }),
  );
});

test("a message with nobody else offers no reply to everyone", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [received] };
  open("/threads/thr_1");
  await screen.findByLabelText("Reply to tiago@example.org");
  expect(screen.queryByRole("checkbox", { name: /Reply to everyone/ })).toBeNull();
});

test("on a phone the address of an inbox is copied from its menu, which leaves the title its room", async () => {
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: media.includes("max-width"),
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  const copied: string[] = [];
  vi.stubGlobal("navigator", {
    ...navigator,
    clipboard: { writeText: async (text: string) => void copied.push(text) },
  });
  open("/inboxes/support@inbox.example.com");
  fireEvent.click(await screen.findByRole("button", { name: "More actions" }));
  expect(screen.queryByRole("button", { name: "Copy address" })).toBeNull();
  fireEvent.click(await screen.findByRole("menuitem", { name: "Copy address" }));
  expect(await screen.findByText("Copied the address")).toBeTruthy();
  expect(copied).toEqual(["support@inbox.example.com"]);
});

test("the recipients of a message open from a target of 24 px", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [received] };
  open("/threads/thr_1");
  const toggle = await screen.findByRole("button", { name: /^to support@inbox.example.com/ });
  expect(toggle.className).toMatch(/(^| )min-h-6( |$)/);
});

test.each([
  {
    page: "/inboxes",
    wait: () => screen.findByRole("link", { name: /support@inbox.example.com/ }),
    opens: "Create inbox",
    label: /^Address/,
    typed: "billing",
    route: "POST /v1/inboxes",
    detail: "billing@inbox.example.com already exists",
    code: "address_taken",
    under: "billing@inbox.example.com already exists.",
    title: "The inbox was not created.",
  },
  {
    page: "/keys",
    wait: () => screen.findByText("No API keys yet."),
    opens: "Create key",
    label: /^Name/,
    typed: "CI",
    route: "POST /v1/keys",
    detail: "name: use 1 to 100 characters",
    under: "Use 1 to 100 characters.",
    title: "The key was not created.",
  },
  {
    page: "/webhooks",
    wait: () => screen.findByRole("button", { name: "Create webhook" }),
    opens: "Create webhook",
    label: "URL",
    typed: "https://10.0.0.8/hooks",
    route: "POST /v1/webhooks",
    detail: "url: 10.0.0.8 is a private address; INBOX_WEBHOOK_PRIVATE_NETWORKS=true allows those",
    under: "10.0.0.8 is a private address; INBOX_WEBHOOK_PRIVATE_NETWORKS=true allows those.",
    title: "The webhook was not saved.",
  },
  {
    page: "/domains",
    wait: () => screen.findByRole("button", { name: "Add domain" }),
    opens: "Add domain",
    label: /^Domain/,
    typed: "agents",
    route: "POST /v1/domains",
    detail: 'name: "agents" is not a domain such as agents.example.com',
    under: '"agents" is not a domain such as agents.example.com.',
    title: "The domain was not added.",
  },
])(
  "what the instance refuses in $opens shows under its field, which takes the focus",
  async (c) => {
    replies["GET /v1/webhooks"] = page();
    replies[c.route] = () => problem(c.code ? 409 : 422, c.code ?? "invalid", c.detail);
    open(c.page);
    await c.wait();
    press(c.opens);
    const dialog = within(await screen.findByRole("dialog"));
    const field = dialog.getByLabelText(c.label);
    fireEvent.change(field, { target: { value: c.typed } });
    dialog.getByRole("button", { name: "Cancel" }).focus();
    fireEvent.click(dialog.getByRole("button", { name: c.opens }));
    expect((await dialog.findByRole("alert")).textContent).toBe(c.under);
    expect(field.getAttribute("aria-invalid")).toBe("true");
    expect(field.getAttribute("aria-describedby")).toBe(dialog.getByRole("alert").id);
    expect(document.activeElement).toBe(field);
    expect(dialog.queryByText(c.title)).toBeNull();
    replies[c.route] = () => problem(503, "unavailable", "the instance is busy");
    fireEvent.click(dialog.getByRole("button", { name: c.opens }));
    expect(await dialog.findByText(c.title)).toBeTruthy();
    expect(field.getAttribute("aria-invalid")).toBeNull();
  },
);

test("the instance searches the activity, by the words the page shows too, page after page", async () => {
  const made = {
    at: AT,
    actor: "ana@example.com",
    actor_kind: "person",
    action: "key.created",
    subject: "Deploys",
  };
  const wrote = {
    at: AT,
    actor: "Claude Code",
    actor_kind: "agent",
    action: "message.written",
    subject: "msg_9",
    detail: "to tiago@example.org",
  };
  const older = { ...wrote, detail: "to marina@example.org" };
  replies["GET /v1/activity"] = (request: Request) => {
    const { searchParams } = new URL(request.url);
    const q = searchParams.get("q");
    if (q === null) return page(made, wrote);
    if (q === "claude") return page(wrote);
    if (q !== "wrote|message.written") return page();
    return searchParams.get("cursor") ? page(older) : { ...page(wrote), next_cursor: "9" };
  };
  const asked = () => calls.filter((c) => c.route === "GET /v1/activity").at(-1)?.url.searchParams;
  open("/activity");
  await screen.findByText("Created a key");
  type("Search the activity", "claude");
  await waitFor(() => expect(screen.queryByText("Created a key")).toBeNull());
  expect(screen.getByText("Wrote a message")).toBeTruthy();
  expect(asked()?.get("q")).toBe("claude");
  type("Search the activity", "Wrote");
  await waitFor(() => expect(asked()?.get("q")).toBe("wrote|message.written"));
  press("Show more");
  expect(await screen.findByText("to marina@example.org")).toBeTruthy();
  expect(screen.getByText("to tiago@example.org")).toBeTruthy();
  expect(asked()?.get("q")).toBe("wrote|message.written");
  expect(asked()?.get("cursor")).toBe("9");
  type("Search the activity", "nothing here");
  expect(await screen.findByText('No activity matches "nothing here".')).toBeTruthy();
});

test("a cell that is cut shows the whole of it with the focus that the Tab key brought", async () => {
  vi.spyOn(Element.prototype, "scrollWidth", "get").mockReturnValue(500);
  const url = "https://example.com/hooks/with/a/long/path";
  replies["GET /v1/webhooks"] = page({
    id: "whk_1",
    url,
    events: ["message.received"],
    inboxes: [],
    created_at: AT,
    status: "on",
  });
  open("/webhooks");
  const cell = (await screen.findByText(url)).closest<HTMLElement>('[tabindex="0"]');
  expect(screen.getByRole("columnheader", { name: "Status" })).toBeTruthy();
  expect(screen.getAllByText(url)).toHaveLength(1);
  fireEvent.pointerDown(document.body);
  fireEvent.focus(cell as HTMLElement);
  await new Promise((resolve) => setTimeout(resolve, 50));
  expect(screen.getAllByText(url)).toHaveLength(1);
  fireEvent.blur(cell as HTMLElement);
  fireEvent.keyDown(document.body, { key: "Tab" });
  fireEvent.focus(cell as HTMLElement);
  await waitFor(() => expect(screen.getAllByText(url)).toHaveLength(2));
});

test("first steps lead to the first approval, until a person hides them for their account", async () => {
  const account = { email: instance.email, role: "admin", passkeys: [], notices: false };
  replies["GET /v1/account"] = account;
  replies["GET /v1/instance"] = { ...instance, sending: "off", relay: undefined };
  replies["GET /v1/activity"] = page();
  const router = open("/inboxes");
  await screen.findByText("Send mail to other addresses");
  const steps = screen.getByRole("heading", { name: "First steps" }).closest("section");
  const text = steps?.textContent ?? "";
  const order = [
    "Create an inbox",
    "Connect an agent or a program",
    "Send mail to other addresses",
    "Receive mail from the internet",
    "Approve the first message",
  ].map((title) => text.indexOf(title));
  expect(order).toEqual([...order].sort((a, b) => a - b));
  expect(order).not.toContain(-1);
  expect(screen.getAllByLabelText("Done")).toHaveLength(2);
  expect(screen.getAllByLabelText("To do")).toHaveLength(3);
  press("Create key");
  expect(await screen.findByRole("dialog", { name: "Create API key" })).toBeTruthy();
  expect(router.state.location.pathname).toBe("/keys");
  cleanup();
  replies["GET /v1/instance"] = { ...instance, local: true, sending: "off", relay: undefined };
  replies["GET /v1/activity"] = page({
    at: AT,
    actor: instance.email,
    actor_kind: "person",
    action: "message.approved",
    subject: "msg_2",
  });
  open("/inboxes");
  await screen.findByText("Approve the first message");
  expect(screen.queryByText("Receive mail from the internet")).toBeNull();
  expect(screen.getAllByLabelText("Done")).toHaveLength(2);
  expect(screen.queryByRole("button", { name: "Open Review" })).toBeNull();
  replies["PATCH /v1/account"] = () => {
    replies["GET /v1/account"] = { ...account, first_steps_hidden: true };
    return { ...account, first_steps_hidden: true };
  };
  press("Hide");
  await waitFor(() => expect(screen.queryByText("First steps")).toBeNull());
  expect(bodyOf("PATCH /v1/account")).toEqual({ first_steps_hidden: true });
  expect(localStorage.getItem("inbox.first-steps-hidden")).toBeNull();
  cleanup();
  open("/inboxes");
  await screen.findByRole("link", { name: inbox.address });
  expect(screen.queryByText("First steps")).toBeNull();
});

test("the agents page says when one connects", async () => {
  open("/agents");
  expect(await screen.findByText("Waits for the agent to log in")).toBeTruthy();
  const asks = (await screen.findByText(/next message in support@inbox.example.com/)).closest("ul");
  expect(asks?.firstElementChild?.textContent).toContain(
    "Write to ana@example.com from support@inbox.example.com and tell me whether it waits for approval.",
  );
  expect(asks?.closest("li")?.className).toContain("text-muted");
  replies["GET /v1/agents"] = page({
    id: "agt_1",
    name: "Claude Code",
    access: "read",
    inboxes: [],
    limits: {},
    usage: { messages: 0, new_recipients: 0 },
    created_at: AT,
  });
  expect(
    await screen.findByText("Claude Code is connected", undefined, { timeout: 5000 }),
  ).toBeTruthy();
}, 10_000);

const marina: Person = {
  id: "acc_2",
  email: "marina@example.com",
  role: "approver",
  inboxes: [inbox.id],
  you: false,
  created_at: AT,
  passkeys: 0,
};

const ana: Person = {
  ...marina,
  id: "acc_1",
  email: instance.email,
  role: "admin",
  inboxes: [],
  you: true,
};

const FUTURE = "2099-01-01T00:00:00Z";

test("an administrator invites somebody to one inbox and gets the link", async () => {
  replies["GET /v1/people"] = page(ana);
  replies["GET /v1/invitations"] = page();
  replies["POST /v1/invitations"] = {
    id: "inv_1",
    email: marina.email,
    role: "approver",
    inboxes: [inbox.id],
    invited_by: ana.email,
    created_at: AT,
    expires_at: FUTURE,
    link: "https://inbox.example.com/join#ibx_join_test",
    mailed: false,
  };
  open("/people");
  await screen.findByText("Last here");
  press("Invite");
  const dialog = await screen.findByRole("dialog");
  type("Email", marina.email);
  fireEvent.click(within(dialog).getByLabelText("Only some"));
  fireEvent.click(await within(dialog).findByLabelText(inbox.address));
  fireEvent.submit(dialog.querySelector("form") as HTMLFormElement);
  expect(await screen.findByText("https://inbox.example.com/join#ibx_join_test")).toBeTruthy();
  expect(bodyOf("POST /v1/invitations")).toEqual({
    email: marina.email,
    role: "approver",
    inboxes: [inbox.id],
  });
  press("Done");
  expect(await screen.findByText("Close without the link?")).toBeTruthy();
});

/** Replies that want the password first, which one of them takes. */
function wantsProof(route: string, reply: unknown) {
  let proved = false;
  replies[route] = () =>
    proved ? reply : problem(403, "proof_required", "this needs your password");
  replies["POST /v1/account/proof"] = async (request: Request) => {
    const { password } = await request.json();
    if (password !== "correct horse battery")
      return problem(422, "invalid", "password: this is not your password");
    proved = true;
    return new Response(null, { status: 204 });
  };
}

const invitation = {
  id: "inv_1",
  email: marina.email,
  role: "approver",
  inboxes: [],
  invited_by: ana.email,
  created_at: AT,
  expires_at: FUTURE,
};

test("a while after the login, an invitation asks for the password and then goes on", async () => {
  replies["GET /v1/people"] = page(ana);
  replies["GET /v1/invitations"] = page();
  wantsProof("POST /v1/invitations", {
    ...invitation,
    link: "https://inbox.example.com/join#ibx_join_test",
    mailed: false,
  });
  open("/people");
  await screen.findByText("Last here");
  press("Invite");
  const dialog = await screen.findByRole("dialog");
  type("Email", marina.email);
  fireEvent.submit(dialog.querySelector("form") as HTMLFormElement);
  await within(dialog).findByRole("heading", { name: "Confirm it is you" });
  expect(screen.getAllByRole("dialog")).toHaveLength(1);
  expect(screen.queryByText("Nobody was invited.")).toBeNull();
  press("Back");
  await waitFor(() =>
    expect(screen.queryByRole("heading", { name: "Confirm it is you" })).toBeNull(),
  );
  expect(within(dialog).getByLabelText("Email")).toHaveProperty("value", marina.email);
  fireEvent.submit(dialog.querySelector("form") as HTMLFormElement);
  await within(dialog).findByRole("heading", { name: "Confirm it is you" });
  type("Password", "a wrong password");
  press("Continue");
  expect(await screen.findByText("This is not your password.")).toBeTruthy();
  type("Password", "correct horse battery");
  press("Continue");
  expect(await screen.findByText("https://inbox.example.com/join#ibx_join_test")).toBeTruthy();
  expect(calls.filter((c) => c.route === "POST /v1/invitations").length).toBe(3);
});

test("a password link asks for the password too, and nobody makes one for themselves", async () => {
  replies["GET /v1/people"] = page(ana, marina);
  replies["GET /v1/invitations"] = page();
  wantsProof("POST /v1/people/acc_2/password-link", {
    link: "https://inbox.example.com/password#ibx_pass_test",
    expires_at: FUTURE,
  });
  open("/people");
  fireEvent.click(await screen.findByRole("button", { name: "Actions for ana@example.com" }));
  await screen.findByRole("menuitem", { name: "Remove" });
  expect(screen.queryByRole("menuitem", { name: "New password link" })).toBeNull();
  fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
  await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
  fireEvent.click(screen.getByRole("button", { name: "Actions for marina@example.com" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "New password link" }));
  await screen.findByRole("dialog", { name: "Confirm it is you" });
  expect(screen.queryByText("The link was not made.")).toBeNull();
  type("Password", "correct horse battery");
  press("Continue");
  expect(await screen.findByText("https://inbox.example.com/password#ibx_pass_test")).toBeTruthy();
});

test("an administrator sees every inbox, so the choice of some goes away", async () => {
  replies["GET /v1/people"] = page(ana, marina);
  replies["GET /v1/invitations"] = page();
  replies["PATCH /v1/people/acc_2"] = { ...marina, role: "admin", inboxes: [] };
  open("/people");
  fireEvent.click(await screen.findByRole("button", { name: "Actions for marina@example.com" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "Change access" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByLabelText("Only some")).toHaveProperty("checked", true);
  fireEvent.click(within(dialog).getByLabelText(/Administrator/));
  expect(within(dialog).queryByLabelText("Only some")).toBeNull();
  fireEvent.click(within(dialog).getByRole("button", { name: "Save access" }));
  await waitFor(() =>
    expect(bodyOf("PATCH /v1/people/acc_2")).toEqual({ role: "admin", inboxes: [] }),
  );
});

test("a search without a result does not give a person every inbox", async () => {
  const more = Array.from({ length: 11 }, (_, n) => ({
    ...inbox,
    id: `inb_more${n}`,
    address: `more${n}@inbox.example.com`,
  }));
  replies["GET /v1/people"] = page(ana, { ...marina, inboxes: ["inb_more9"] });
  replies["GET /v1/invitations"] = page();
  replies["GET /v1/inboxes"] = page(...more);
  open("/people");
  fireEvent.click(await screen.findByRole("button", { name: "Actions for marina@example.com" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "Change access" }));
  const dialog = await screen.findByRole("dialog");
  const boxes = await within(dialog).findAllByRole("checkbox");
  expect(boxes[0]).toBe(within(dialog).getByLabelText("more9@inbox.example.com"));
  fireEvent.click(boxes[0] as HTMLElement);
  replies["GET /v1/inboxes"] = page();
  type("Search inboxes", "nobody");
  expect(await within(dialog).findByText("No inbox matches")).toBeTruthy();
  expect((dialog.querySelector("form") as HTMLFormElement).checkValidity()).toBe(false);
});

test("the only administrator is neither removed nor changed", async () => {
  replies["GET /v1/people"] = page(ana, marina);
  replies["GET /v1/invitations"] = page();
  open("/people");
  fireEvent.click(await screen.findByRole("button", { name: "Actions for ana@example.com" }));
  expect(await screen.findByText("The only administrator")).toBeTruthy();
  for (const name of ["Change access", "Remove"])
    expect(screen.getByRole("menuitem", { name }).getAttribute("aria-disabled")).toBe("true");
});

test("who was invited chooses a password and is in", async () => {
  replies["POST /v1/links/open"] = {
    kind: "invitation",
    email: marina.email,
    role: "approver",
    created_by: ana.email,
    hostname: instance.hostname,
    expires_at: FUTURE,
  };
  replies["POST /v1/links/use"] = new Response(null, { status: 204 });
  const router = open("/join#ibx_join_test");
  await screen.findByRole("heading", { name: "Join inbox.example.com" });
  expect(bodyOf("POST /v1/links/open")).toEqual({ token: "ibx_join_test" });
  expect(screen.getByDisplayValue(marina.email)).toHaveProperty("readOnly", true);
  type("Password", "correct horse battery");
  press("Join");
  await waitFor(() => expect(router.state.location.pathname).toBe("/inboxes"));
  expect(bodyOf("POST /v1/links/use")).toEqual({
    token: "ibx_join_test",
    password: "correct horse battery",
  });
});

test("inviting again shows the new link", async () => {
  const invited = {
    id: "inv_1",
    email: marina.email,
    role: "approver",
    inboxes: [inbox.id],
    invited_by: ana.email,
    created_at: AT,
    expires_at: FUTURE,
  };
  replies["GET /v1/people"] = page(ana);
  replies["GET /v1/invitations"] = page(invited);
  replies["POST /v1/invitations"] = () => {
    replies["GET /v1/invitations"] = page({ ...invited, id: "inv_2" });
    return { ...invited, id: "inv_2", link: "https://inbox.example.com/join#new", mailed: false };
  };
  open("/people");
  fireEvent.click(await screen.findByRole("button", { name: "Actions for marina@example.com" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "Invite again" }));
  await screen.findByText("https://inbox.example.com/join#new");
  await waitFor(() =>
    expect(calls.filter((c) => c.route === "GET /v1/invitations")).toHaveLength(2),
  );
  await new Promise((resolve) => setTimeout(resolve, 100));
  expect(screen.getByText("https://inbox.example.com/join#new")).toBeTruthy();
});

test("a link that ends while its page is open leads to Log in", async () => {
  replies["POST /v1/links/open"] = {
    kind: "password",
    email: marina.email,
    role: "approver",
    created_by: ana.email,
    hostname: instance.hostname,
    expires_at: FUTURE,
  };
  replies["POST /v1/links/use"] = () => problem(410, "link_ended", "this link was used");
  open("/password#ibx_pass_test");
  await screen.findByRole("heading", { name: "Choose a new password" });
  type("Password", "correct horse battery");
  press("Save password");
  expect(await screen.findByText("This link was used.")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Log in" }).getAttribute("href")).toBe("/login");
  expect(screen.queryByLabelText("Password")).toBeNull();
});

test("a link that ended says so and leads to Log in", async () => {
  replies["POST /v1/links/open"] = () => problem(410, "link_ended", "this link was used");
  open("/password#ibx_pass_old");
  expect(await screen.findByText("This link was used.")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Log in" }).getAttribute("href")).toBe("/login");
});

test("a reader reads what waits and has nothing to press", async () => {
  replies["GET /v1/instance"] = { ...instance, role: "reader" };
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  expect(await screen.findByRole("link", { name: "Rules" })).toBeTruthy();
  for (const name of ["Approve and send", "Reject", "Compose", "Send reply"])
    expect(screen.queryByRole("button", { name })).toBeNull();
  fireEvent.click(screen.getAllByRole("button", { name: "More actions" })[0] as HTMLElement);
  expect(await screen.findByRole("menuitem", { name: "Download original" })).toBeTruthy();
  expect(screen.queryByRole("menuitem", { name: "Delete message" })).toBeNull();
});

test("an approver decides and writes, and opens no page of an administrator", async () => {
  replies["GET /v1/instance"] = { ...instance, role: "approver" };
  const router = open("/threads/thr_1");
  expect(await screen.findByRole("button", { name: "Approve and send" })).toBeTruthy();
  expect(await screen.findByRole("button", { name: "Compose" })).toBeTruthy();
  await router.navigate({ to: "/people" });
  expect(await screen.findByText("Only administrators open this page.")).toBeTruthy();
  expect(calls.some((c) => c.route === "GET /v1/people")).toBe(false);
  expect(screen.queryByRole("link", { name: "API keys" })).toBeNull();
  await router.navigate({ to: "/inboxes" });
  await screen.findByRole("heading", { name: /Inboxes/ });
  expect(screen.queryByRole("button", { name: "Create inbox" })).toBeNull();
});

test("who does not manage an inbox reads its rules", async () => {
  replies["GET /v1/instance"] = { ...instance, role: "reader" };
  open("/inboxes/support@inbox.example.com?tab=rules");
  expect(await screen.findByText("After approval")).toBeTruthy();
  expect(screen.getByText("Messages a day").parentElement?.textContent).toContain("100");
  expect(screen.getByText("Mail that can take over an account")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Save rules" })).toBeNull();
});

test("a message somebody else decided says who, and shows it as it is", async () => {
  replies["POST /v1/messages/msg_2/approve"] = () => {
    replies["GET /v1/threads/thr_1"] = {
      id: "thr_1",
      data: [received, { ...waiting, status: "sent", decided_by: marina.email }],
    };
    return problem(409, "not_waiting", "marina@example.com already approved this message");
  };
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  press("Approve and send");
  const said = await screen.findByText("marina@example.com already approved this message.");
  expect(said.closest('[role="status"]')).toBeTruthy();
  expect(screen.queryByText("Nothing was decided.")).toBeNull();
  expect(screen.queryByRole("button", { name: "Approve and send" })).toBeNull();
  await waitFor(() => expect(screen.getByText("Approved")).toBeTruthy());
  expect(screen.getByRole("article", { name: "Approved, Order 4821" })).toBeTruthy();
  expect(screen.getByText("marina@example.com already approved this message.")).toBeTruthy();
});

test("only an administrator connects an agent", async () => {
  replies["GET /v1/instance"] = { ...instance, role: "approver" };
  open(
    "/authorize?client_id=c&redirect_uri=http%3A%2F%2F127.0.0.1%2Fcb&code_challenge=x&code_challenge_method=S256",
  );
  expect(await screen.findByText(/Only an administrator connects an agent/)).toBeTruthy();
  expect(calls.some((c) => c.route === "GET /v1/consent")).toBe(false);
  replies["POST /v1/logout"] = () => {
    replies["GET /v1/instance"] = () => problem(401, "unauthorized", "log in");
    return new Response(null, { status: 204 });
  };
  press("Log in as somebody else");
  expect(await screen.findByRole("heading", { name: "Log in" })).toBeTruthy();
});

const bytes = (text: string) => new TextEncoder().encode(text).buffer;

/** A browser with passkeys. It offers none by itself, and a test says what it does when asked. */
function withPasskeys({ create = vi.fn(), get = vi.fn() }) {
  vi.stubGlobal(
    "PublicKeyCredential",
    Object.assign(() => undefined, { isConditionalMediationAvailable: async () => false }),
  );
  Object.defineProperty(navigator, "credentials", {
    configurable: true,
    value: { create, get },
  });
  return { create, get };
}

const PROOF = {
  rawId: bytes("id"),
  response: {
    clientDataJSON: bytes("client"),
    authenticatorData: bytes("data"),
    signature: bytes("signed"),
    userHandle: bytes("acc_1"),
  },
};

const CHALLENGE = { available: true, challenge: "Y2hhbGxlbmdl", host: "inbox.example.com" };

const account = {
  email: instance.email,
  role: "admin",
  passkeys: [{ id: "pky_1", name: "Chrome on Mac", created_at: AT }],
  elsewhere: 2,
  notices: false,
};

/** Nobody is logged in until something posts to one of the routes. */
function loggedOut(...enters: string[]) {
  let inside = false;
  replies["GET /v1/instance"] = () =>
    inside ? instance : problem(401, "unauthorized", "log in first");
  for (const route of enters)
    replies[route] = () => {
      inside = true;
      return new Response(null, { status: 204 });
    };
}

test("a passkey logs in without a password", async () => {
  const { get } = withPasskeys({ get: vi.fn(async () => PROOF) });
  loggedOut("POST /v1/login/passkey");
  replies["POST /v1/login/passkey/challenge"] = CHALLENGE;
  const router = open("/login");
  fireEvent.click(await screen.findByRole("button", { name: "Log in with a passkey" }));
  await waitFor(() => expect(router.state.location.pathname).toBe("/inboxes"));
  expect(get.mock.calls[0]).toMatchObject([
    { publicKey: { rpId: "inbox.example.com", userVerification: "required" } },
  ]);
  expect(bodyOf("POST /v1/login/passkey")).toEqual({
    credential: "aWQ",
    client_data: "Y2xpZW50",
    authenticator_data: "ZGF0YQ",
    signature: "c2lnbmVk",
    user: "YWNjXzE",
  });
});

test("a password that is not enough asks for the passkey", async () => {
  const get = vi.fn().mockRejectedValueOnce(new DOMException("closed", "NotAllowedError"));
  withPasskeys({ get: get.mockResolvedValue(PROOF) });
  loggedOut("POST /v1/login/passkey");
  replies["POST /v1/login/passkey/challenge"] = CHALLENGE;
  replies["POST /v1/login"] = () =>
    problem(403, "passkey_required", "this account logs in with its passkey");
  const router = open("/login");
  await screen.findByRole("button", { name: "Log in with a passkey" });
  type("Email", instance.email);
  type("Password", "correct horse battery");
  press("Log in");
  expect(await screen.findByText("This account logs in with its passkey.")).toBeTruthy();
  press("Log in");
  await waitFor(() => expect(router.state.location.pathname).toBe("/inboxes"));
});

test("a refused passkey is asked for again with a new challenge", async () => {
  const get = vi.fn(async () => PROOF);
  withPasskeys({ get });
  loggedOut("POST /v1/login/passkey");
  const enter = replies["POST /v1/login/passkey"];
  let asked = 0;
  replies["POST /v1/login/passkey/challenge"] = () => ({
    ...CHALLENGE,
    challenge: btoa(`challenge ${++asked}`),
  });
  replies["POST /v1/login/passkey"] = () => {
    replies["POST /v1/login/passkey"] = enter;
    return problem(403, "passkey_refused", "this page was open for too long; try again");
  };
  const router = open("/login");
  fireEvent.click(await screen.findByRole("button", { name: "Log in with a passkey" }));
  expect(await screen.findByText("This page was open for too long; try again.")).toBeTruthy();
  await waitFor(() => expect(asked).toBe(2));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Log in with a passkey" })).toHaveProperty(
      "disabled",
      false,
    ),
  );
  fireEvent.click(screen.getByRole("button", { name: "Log in with a passkey" }));
  await waitFor(() => expect(router.state.location.pathname).toBe("/inboxes"));
  const signed = (get.mock.calls as unknown as [{ publicKey: { challenge: Uint8Array } }][]).map(
    ([options]) => new TextDecoder().decode(options.publicKey.challenge),
  );
  expect(signed).toEqual(["challenge 1", "challenge 2"]);
});

test("a passkey at another address says where passkeys work", async () => {
  withPasskeys({ get: vi.fn().mockRejectedValue(new DOMException("no", "SecurityError")) });
  loggedOut();
  replies["POST /v1/login/passkey/challenge"] = CHALLENGE;
  open("/login");
  fireEvent.click(await screen.findByRole("button", { name: "Log in with a passkey" }));
  expect(await screen.findByText("Passkeys work only at inbox.example.com.")).toBeTruthy();
});

test("a browser without passkeys says what the account needs, and offers no button", async () => {
  loggedOut();
  replies["POST /v1/login/passkey/challenge"] = CHALLENGE;
  replies["POST /v1/login"] = () =>
    problem(403, "passkey_required", "this account logs in with its passkey");
  open("/login");
  await screen.findByRole("button", { name: "Log in" });
  type("Email", instance.email);
  type("Password", "correct horse battery");
  press("Log in");
  expect(await screen.findByText("This account logs in with its passkey.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Log in with a passkey" })).toBeNull();
  expect(calls.some((c) => c.route === "POST /v1/login/passkey/challenge")).toBe(false);
});

test("where nobody has a passkey, log in does not name them", async () => {
  withPasskeys({});
  loggedOut();
  replies["POST /v1/login/passkey/challenge"] = { available: false };
  open("/login");
  expect(await screen.findByRole("button", { name: "Lost your password?" })).toBeTruthy();
  await waitFor(() => expect(bodyOf("POST /v1/login/passkey/challenge")).toBeUndefined());
  expect(screen.queryByText("Log in with a passkey")).toBeNull();
});

test("a passkey is added with the password and a name", async () => {
  const { create } = withPasskeys({
    create: vi.fn(async () => ({
      rawId: bytes("id"),
      response: {
        clientDataJSON: bytes("client"),
        getAuthenticatorData: () => bytes("data"),
        getPublicKey: () => bytes("key"),
      },
    })),
  });
  replies["GET /v1/account"] = { ...account, passkeys: [], elsewhere: 0 };
  replies["POST /v1/account/passkeys/challenge"] = {
    challenge: "Y2hhbGxlbmdl",
    host: "inbox.example.com",
    user_id: "acc_1",
    algorithms: [-7],
    exclude: ["aWQ"],
  };
  replies["POST /v1/account/passkeys"] = account.passkeys[0];
  open("/settings");
  fireEvent.click(await screen.findByRole("button", { name: "Add a passkey" }));
  await screen.findByRole("dialog");
  expect(screen.getByText(/your password alone does not log you in/)).toBeTruthy();
  type("Password", "correct horse battery");
  type("Name of the passkey", "My laptop");
  press("Add passkey");
  expect(await screen.findByText("Added Chrome on Mac")).toBeTruthy();
  expect(create.mock.calls[0]).toMatchObject([
    { publicKey: { rp: { id: "inbox.example.com" }, user: { name: instance.email } } },
  ]);
  expect(bodyOf("POST /v1/account/passkeys")).toEqual({
    name: "My laptop",
    credential: "aWQ",
    client_data: "Y2xpZW50",
    authenticator_data: "ZGF0YQ",
    public_key: "a2V5",
  });
});

/** A browser that makes a passkey, and an instance that keeps it. */
function makesPasskeys() {
  const made = {
    rawId: bytes("id"),
    response: {
      clientDataJSON: bytes("client"),
      getAuthenticatorData: () => bytes("data"),
      getPublicKey: () => bytes("key"),
    },
  };
  replies["POST /v1/account/passkeys/challenge"] = {
    challenge: "Y2hhbGxlbmdl",
    host: "inbox.example.com",
    user_id: "acc_1",
    algorithms: [-7],
    exclude: [],
  };
  return withPasskeys({ create: vi.fn(async () => made) });
}

const bare = () => problem(403, "add_passkey", "this instance asks everyone for a passkey");

test("who has no passkey adds one before anything else, and goes on to the page they asked for", async () => {
  makesPasskeys();
  let added = false;
  replies["GET /v1/instance"] = () => (added ? instance : bare());
  replies["GET /v1/account"] = { ...account, passkeys: [], elsewhere: 0 };
  replies["POST /v1/account/passkeys"] = () => {
    added = true;
    return account.passkeys[0];
  };
  open("/keys");
  expect(await screen.findByRole("heading", { name: "Add a passkey" })).toBeTruthy();
  expect(screen.queryByLabelText("Password")).toBeNull();
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Add passkey" })).toHaveProperty("disabled", false),
  );
  press("Add passkey");
  expect(await screen.findByRole("heading", { name: "API keys" })).toBeTruthy();
  expect(bodyOf("POST /v1/account/passkeys/challenge")).toEqual({});
});

test("a login of a while ago gives the password again before the passkey", async () => {
  makesPasskeys();
  replies["GET /v1/instance"] = bare;
  replies["GET /v1/account"] = { ...account, passkeys: [], elsewhere: 0 };
  const options = replies["POST /v1/account/passkeys/challenge"];
  replies["POST /v1/account/passkeys/challenge"] = async (request: Request) => {
    const { password } = (await request.json()) as { password?: string };
    if (!password) return problem(403, "proof_required", "this needs your password");
    if (password !== "correct horse battery")
      return problem(422, "invalid", "password: this is not your password");
    return options;
  };
  replies["POST /v1/account/passkeys"] = account.passkeys[0];
  open("/inboxes");
  await screen.findByDisplayValue(account.email);
  press("Add passkey");
  await screen.findByLabelText("Password");
  type("Password", "wrong");
  press("Add passkey");
  expect(await screen.findByText("This is not your password.")).toBeTruthy();
  type("Password", "correct horse battery");
  press("Add passkey");
  expect(await screen.findByText("Added Chrome on Mac")).toBeTruthy();
});

test("the page on screen asks for a passkey once the instance wants one", async () => {
  withPasskeys({});
  replies["GET /v1/account"] = { ...account, passkeys: [] };
  open("/keys");
  await screen.findByRole("heading", { name: "API keys" });
  replies["GET /v1/instance"] = bare;
  replies["GET /v1/people"] = bare;
  fireEvent.click(screen.getByRole("link", { name: "People" }));
  expect(await screen.findByRole("heading", { name: "Add a passkey" })).toBeTruthy();
});

test("an administrator with a passkey asks everyone for one", async () => {
  const people = [
    { ...marina, id: "acc_1", email: instance.email, role: "admin", you: true, passkeys: 1 },
    marina,
  ];
  replies["GET /v1/people"] = page(...people);
  replies["GET /v1/invitations"] = page();
  replies["PATCH /v1/instance"] = () => {
    replies["GET /v1/instance"] = { ...instance, passkeys_required: true };
    return replies["GET /v1/instance"];
  };
  const router = open("/settings");
  const rule = await screen.findByLabelText<HTMLInputElement>("Everyone needs one");
  press("About Everyone needs one");
  const about = await screen.findByRole("dialog");
  expect(about.textContent).toBe("1 person has none, and adds one before anything else.");
  fireEvent.click(rule);
  const asks = await screen.findByRole("dialog", { name: "Require a passkey from everyone?" });
  expect(asks.textContent).toContain("1 person has none");
  expect(bodyOf("PATCH /v1/instance")).toBeUndefined();
  fireEvent.click(within(asks).getByRole("button", { name: "Require a passkey" }));
  await waitFor(() => expect(bodyOf("PATCH /v1/instance")).toEqual({ passkeys_required: true }));
  await router.navigate({ to: "/people" });
  expect(await screen.findByText("No passkey yet")).toBeTruthy();
  expect(screen.queryByRole("checkbox", { name: /Everyone needs/ })).toBeNull();
});

test("an administrator without a passkey adds their own first", async () => {
  replies["GET /v1/people"] = page({ ...marina, email: instance.email, you: true });
  replies["GET /v1/invitations"] = page();
  open("/settings");
  expect(await screen.findByLabelText("Everyone needs one")).toHaveProperty("disabled", true);
  expect(screen.getByRole("button", { name: "About Everyone needs one" }).tabIndex).toBe(-1);
  press("About Everyone needs one");
  expect((await screen.findByRole("dialog")).textContent).toBe(
    "Add a passkey to your account first.",
  );
});

test("the last passkey stays while everyone needs one", async () => {
  withPasskeys({});
  replies["GET /v1/instance"] = { ...instance, passkeys_required: true };
  replies["GET /v1/account"] = account;
  open("/settings");
  expect(await screen.findByRole("button", { name: "About Chrome on Mac" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Remove Chrome on Mac" })).toBeNull();
});

test("a device that has the passkey already says so", async () => {
  withPasskeys({
    create: vi.fn().mockRejectedValue(new DOMException("again", "InvalidStateError")),
  });
  replies["GET /v1/account"] = account;
  replies["POST /v1/account/passkeys/challenge"] = {
    challenge: "Y2hhbGxlbmdl",
    host: "inbox.example.com",
    user_id: "acc_1",
    algorithms: [-7],
    exclude: ["aWQ"],
  };
  open("/settings");
  fireEvent.click(await screen.findByRole("button", { name: "Add a passkey" }));
  await screen.findByRole("dialog");
  type("Password", "correct horse battery");
  press("Add passkey");
  expect(await screen.findByText("This device has a passkey of yours already.")).toBeTruthy();
});

test("the last passkey says what deleting it does", async () => {
  withPasskeys({});
  replies["GET /v1/account"] = account;
  replies["DELETE /v1/account/passkeys/pky_1"] = new Response(null, { status: 204 });
  open("/settings");
  fireEvent.click(await screen.findByRole("button", { name: "Delete Chrome on Mac" }));
  expect(await screen.findByText(/your password alone logs you in again/)).toBeTruthy();
  press("Delete");
  expect(await screen.findByText("Deleted Chrome on Mac")).toBeTruthy();
});

test("a password changes with the current one, and other browsers are logged out", async () => {
  replies["GET /v1/account"] = account;
  replies["POST /v1/account/logout-elsewhere"] = { sessions: 2 };
  replies["POST /v1/account/password"] = () =>
    problem(422, "invalid", "current: this is not your password");
  open("/settings");
  fireEvent.click(await screen.findByRole("button", { name: "Log out the others" }));
  expect(await screen.findByText("Logged out in 2 browsers")).toBeTruthy();
  press("Change password");
  const dialog = await screen.findByRole("dialog", { name: "Change password" });
  type("Current password", "a wrong password");
  type("New password", "another horse battery");
  fireEvent.submit(dialog.querySelector("form") as HTMLFormElement);
  expect(await screen.findByText("This is not your password.")).toBeTruthy();
  replies["POST /v1/account/password"] = new Response(null, { status: 204 });
  type("Current password", "correct horse battery");
  fireEvent.submit(dialog.querySelector("form") as HTMLFormElement);
  expect(await screen.findByText("Changed your password")).toBeTruthy();
  expect(calls.findLast((c) => c.route === "POST /v1/account/password")?.body).toEqual({
    current: "correct horse battery",
    password: "another horse battery",
  });
});

test("a person asks for a mail when mail waits, in Settings", async () => {
  replies["GET /v1/account"] = account;
  replies["PATCH /v1/account"] = { ...account, notices: true };
  open("/settings");
  const choice = await screen.findByLabelText<HTMLInputElement>(/^Email me when mail waits/);
  expect(choice.checked).toBe(false);
  replies["GET /v1/account"] = { ...account, notices: true };
  fireEvent.click(choice);
  expect(await screen.findByText("Notices go to ana@example.com")).toBeTruthy();
  expect(bodyOf("PATCH /v1/account")).toEqual({ notices: true });
  await waitFor(() => expect(choice.checked).toBe(true));
});

test("Settings offer no notices that cannot reach the person", async () => {
  replies["GET /v1/account"] = account;
  replies["GET /v1/instance"] = { ...instance, sending: "off" };
  open("/settings");
  expect(await screen.findByText("Appearance")).toBeTruthy();
  expect(screen.queryByLabelText("Email me when mail waits")).toBeNull();
});

test("the person whose address is the notice address has no second choice", async () => {
  replies["GET /v1/account"] = account;
  replies["GET /v1/instance"] = { ...instance, notice_address: "ana@example.com" };
  open("/settings");
  expect(await screen.findByText("Appearance")).toBeTruthy();
  expect(screen.queryByLabelText("Email me when mail waits")).toBeNull();
});

test("an empty Review offers a mail for when it is not", async () => {
  replies["GET /v1/messages"] = { data: [] };
  replies["GET /v1/account"] = account;
  replies["PATCH /v1/account"] = { ...account, notices: true };
  open("/review");
  fireEvent.click(await screen.findByRole("button", { name: "Email me when mail waits" }));
  replies["GET /v1/account"] = { ...account, notices: true };
  await waitFor(() => expect(bodyOf("PATCH /v1/account")).toEqual({ notices: true }));
  await waitFor(() =>
    expect(screen.queryByRole("button", { name: "Email me when mail waits" })).toBeNull(),
  );
});

test("a reader is offered no notices", async () => {
  replies["GET /v1/messages"] = { data: [] };
  replies["GET /v1/account"] = { ...account, role: "reader" };
  replies["GET /v1/instance"] = { ...instance, role: "reader" };
  open("/review");
  expect(await screen.findByText("Nothing waits for approval.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Email me when mail waits" })).toBeNull();
});

test("the name of a passkey says where it was made", () => {
  const safari = "Version/26.0 Mobile/15E148 Safari/604.1";
  expect(thisBrowser(`Mozilla/5.0 (iPhone; CPU iPhone OS 26_0) ${safari}`)).toBe(
    "Safari on iPhone",
  );
  expect(thisBrowser("Mozilla/5.0 (Windows NT 10.0) Chrome/150.0 Safari/537.36 Edg/150.0")).toBe(
    "Edge on Windows",
  );
  expect(thisBrowser("curl")).toBe("This device");
});

const wideWindow = () =>
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: media.includes("min-width"),
    addEventListener: () => {},
    removeEventListener: () => {},
  }));

const sent = (route: string) => calls.some((c) => c.route === route);
const pause = (ms: number) => new Promise((done) => setTimeout(done, ms));
const lookAgain = () => fireEvent(window, new Event("visibilitychange"));

test("a decision without the network fails at once and says so", async () => {
  const defaults = createQueryClient().getDefaultOptions();
  expect(defaults.mutations?.networkMode).toBe("always");
  expect(defaults.queries?.networkMode).toBe("always");
  replies["POST /v1/messages/msg_2/approve"] = () => {
    throw new TypeError("Failed to fetch");
  };
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  press("Approve and send");
  expect(await screen.findByText("Nothing was decided.")).toBeTruthy();
  expect(screen.getByText("The instance did not answer.")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Approve and send" })).toBeTruthy();
});

test("Command and Enter approve the message the page is at, and X opens its rejection", async () => {
  replies["POST /v1/messages/msg_2/approve"] = { ...waiting, status: "queued" };
  open("/threads/thr_1#msg_2");
  await screen.findByRole("button", { name: "Approve and send" });
  fireEvent.keyDown(document.body, { key: "x" });
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByRole("button", { name: "Reject without a note" })).toBeTruthy();
  fireEvent.keyDown(document.body, { key: "Enter", ctrlKey: true });
  fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  fireEvent.keyDown(document.body, { key: "Enter", ctrlKey: true, repeat: true });
  await pause(50);
  expect(sent("POST /v1/messages/msg_2/approve")).toBe(false);
  fireEvent.keyDown(document.body, { key: "Enter", ctrlKey: true });
  expect(await screen.findByText("Sending to tiago@example.org")).toBeTruthy();
});

test("a rejection is sent from its note by Command and Enter", async () => {
  replies["POST /v1/messages/msg_2/reject"] = { ...waiting, status: "rejected", note: "No." };
  open("/threads/thr_1#msg_2");
  fireEvent.click(await screen.findByRole("button", { name: "Reject" }));
  const dialog = await screen.findByRole("dialog");
  const note = within(dialog).getByLabelText(/Note to the agent/);
  expect(note.getAttribute("placeholder")).toBeNull();
  fireEvent.change(note, { target: { value: "No." } });
  expect(within(dialog).getByRole("button", { name: "Reject message" })).toBeTruthy();
  fireEvent.keyDown(note, { key: "Enter", ctrlKey: true });
  await waitFor(() => expect(bodyOf("POST /v1/messages/msg_2/reject")).toEqual({ note: "No." }));
  expect(await screen.findByText("Rejected, with your note to Claude Code")).toBeTruthy();
});

test("a thread opens with the focus on the message that waits, and its list gets it back", async () => {
  open("/review");
  fireEvent.click(await screen.findByRole("link", { name: /Order 4821/ }));
  const card = await screen.findByRole("article", { name: "To approve, Order 4821" });
  await waitFor(() => expect(document.activeElement).toBe(card));
  fireEvent.keyDown(document.body, { key: "Escape" });
  await waitFor(() =>
    expect(document.activeElement).toBe(screen.getByRole("link", { name: /Order 4821/ })),
  );
});

test("a thread where nothing waits opens with the focus on its subject", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [received] };
  open("/threads/thr_1");
  const subject = await screen.findByRole("heading", { name: "Order 4821" });
  await waitFor(() => expect(document.activeElement).toBe(subject));
});

test("the message that comes after a decision takes none for a moment, and leaves no step behind", async () => {
  const below = { ...waiting, id: "msg_5", thread_id: "thr_5", subject: "Invoice 2214" };
  replies["GET /v1/messages"] = page(summary(waiting), summary(below));
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [waiting] };
  replies["GET /v1/threads/thr_5"] = { id: "thr_5", data: [below] };
  replies["POST /v1/messages/msg_2/approve"] = () => {
    replies["GET /v1/messages"] = page(summary(below));
    return { ...waiting, status: "queued" };
  };
  replies["POST /v1/messages/msg_5/approve"] = { ...below, status: "queued" };
  const router = open("/threads/thr_1?review=approve#msg_2");
  fireEvent.click(await screen.findByRole("button", { name: "Approve and send" }));
  await waitFor(() => expect(router.state.location.pathname).toBe("/threads/thr_5"));
  fireEvent.click(await screen.findByRole("button", { name: "Approve and send" }));
  await pause(50);
  expect(sent("POST /v1/messages/msg_5/approve")).toBe(false);
  expect(router.history.length).toBe(1);
  await pause(300);
  press("Approve and send");
  await waitFor(() => expect(sent("POST /v1/messages/msg_5/approve")).toBe(true));
});

const heldMail: Message = {
  ...received,
  status: "held",
  reason: "Whoever opens this message can reset the password of an account",
  attachments: [{ index: 0, filename: "terms.pdf", content_type: "application/pdf", size: 900 }],
};

test("a held message is deleted from its bar after a question, and its file does not download there", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [heldMail] };
  replies["GET /v1/messages"] = page();
  replies["DELETE /v1/messages/msg_1"] = () => new Response(null, { status: 204 });
  const router = open("/threads/thr_1?tab=held#msg_1");
  const release = await screen.findByRole("button", { name: "Release to agents" });
  expect(release.className).toMatch(/bg-primary/);
  const files = screen.getByRole("list", { name: "Files" });
  expect(within(files).getByText("terms.pdf")).toBeTruthy();
  expect(within(files).queryByRole("link")).toBeNull();
  press("Delete");
  const dialog = await screen.findByRole("dialog", { name: "Delete message?" });
  expect(sent("DELETE /v1/messages/msg_1")).toBe(false);
  fireEvent.click(within(dialog).getByRole("button", { name: "Delete message" }));
  await waitFor(() => expect(sent("DELETE /v1/messages/msg_1")).toBe(true));
  await waitFor(() =>
    expect(router.state.location.pathname).toBe("/inboxes/support%40inbox.example.com"),
  );
});

test("a held message whose sender is forged is released by its button alone, which is not the filled one", async () => {
  const forged: Message = {
    ...heldMail,
    authentication: { result: "fail", spf: "fail", dkim: "none", dmarc: "reject" },
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [forged] };
  replies["POST /v1/messages/msg_1/release"] = { ...forged, status: "received" };
  open("/threads/thr_1#msg_1");
  const release = await screen.findByRole("button", { name: "Release to agents" });
  expect(release.className).not.toMatch(/bg-primary/);
  fireEvent.keyDown(document.body, { key: "Enter", ctrlKey: true });
  await pause(50);
  expect(sent("POST /v1/messages/msg_1/release")).toBe(false);
  fireEvent.click(release);
  expect(await screen.findByText("Released. Agents can read it now")).toBeTruthy();
});

test("a message that somebody else decides while it is open keeps its card and says who", async () => {
  open("/threads/thr_1#msg_2");
  await screen.findByRole("button", { name: "Approve and send" });
  replies["GET /v1/threads/thr_1"] = {
    id: "thr_1",
    data: [received, { ...waiting, status: "rejected", decided_by: marina.email }],
  };
  lookAgain();
  expect(await screen.findByText("marina@example.com rejected it")).toBeTruthy();
  expect(screen.getByRole("article", { name: "Rejected, Order 4821" })).toBeTruthy();
  expect(screen.getByText("I sent two new ones.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Approve and send" })).toBeNull();
});

test("a thread that does not load offers another try and the way back to its list", async () => {
  let fails = true;
  replies["GET /v1/threads/thr_1"] = () =>
    fails ? problem(500, "internal", "it broke") : { id: "thr_1", data: [received] };
  open("/threads/thr_1?review=held");
  expect(await screen.findByText("The thread did not load.")).toBeTruthy();
  for (const back of screen.getAllByRole("link", { name: "Back to the list" }))
    expect(back.getAttribute("href")).toBe("/review?tab=held");
  fails = false;
  press("Load it again");
  expect(await screen.findByText("Two glasses are broken.")).toBeTruthy();
});

test("a thread that is not there leads back to the list it was opened from", async () => {
  open("/threads/thr_404?review=approve");
  expect(await screen.findByText("The thread does not exist.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Load it again" })).toBeNull();
  for (const back of screen.getAllByRole("link", { name: "Back to the list" }))
    expect(back.getAttribute("href")).toBe("/review");
});

test("a list that stopped updating says so until it updates again", async () => {
  open("/review");
  await screen.findByRole("link", { name: /Order 4821/ });
  expect(screen.queryByText("Not updated")).toBeNull();
  replies["GET /v1/messages"] = () => problem(500, "internal", "the instance is busy");
  lookAgain();
  expect(await screen.findByText("Not updated")).toBeTruthy();
  expect(screen.getByRole("link", { name: /Order 4821/ })).toBeTruthy();
  replies["GET /v1/messages"] = page(summary(waiting));
  lookAgain();
  await waitFor(() => expect(screen.queryByText("Not updated")).toBeNull());
});

test("the bar of a thread repeats its subject while the one of the page is out of sight", async () => {
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: media.includes("max-width"),
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  let seen = (_: { isIntersecting: boolean }[]) => {};
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(callback: typeof seen) {
        seen = callback;
      }
      observe() {}
      disconnect() {}
    },
  );
  open("/threads/thr_1?review=approve#msg_2");
  await screen.findByRole("heading", { name: "Order 4821" });
  const again = screen.getAllByText("Order 4821").find((el) => el.closest("[aria-hidden]"));
  const bar = again?.parentElement;
  expect(bar?.className).toMatch(/opacity-0/);
  expect(within(bar as HTMLElement).getByText(inbox.address)).toBeTruthy();
  seen([{ isIntersecting: false }]);
  await waitFor(() => expect(bar?.className).toMatch(/opacity-100/));
  seen([{ isIntersecting: true }]);
  await waitFor(() => expect(bar?.className).toMatch(/opacity-0/));
});

test("the list of held mail says why each message is held", async () => {
  replies["GET /v1/messages"] = page({
    ...summary(heldMail),
    warnings: ["name_of_another", "misleading_link"],
  });
  open("/review?tab=held");
  const row = await screen.findByRole("link", { name: /Order 4821/ });
  expect(within(row).getByText("Has the name of another sender")).toBeTruthy();
  expect(within(row).queryByText("A link names another site")).toBeNull();
});

test("Review counts what is held, and opens it when nothing waits for approval", async () => {
  replies["GET /v1/instance"] = { ...instance, waiting_approval: 0, held: 2 };
  replies["GET /v1/messages"] = page(summary(heldMail));
  const router = open("/review");
  await waitFor(() => expect(router.state.location.search).toEqual({ tab: "held" }));
  await waitFor(() => expect(document.title).toBe("Held - Inbox"));
  const review = (await screen.findAllByRole("link", { name: /^Review/ }))[0] as HTMLElement;
  expect(within(review).getByText("2")).toBeTruthy();
  fireEvent.click(screen.getByRole("link", { name: /^To approve/ }));
  await waitFor(() => expect(router.state.location.search).toEqual({ tab: "approve" }));
  await waitFor(() => expect(document.title).toBe("To approve - Inbox"));
});

test("after the last message to approve, Review goes on to what is held", async () => {
  replies["POST /v1/messages/msg_2/approve"] = () => {
    replies["GET /v1/messages"] = page();
    return { ...waiting, status: "queued" };
  };
  const router = open("/threads/thr_1?review=approve#msg_2");
  fireEvent.click(await screen.findByRole("button", { name: "Approve and send" }));
  await waitFor(() => expect(router.state.location.search).toEqual({ tab: "held" }));
  expect(await screen.findByText("No held messages.")).toBeTruthy();
});

test("what a person approved and somebody else still has to comes last in Review", async () => {
  const other = { ...twice, id: "msg_3", thread_id: "thr_2", subject: "Invoice 2214" };
  replies["GET /v1/messages"] = page(summary({ ...twice, approvals: mine }), summary(other));
  open("/review");
  await screen.findByRole("link", { name: /Order 4821/ });
  const rows = screen.getAllByRole("link", { name: /Order 4821|Invoice 2214/ });
  expect(rows.map((row) => row.getAttribute("href"))).toEqual([
    "/threads/thr_2?review=approve#msg_3",
    "/threads/thr_1?review=approve#msg_2",
  ]);
});

test("an empty queue leads to Sending while sending is off", async () => {
  replies["GET /v1/instance"] = { ...instance, sending: "off", relay: undefined };
  replies["GET /v1/messages"] = page();
  open("/review?tab=approve");
  expect(await screen.findByText("Nothing waits for approval.")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Set up sending" }).getAttribute("href")).toBe(
    "/sending",
  );
});

test("a reply that was sent is shown, and one that waits says so", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [received] };
  replies["POST /v1/messages"] = { ...twice, id: "msg_7", approvals: mine };
  const router = open("/threads/thr_1?review=approve");
  await screen.findByLabelText("Reply to tiago@example.org");
  type("Reply to tiago@example.org", "They are on the way.");
  press("Send reply");
  await waitFor(() => expect(router.state.location.hash).toBe("msg_7"));
  expect(router.state.location.search).toEqual({ review: "approve" });
  expect(
    await screen.findAllByText("Another person approves it before it leaves"),
  ).not.toHaveLength(0);
});

test("Review searches its queues, and a thread opened from a search keeps it", async () => {
  const router = open("/review");
  await screen.findByRole("link", { name: /Order 4821/ });
  type("Search", "4821");
  await waitFor(() =>
    expect(
      calls.some((c) => c.route === "GET /v1/messages" && c.url.searchParams.get("q") === "4821"),
    ).toBe(true),
  );
  expect(router.state.location.search).toMatchObject({ q: "4821" });
  await waitFor(() =>
    expect(screen.getByRole("link", { name: /Order 4821/ }).getAttribute("href")).toBe(
      "/threads/thr_1?review=approve&q=4821#msg_2",
    ),
  );
  expect(screen.getByRole("link", { name: /^Held/ }).getAttribute("href")).toBe(
    "/review?tab=held&q=4821",
  );
});

test("a thread opened by its address has its list beside it and its bar whole before it loads", async () => {
  wideWindow();
  let answer = (_: unknown) => {};
  replies["GET /v1/threads/thr_1"] = () =>
    new Promise((done) => {
      answer = done;
    });
  open("/threads/thr_1");
  expect(await screen.findByRole("region", { name: "Messages" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Copy link" })).toHaveProperty("disabled", true);
  expect(screen.getByRole("button", { name: "Next" })).toHaveProperty("disabled", true);
  answer({ id: "thr_1", data: [received, waiting] });
  await screen.findByText("Two glasses are broken.");
  expect(screen.getByRole("button", { name: "Copy link" })).toHaveProperty("disabled", false);
});

test("a message opened from what the instance found stays in the queue", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [looked] };
  open("/threads/thr_1?review=approve#msg_2");
  const found = await screen.findByLabelText("What the instance found");
  expect(
    within(found)
      .getAllByRole("link", { name: "Show" })
      .map((show) => show.getAttribute("href")),
  ).toEqual(["/threads/thr_9?review=approve#msg_9", "/threads/thr_8?review=approve#msg_8"]);
});

test("Compose is not the filled button while a thread has one", async () => {
  const router = open("/inboxes/support@inbox.example.com");
  expect((await screen.findByRole("button", { name: "Compose" })).className).toMatch(/bg-primary/);
  fireEvent.click(await screen.findByRole("link", { name: /Order 4821/ }));
  await screen.findByRole("button", { name: "Approve and send" });
  expect(screen.getByRole("button", { name: "Compose" }).className).not.toMatch(/bg-primary/);
  await router.navigate({
    to: "/inboxes/$address",
    params: { address: inbox.address },
    search: { tab: "rules" },
  });
  await waitFor(() => expect(document.title).toBe("Rules of support@inbox.example.com - Inbox"));
  expect(screen.getByRole("button", { name: "Compose" }).className).not.toMatch(/bg-primary/);
});

test("a message says each thing about it once", async () => {
  const scanned: Message = {
    ...heldMail,
    reason: "The virus scanner found Doc.Sample-1 in it",
    virus: "Doc.Sample-1",
    warnings: [
      { check: "virus", detail: "the virus scanner found Doc.Sample-1 in it" },
      { check: "answers_elsewhere", detail: "it asks for answers at another address" },
    ],
  };
  const link = { url: "https://example.org/order", site: "example.org", origin: "new" } as const;
  const twiceLinked: Message = {
    ...waiting,
    id: "msg_6",
    review: { recipients: [], links: [link, link, { ...link, url: "https://example.org/pay" }] },
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [scanned, twiceLinked] };
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  expect(screen.getAllByText(/virus scanner found Doc.Sample-1/)).toHaveLength(1);
  expect(screen.getByText("It asks for answers at another address.")).toBeTruthy();
  const found = screen.getByLabelText("What the instance found");
  expect(within(found).getByRole("listitem").textContent).toBe("example.org, example.org");
});

test("a wrong address of a new message is named under To, in one sentence", async () => {
  replies["POST /v1/messages/check"] = () =>
    problem(422, "invalid", 'to: "not an address" is not an email address');
  open("/inboxes/support@inbox.example.com");
  fireEvent.click(await screen.findByRole("button", { name: "Compose" }));
  expect(screen.getByLabelText("Message").getAttribute("placeholder")).toBe("Message");
  type("To", "not an address, tiago@example.org");
  type("Subject", "Order 4821");
  type("Message", "It left today.");
  press("Send message");
  expect(await screen.findByText("Not an email address: not an address")).toBeTruthy();
  expect(bodyOf("POST /v1/messages/check")).toMatchObject({
    to: ["not an address", "tiago@example.org"],
  });
  expect(screen.queryByText("The message was not sent.")).toBeNull();
  await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText("To")));
});

test("both queues say why each message waits, in the words of the instance", async () => {
  replies["GET /v1/messages"] = page({ ...summary(waiting), reason: waiting.reason });
  open("/review?tab=approve");
  const row = await screen.findByRole("link", { name: /Order 4821/ });
  expect(within(row).getByText("This inbox sends only after a person approves")).toBeTruthy();
  cleanup();
  replies["GET /v1/messages"] = page({
    ...summary(heldMail),
    reason: "example.org did not send this message",
    warnings: ["name_of_another"],
  });
  open("/review?tab=held");
  const held = await screen.findByRole("link", { name: /Order 4821/ });
  expect(within(held).getByText("example.org did not send this message")).toBeTruthy();
  expect(within(held).queryByText("Has the name of another sender")).toBeNull();
});

test("Review counts what waits for the person, without what they approved already", async () => {
  replies["GET /v1/instance"] = { ...instance, waiting_approval: 3, waiting_for_you: 1, held: 2 };
  open("/review?tab=approve");
  const review = (await screen.findAllByRole("link", { name: /^Review/ }))[0] as HTMLElement;
  expect(within(review).getByText("3")).toBeTruthy();
  const tab = screen.getByRole("link", { name: /^To approve/ });
  expect(within(tab).getByText("1")).toBeTruthy();
  cleanup();
  replies["GET /v1/instance"] = { ...instance, waiting_approval: 2, waiting_for_you: 0, held: 1 };
  replies["GET /v1/messages"] = page(summary(heldMail));
  const router = open("/review");
  await waitFor(() => expect(router.state.location.search).toEqual({ tab: "held" }));
});

test("the activity says that a message was refused while sending is off", async () => {
  replies["GET /v1/activity"] = page({
    at: AT,
    actor: "Claude Code",
    actor_kind: "agent",
    action: "message.refused",
    subject: "",
    detail: "to ana@example.org from trial@localhost, sending is off",
  });
  open("/activity");
  const what = await screen.findByText("Refused a message");
  expect(what.textContent).toBe(
    "Refused a message to ana@example.org from trial@localhost, sending is off",
  );
});

test("the Server record of a domain has the addresses of the instance to copy", async () => {
  const server = {
    name: "Server",
    host: "A inbox.example.com",
    expected: "The address of this server",
    hint: true,
    status: "fail",
    detail: "No A or AAAA record",
  };
  replies["GET /v1/domains"] = page({
    ...direct,
    records: [{ ...server, ipv4: "203.0.113.7", ipv6: "2001:db8::7" }],
  });
  open("/domains/inbox.example.com");
  const four = await screen.findByText("203.0.113.7");
  expect(four.closest("button")?.getAttribute("title")).toBe("Copy");
  const six = screen.getByText("2001:db8::7");
  expect(six.closest("button")).toBeTruthy();
  expect(six.closest("button")?.parentElement?.textContent).toBe("AAAA2001:db8::7");
  expect(screen.queryByText("The IP address of this server")).toBeNull();
});

test("the account menu leads to the documentation of the version, at the page about the one on screen", async () => {
  const docs = "https://github.com/afluem/inbox/blob/v0.11.0/docs";
  replies["GET /v1/instance"] = { ...instance, docs_url: docs };
  const router = open("/agents");
  fireEvent.click(await screen.findByRole("button", { name: /ana@example.com/ }));
  const link = await screen.findByRole("menuitem", { name: "Documentation" });
  expect(link.getAttribute("href")).toBe(`${docs}/agents.md`);
  expect(link.getAttribute("target")).toBe("_blank");
  fireEvent.keyDown(link, { key: "Escape" });
  await router.navigate({ to: "/review" });
  fireEvent.click(await screen.findByRole("button", { name: /ana@example.com/ }));
  expect(
    (await screen.findByRole("menuitem", { name: "Documentation" })).getAttribute("href"),
  ).toBe(`${docs}/mail.md#what-a-person-looks-at-first`);
  cleanup();
  replies["GET /v1/instance"] = instance;
  open("/agents");
  fireEvent.click(await screen.findByRole("button", { name: /ana@example.com/ }));
  await screen.findByRole("menuitem", { name: "Account" });
  expect(screen.queryByRole("menuitem", { name: "Documentation" })).toBeNull();
});

test("a toast covers nothing, so the keys of a message work while one shows", async () => {
  const toast = document.createElement("div");
  toast.setAttribute("role", "dialog");
  toast.setAttribute("aria-modal", "false");
  document.body.append(toast);
  try {
    replies["POST /v1/messages/msg_2/approve"] = { ...waiting, status: "queued" };
    open("/threads/thr_1?review=approve#msg_2");
    await screen.findByRole("button", { name: "Approve and send" });
    fireEvent.keyDown(document.body, { key: "x" });
    expect(await screen.findByRole("dialog", { name: "Reject message?" })).toBeTruthy();
    cleanup();
    const router = open("/threads/thr_1?review=approve#msg_2");
    await screen.findByRole("button", { name: "Approve and send" });
    fireEvent.keyDown(document.body, { key: "Escape" });
    await waitFor(() => expect(router.state.location.pathname).toBe("/review"));
  } finally {
    toast.remove();
  }
});

test("the history of a message calls what waits by the name its queue has", async () => {
  replies["GET /v1/messages/msg_2/history"] = page({
    at: AT,
    kind: "waiting_approval",
    actor_kind: "system",
    actor: "instance",
    evidence: { reason: waiting.reason },
  });
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  fireEvent.click(screen.getAllByRole("button", { name: /Details/ }).at(-1) as HTMLElement);
  const history = await screen.findByRole("list", { name: "History" });
  expect(within(history).getByText("To approve")).toBeTruthy();
  expect(screen.queryByText("Waits for approval")).toBeNull();
});

test("a message without a subject says so among what the instance found, once", async () => {
  const unnamed: Message = {
    ...looked,
    subject: "",
    reason: "This inbox sends only after a person approves. This message has no subject",
    review: {
      ...looked.review,
      findings: [
        { check: "send_policy", detail: "This inbox sends only after a person approves" },
        { check: "no_subject", detail: "This message has no subject" },
      ],
    } as Message["review"],
  };
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [unnamed] };
  open("/threads/thr_1");
  const found = await screen.findByLabelText("What the instance found");
  expect(within(found).getByText("Subject")).toBeTruthy();
  expect(within(found).getByText("Recipients see no subject")).toBeTruthy();
  expect(screen.getByText("This inbox sends only after a person approves")).toBeTruthy();
  expect(screen.queryByText(/This message has no subject/)).toBeNull();
});

test("a new message says in the words of the console what it lacks, at each field", async () => {
  open("/inboxes/support@inbox.example.com");
  fireEvent.click(await screen.findByRole("button", { name: "Compose" }));
  press("Send message");
  expect(await screen.findAllByText("Fill this in.")).toHaveLength(3);
  expect(calls.some((c) => c.route === "POST /v1/messages/check")).toBe(false);
  expect(document.activeElement).toBe(screen.getByLabelText("To"));
  expect(screen.getByLabelText("To").closest("form")?.noValidate).toBe(true);
  fireEvent.input(screen.getByLabelText("To"), { target: { value: "tiago@example.org" } });
  expect(screen.getAllByText("Fill this in.")).toHaveLength(2);
});

test("a decision that fails interrupts a screen reader, and a reply and a rejection check themselves", async () => {
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [received, waiting] };
  replies["POST /v1/messages/msg_2/approve"] = () =>
    problem(409, "daily_limit", "this inbox sent its 100 messages of today");
  open("/threads/thr_1");
  await screen.findByText("I sent two new ones.");
  expect(screen.getByLabelText(/^Reply to/).closest("form")?.noValidate).toBe(true);
  press("Approve and send");
  const failure = await screen.findByText("Nothing was decided.");
  expect(failure.closest('[role="alert"]')).toBeTruthy();
  press("Reject");
  const dialog = await screen.findByRole("dialog", { name: "Reject message?" });
  expect(dialog.querySelector("form")?.noValidate).toBe(true);
});

test("the skip link goes to the thread while one is open, and to the list without one", async () => {
  open("/review?tab=approve");
  await screen.findByRole("link", { name: /Order 4821/ });
  fireEvent.click(screen.getByRole("button", { name: "Skip to content" }));
  expect(document.activeElement?.getAttribute("aria-label")).toBe("Messages");
  fireEvent.click(screen.getByRole("link", { name: /Order 4821/ }));
  await screen.findByRole("article", { name: "To approve, Order 4821" });
  expect(document.querySelectorAll("#content")).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Skip to content" }));
  expect(document.activeElement?.getAttribute("aria-label")).toBe("Thread");
});

test("a thread that its list does not have gives the focus to the title of the list when it closes", async () => {
  replies["GET /v1/messages"] = page();
  replies["GET /v1/threads/thr_1"] = { id: "thr_1", data: [received] };
  const router = open("/threads/thr_1?review=approve");
  const subject = await screen.findByRole("heading", { name: "Order 4821" });
  await waitFor(() => expect(document.activeElement).toBe(subject));
  fireEvent.keyDown(document.body, { key: "Escape" });
  await waitFor(() => expect(router.state.location.pathname).toBe("/review"));
  await waitFor(() =>
    expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Review" })),
  );
});
