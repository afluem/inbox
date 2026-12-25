import type {
  Access,
  HistoryEvent,
  Message,
  MessageStatus,
  Recipient,
  Role,
  SentFile,
  SentLink,
  Summary,
  Suppression,
} from "./api.ts";
import type { StatusKind } from "./kit/status.tsx";

/** A moment on the clock of the reader, as tables show it: "2026-12-23 15:44". Its tooltip has UTC. */
export const stamp = (iso: string, timeZone?: string) =>
  new Intl.DateTimeFormat("sv-SE", { dateStyle: "short", timeStyle: "short", timeZone }).format(
    new Date(iso),
  );

/** A moment in a list of mail: the hour today, the day this year, the date before it. */
export function when(iso: string, now = new Date(), timeZone?: string): string {
  const at = stamp(iso, timeZone);
  const today = stamp(now.toISOString(), timeZone);
  if (at.slice(0, 10) === today.slice(0, 10)) return at.slice(11);
  if (at.slice(0, 4) !== today.slice(0, 4)) return at.slice(0, 10);
  return new Intl.DateTimeFormat("en-US", { day: "numeric", month: "short", timeZone }).format(
    new Date(iso),
  );
}

/** How long something took: "4 s", "2 min". */
export function lasted(from: string, to: string): string {
  const seconds = Math.max(1, Math.round((Date.parse(to) - Date.parse(from)) / 1000));
  return seconds < 100 ? `${seconds} s` : `${Math.round(seconds / 60)} min`;
}

export function size(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

export const plural = (n: number, one: string, many = `${one}s`) =>
  `${n.toLocaleString("en-US")} ${n === 1 ? one : many}`;

export const STATUS: Record<MessageStatus, { kind: StatusKind; word: string }> = {
  received: { kind: "ok", word: "Received" },
  held: { kind: "warn", word: "Held" },
  waiting_approval: { kind: "warn", word: "Waits for approval" },
  queued: { kind: "info", word: "Sending" },
  sending: { kind: "info", word: "Sending" },
  sent: { kind: "ok", word: "Sent" },
  failed: { kind: "fail", word: "Failed" },
  bounced: { kind: "fail", word: "Bounced" },
  rejected: { kind: "unknown", word: "Rejected" },
  practice: { kind: "unknown", word: "Practice" },
};

/** What a message written in practice would have done, and why it would have waited. */
export const WOULD = {
  sent: { kind: "ok", word: "Would have been sent" },
  waited: { kind: "warn", word: "Would have waited" },
} as const;

/** Whether a message that two people approve waits for somebody else. */
export const approvedBy = (
  m: Pick<Summary, "approvals" | "approvals_needed">,
  me: string | undefined,
): boolean => (m.approvals_needed ?? 1) > 1 && (m.approvals ?? []).some((a) => a.by === me);

/** How far a message is that two people approve; undefined until somebody did. */
export function approvalOf(
  m: Pick<Summary, "approvals" | "approvals_needed">,
  me: string | undefined,
): { kind: StatusKind; word: string } | undefined {
  const given = m.approvals ?? [];
  if ((m.approvals_needed ?? 1) < 2 || !given.length) return undefined;
  return approvedBy(m, me)
    ? { kind: "ok", word: "Approved by you" }
    : { kind: "info", word: `${given.length} of ${m.approvals_needed} approved` };
}

/** Why a message is in its state, in one line; for one written in practice, what the rules would have done. */
export function reasonOf(m: Pick<Message, "status" | "reason" | "would_have">): string {
  if (m.status !== "practice") return m.reason ?? "";
  const kept = "Written in practice, so it did not leave.";
  return m.would_have === "waited"
    ? `${kept} It would have waited: ${m.reason ?? "a person decides"}`
    : `${kept} It would have been sent.`;
}

const MASKED = {
  card: "card numbers",
  iban: "IBANs",
  phone: "phone numbers",
  code: "one-time codes",
  custom: "listed words",
};

/** What the history of a message calls each thing that happened to it. */
export const EVENT: Record<HistoryEvent["kind"], { kind: StatusKind; word: string }> = {
  received: { kind: "ok", word: "Received" },
  held: { kind: "warn", word: "Held" },
  released: { kind: "ok", word: "Released" },
  written: { kind: "ok", word: "Written" },
  waiting_approval: { kind: "warn", word: "Waits for approval" },
  approved: { kind: "ok", word: "Approved" },
  rejected: { kind: "unknown", word: "Rejected" },
  handed: { kind: "ok", word: "Handed over" },
  delivered: { kind: "ok", word: "Delivered" },
  deferred: { kind: "info", word: "Tries again" },
  failed: { kind: "fail", word: "Failed" },
  bounced: { kind: "fail", word: "Bounced" },
  practice: { kind: "unknown", word: "Kept in practice" },
  redacted: { kind: "ok", word: "Masked for an agent" },
};

/** What a list says about a message: only what a person may act on. */
export const NOTABLE: ReadonlySet<MessageStatus> = new Set([
  "held",
  "waiting_approval",
  "failed",
  "bounced",
  "rejected",
  "practice",
]);

export const ACCESS: Record<Access, { label: string; hint: string }> = {
  read: { label: "Read", hint: "Reads mail and waits for it." },
  send: { label: "Read and send", hint: "Also writes, within the rules of each inbox." },
  manage: {
    label: "Manage",
    hint: "Also creates and deletes inboxes, deletes mail and downloads it as it came.",
  },
  ingest: { label: "Hand in mail", hint: "Only delivers mail received elsewhere. Reads nothing." },
};

export const ROLE: Record<Role, { label: string; hint: string }> = {
  reader: { label: "Reader", hint: "Reads mail, also what is held. Changes nothing." },
  approver: {
    label: "Approver",
    hint: "Reads mail, approves, rejects and releases it, and writes.",
  },
  admin: {
    label: "Administrator",
    hint: "Does everything: people, rules, agents, keys, domains and sending, in every inbox.",
  },
};

export const subjectOf = (m: { subject: string }) => m.subject || "(no subject)";

export const nameOf = (a: { address: string; name?: string }) => a.name || a.address;

/** Who a message in a list is with: the sender of a received one, the recipients of a sent one. */
export const partyOf = (m: Summary) =>
  m.direction === "inbound" ? nameOf(m.from) : `To ${m.to.join(", ")}`;

/** The results of the checks; mail between inboxes of the instance needs none. */
export function checksOf(a: NonNullable<Message["authentication"]>): string {
  if (a.result === "pass" && a.spf === "none" && a.dkim === "none")
    return "Sent by an inbox of this instance";
  const checks = `SPF ${a.spf}, DKIM ${a.dkim}, DMARC policy ${a.dmarc || "none"}`;
  return a.result === "pass" && !a.exact ? `${checks}, proved by a related domain` : checks;
}

const hostOf = (url: string) => {
  try {
    return new URL(url).hostname.replace(/^www\./, "");
  } catch {
    return url;
  }
};

/** What a person has to know before trusting a received message, a line each. */
export function warningsOf(m: Message): string[] {
  const warnings: string[] = [];
  if (m.lookalike_of)
    warnings.push(
      `${m.from.address.replace(/^.*@/, "")} looks like ${m.lookalike_of}, which this inbox trusts. It is another domain.`,
    );
  const misleading = (m.links ?? []).filter((l) => l.names);
  const [first] = misleading;
  if (first)
    warnings.push(
      `A link shows ${first.names} and goes to ${hostOf(first.url)}.${misleading.length > 1 ? ` ${plural(misleading.length - 1, "other link does", "other links do")} the same.` : ""}`,
    );
  else if (m.misleading_link) warnings.push("A link shows one site and goes to another.");
  if (m.hidden_text)
    warnings.push("This mail hides text from people. The text version leaves it out.");
  if (m.hidden_text_possible)
    warnings.push(
      "A style sheet may hide parts of this mail from people. The text version has them.",
    );
  return warnings;
}

const INSIDE: [type: RegExp, words: string, endings: RegExp][] = [
  [/^text\/html$/, "Contains HTML", /\.(x?html?|xht|shtml)$/i],
  [/^image\/svg/, "Contains an SVG image", /\.svgz?$/i],
  [/^image\//, "Contains an image", /\.(png|jpe?g|jfif|gif|webp|bmp|ico|tiff?|heic|avif)$/i],
  [/^text\/calendar$/, "Contains a calendar", /\.(ics|ical|ifb|vcs)$/i],
  [/^application\/pdf$/, "Contains a PDF", /\.(pdf|ai)$/i],
  [/^application\/(zip|gzip|x-rar)/, "Contains an archive", /\.(zip|t?gz|rar)$/i],
];

/** What a file is by its first bytes, when its name promises something else. */
export function insideOf(file: { filename: string; detected_type?: string }): string | undefined {
  const type = file.detected_type;
  const [, words, endings] = INSIDE.find(([known]) => type && known.test(type)) ?? [];
  return endings?.test(file.filename) ? undefined : words;
}

/** What the headers of a received message prove about its sender. */
export function senderStatus(m: Message): { kind: StatusKind; word: string } {
  if (m.trusted) return { kind: "ok", word: "Trusted sender" };
  if (m.authentication?.result === "pass" && !m.lookalike_of)
    return { kind: "ok", word: "Verified sender" };
  if (m.authentication?.result === "fail") return { kind: "fail", word: "Forged sender" };
  if (m.lookalike_of) return { kind: "warn", word: "Lookalike sender" };
  return { kind: "unknown", word: "Unverified sender" };
}

/** What the instance says about one part of a message to approve. Without a `kind` it needs no look. */
export interface Mark {
  kind?: StatusKind;
  word: string;
}

const RELATION: Record<Recipient["relation"], Mark> = {
  new: { kind: "warn", word: "New to this inbox" },
  writer: { word: "Sender of the message it answers" },
  thread: { word: "In the conversation" },
  known: { word: "Known to this inbox" },
};

/** Who a recipient is to the inbox. */
export function markOfRecipient(r: Recipient): Mark {
  if (r.trusted) return { word: "Trusted" };
  if (r.internal) return { word: "Inbox of this instance" };
  return RELATION[r.relation];
}

const ORIGIN: Record<SentLink["origin"], Mark> = {
  new: { word: "New" },
  thread: { word: "In the conversation" },
  allowed: { word: "Allowed site" },
};

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** A doubt about a link, which follows "a link", as words of their own. */
const plainly = (doubt: string) =>
  doubt
    .replace(/^that /, "")
    .replace(/^with /, "has ")
    .replace(/^whose /, "its ");

/** The checks whose findings show as a warning beside a link or a file. */
const MARKED = new Set(["calendar", "forwarded_file", "link", "remote_content", "risky_file"]);

/** Why a message to approve waits, apart from what the marks of its links and files say. */
export function whyOf(m: Pick<Message, "reason" | "review">): string {
  const found = m.review?.findings;
  if (!found?.length) return m.reason ?? "";
  const said = found.filter((f) => !MARKED.has(f.check)).map((f) => f.detail);
  return said.length ? said.join(". ") : "Look at what is marked below";
}

/** What a link does or hides, or else where it comes from. */
export function marksOfLink(l: SentLink): Mark[] {
  const marks: Mark[] = [];
  if (l.loads && l.origin !== "allowed")
    marks.push({ kind: "warn", word: "Loads when the message opens" });
  if (l.doubt) marks.push({ kind: "warn", word: capital(plainly(l.doubt)) });
  return marks.length ? marks : [ORIGIN[l.origin]];
}

const DOUBT: Record<NonNullable<SentFile["doubt"]>, string> = {
  calendar: "Calendar file",
  opens: "Can run a program or open a page",
  mail: "Another message",
  differs: "Not what its name says",
};

/** What a file is, and whether it arrived in the inbox before. */
export function markOfFile(f: SentFile): Mark {
  const words = [
    f.received ? "Arrived in this inbox" : "",
    f.doubt ? DOUBT[f.doubt] : "",
    f.detected ? `Really ${f.detected}` : "",
  ].filter(Boolean);
  return words.length ? { kind: "warn", word: words.join(", ") } : { word: "New" };
}

/** Why an address gets no mail. */
export const SUPPRESSED: Record<Suppression["reason"], string> = {
  bounce: "Does not exist",
  complaint: "Reported a message as spam",
  manual: "Added by a person",
};

const VIA = { smtp: "", ingest: "Handed in", local: "", test: "Test message" };

/** Why an event of a history happened, or what was known then, in one line. */
export function evidenceOf({ kind, evidence: e }: HistoryEvent): string {
  const replies = (e.replies ?? []).map((r) =>
    [r.recipient ? `${r.recipient}:` : "", r.code, r.enhanced_code, r.text]
      .filter(Boolean)
      .join(" "),
  );
  const parts: (string | false | undefined)[] = [];
  if (kind === "received")
    parts.push(
      e.via && VIA[e.via],
      e.authentication && checksOf(e.authentication),
      e.lookalike_of && `Looks like ${e.lookalike_of}`,
      e.misleading_link && "A link names another site",
      e.hidden_text_possible && "A style sheet may hide text",
    );
  else if (kind === "written") parts.push(e.to?.length ? `To ${e.to.join(", ")}` : "");
  else if (kind === "handed" || kind === "delivered")
    parts.push(e.through && `To ${e.through}`, ...replies);
  else if (kind === "deferred")
    parts.push(
      ...(replies.length ? replies : [e.reason]),
      e.next_attempt_at && `Next attempt ${stamp(e.next_attempt_at)}`,
    );
  else if (kind === "failed" || kind === "bounced")
    parts.push(...(replies.length ? replies : [e.reason]));
  else if (kind === "practice")
    parts.push(
      e.would_have === "waited" ? `Would have waited: ${e.reason}` : "Would have been sent",
    );
  else if (kind === "redacted")
    parts.push(
      e.reader && `Read by ${e.reader}`,
      (e.redacted ?? []).map((mask) => MASKED[mask]).join(", "),
    );
  else
    parts.push(
      kind === "approved" &&
        e.approvals_needed !== undefined &&
        `${e.approvals} of ${plural(e.approvals_needed, "person", "people")}`,
      e.note || (kind === "released" ? "" : e.reason),
    );
  return parts.filter(Boolean).join("; ");
}
