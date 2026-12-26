import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import {
  ArrowLeft,
  ChevronDown,
  ChevronUp,
  CircleX,
  Download,
  Ellipsis,
  Link2,
  X,
} from "lucide-react";
import { type ReactNode, useEffect, useId, useMemo, useRef, useState } from "react";
import { ask, client, type HistoryEvent, type Message } from "../api.ts";
import {
  ACCOUNT,
  approvalOf,
  approvedBy,
  checksOf,
  DECIDED,
  type Decision,
  EVENT,
  evidenceOf,
  followsOf,
  insideOf,
  markOf,
  nameOf,
  plural,
  reasonOf,
  relationOf,
  STATUS,
  screenedOf,
  senderStatus,
  size,
  stamp,
  subjectOf,
  warningsOf,
  when,
  whyOf,
} from "../format.ts";
import {
  A,
  Alert,
  Avatar,
  Button,
  type ButtonProps,
  Checkbox,
  CopyButton,
  CopyValue,
  cx,
  Dialog,
  Field,
  KeyValue,
  type KeyValueItem,
  LINK,
  Menu,
  Reveal,
  Segmented,
  Status,
  StatusIcon,
  Textarea,
  Timestamp,
  Tooltip,
  useShortcut,
} from "../kit/index.ts";
import { SENDING, threadPath } from "../paths.ts";
import { domainsQuery, historyQuery, instanceQuery, pageQuery, threadQuery } from "../queries.ts";
import {
  Confirm,
  FormError,
  isStill,
  LoadFailed,
  Proof,
  submitKeys,
  useAction,
  useMe,
  useRole,
  useTitle,
} from "../ui.tsx";
import { formattedOf } from "./formatted.tsx";
import { Review } from "./review.tsx";
import { Findings, useSend } from "./write.tsx";

/** The messages of a thread, loaded from its end. */
export const useThread = (id: string | undefined) =>
  useInfiniteQuery({ ...threadQuery(id ?? ""), enabled: Boolean(id) });

type OnDecided = (after: Message, decision: Decision) => unknown;

/** What a person decided about a message, and the message as it was before and is after. */
interface Verdict {
  decision: Decision;
  before: Message;
  after: Message;
}

function decide({ id, review }: Message, decision: Decision, note?: string) {
  const params = { path: { id } };
  if (decision === "approve")
    return ask(
      client.POST("/v1/messages/{id}/approve", {
        params,
        body: review?.digest ? { digest: review.digest } : {},
      }),
    );
  if (decision === "release") return ask(client.POST("/v1/messages/{id}/release", { params }));
  return ask(
    client.POST("/v1/messages/{id}/reject", {
      params,
      body: note?.trim() ? { note: note.trim() } : {},
    }),
  );
}

const useDecision = (message: Message, onDone: OnDecided) =>
  useAction({
    run: ({ kind, note }: { kind: Decision; note?: string }) => decide(message, kind, note),
    onDone: (after, { kind }) => onDone(after, kind),
  });

function Reject({ onReject }: { onReject: (note: string) => void }) {
  const [note, setNote] = useState("");
  return (
    <Dialog.Root>
      <Dialog.Trigger render={<Button />}>Reject</Dialog.Trigger>
      <Dialog.Popup>
        <Dialog.Body>
          <Dialog.Title>Reject message?</Dialog.Title>
          <Field label="Note to the agent">
            <Textarea
              maxLength={1000}
              placeholder="Ask for the invoice number first."
              value={note}
              onChange={(e) => setNote(e.currentTarget.value)}
            />
          </Field>
        </Dialog.Body>
        <Dialog.Footer>
          <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
          <Dialog.Close render={<Button variant="danger" onClick={() => onReject(note)} />}>
            Reject message
          </Dialog.Close>
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

/** What only a person does with a message that waits: send it or not, show it to agents or not. */
function Decide({
  message,
  decision,
}: {
  message: Message;
  decision: ReturnType<typeof useDecision>;
}) {
  const me = useMe();
  const pending = decision.isPending ? decision.variables.kind : undefined;
  const failure = (
    <div className="basis-full empty:hidden">
      <FormError title="Nothing was decided." error={decision.error} />
    </div>
  );
  if (message.status === "held")
    return (
      <>
        {failure}
        <Button
          variant="primary"
          loading={pending === "release"}
          onClick={() => decision.mutate({ kind: "release" })}
        >
          Release to agents
        </Button>
      </>
    );
  const given = message.approvals ?? [];
  const needed = message.approvals_needed ?? 1;
  const last = given.length + 1 >= needed;
  const mine = approvedBy(message, me);
  let state = "";
  if (mine) state = "You approved it. Another person has to.";
  else if (!last) state = "Another person approves it after you.";
  else if (needed > 1) state = `${given.map((a) => a.by).join(", ")} approved it.`;
  return (
    <>
      {failure}
      {mine ? null : (
        <Button
          variant="primary"
          loading={pending === "approve"}
          onClick={() => decision.mutate({ kind: "approve" })}
        >
          {last ? "Approve and send" : "Approve"}
        </Button>
      )}
      <Reject onReject={(note) => decision.mutate({ kind: "reject", note })} />
      {state ? (
        <span className="min-w-0 text-muted text-sm [overflow-wrap:anywhere]">{state}</span>
      ) : null}
      <Proof before={decision} />
    </>
  );
}

const addresses = (list: { address: string }[] | undefined) =>
  (list ?? []).map((a) => a.address).join(", ");

function facts(m: Message): KeyValueItem[] {
  const items: KeyValueItem[] = [
    { label: "From", value: m.from.address },
    { label: "To", value: addresses(m.to) || "-" },
  ];
  if (m.cc?.length) items.push({ label: "Cc", value: addresses(m.cc) });
  if (m.bcc?.length) items.push({ label: "Bcc", value: m.bcc.join(", ") });
  if (m.reply_to) items.push({ label: "Reply to", value: m.reply_to });
  const inbound = m.direction === "inbound";
  items.push({ label: inbound ? "Received" : "Written", value: stamp(m.created_at) });
  if (m.created_by) items.push({ label: "Written by", value: m.created_by });
  if (m.label) items.push({ label: "AI label", value: m.label });
  if (m.held_reason) items.push({ label: "Held", value: m.held_reason });
  if (m.decided_at) {
    const decided = m.status === "rejected" ? "Rejected" : "Approved";
    items.push({ label: inbound ? "Released" : decided, value: stamp(m.decided_at) });
  }
  const approved = (m.approvals ?? []).map((a) => a.by);
  if (approved.length > 1 || (approved.length && m.status !== "sent"))
    items.push({ label: "Approved by", value: approved.join(", ") });
  if (m.decided_by && !(approved.length > 1 && approved.includes(m.decided_by)))
    items.push({ label: "Decided by", value: m.decided_by });
  if (m.sent_at) items.push({ label: "Sent", value: stamp(m.sent_at) });
  const a = inbound ? m.authentication : undefined;
  if (a) items.push({ label: "Checks", value: checksOf(a) });
  if (inbound)
    items.push({
      label: "Sender",
      value: [senderStatus(m).word, relationOf(m)].filter(Boolean).join(". "),
    });
  if (m.account) items.push({ label: "Account", value: ACCOUNT[m.account] });
  if (m.codes?.length && m.expected) items.push({ label: "Code", value: "An agent waited for it" });
  if (m.removed_characters)
    items.push({ label: "Removed", value: plural(m.removed_characters, "invisible character") });
  if (m.not_scanned)
    items.push({ label: "Virus scanner", value: `Did not look: ${m.not_scanned}` });
  if (m.screening) items.push({ label: "Screening", value: screenedOf(m.screening) });
  return items;
}

const ACTOR = { person: "", api_key: "API key ", agent: "Agent ", system: "" };

function HistoryItem({ event, last }: { event: HistoryEvent; last: boolean }) {
  const { kind, word } = EVENT[event.kind];
  const evidence = evidenceOf(event);
  const who = event.actor_kind === "system" ? "Instance" : ACTOR[event.actor_kind] + event.actor;
  return (
    <li className="flex gap-2.5">
      <span className="flex flex-col items-center pt-0.5">
        <StatusIcon status={kind} />
        {last ? null : <span className="mt-1 w-px flex-1 bg-line-strong" />}
      </span>
      <div className={cx("min-w-0 flex-1 text-sm", !last && "pb-3")}>
        <div className="flex flex-wrap items-baseline gap-x-2">
          <span className="font-medium">{word}</span>
          <span className="min-w-0 text-muted [overflow-wrap:anywhere]">{who}</span>
          <span className="ml-auto text-muted">
            <Timestamp value={event.at}>{when(event.at)}</Timestamp>
          </span>
        </div>
        {evidence ? (
          <p dir="auto" className="text-muted [overflow-wrap:anywhere]">
            {evidence}
          </p>
        ) : null}
      </div>
    </li>
  );
}

/** What happened to a message and why, asked for when its details open. */
function History({ id, open }: { id: string; open: boolean }) {
  const query = useQuery({ ...historyQuery(id), enabled: open });
  const events = query.data?.data;
  if (!events?.length)
    return query.isError || events ? (
      <p className="text-muted text-sm">
        {events ? "No history was kept for this message." : "The history did not load."}
      </p>
    ) : null;
  return (
    <ol aria-label="History" className="arrive flex flex-col">
      {events.map((event, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: the events of a history do not move
        <HistoryItem key={i} event={event} last={i === events.length - 1} />
      ))}
    </ol>
  );
}

function MessageMenu({ message, onDeleted }: { message: Message; onDeleted: () => void }) {
  const deletes = useRole(message.status === "held" ? "approver" : "admin");
  const [asking, setAsking] = useState(false);
  const remove = useAction({
    run: () => ask(client.DELETE("/v1/messages/{id}", { params: { path: { id: message.id } } })),
    done: () => "Deleted the message",
    failed: "The message was not deleted.",
    onDone: onDeleted,
  });
  return (
    <>
      <Menu.Root>
        <Menu.Trigger
          render={<Button size="sm" variant="ghost" iconOnly aria-label="More actions" />}
        >
          <Ellipsis size={16} aria-hidden />
        </Menu.Trigger>
        <Menu.Popup align="end">
          <Menu.Item render={<a href={`/v1/messages/${message.id}/raw`} download />}>
            Download original
          </Menu.Item>
          {deletes ? (
            <>
              <Menu.Separator />
              <Menu.Item variant="danger" onClick={() => setAsking(true)}>
                Delete message
              </Menu.Item>
            </>
          ) : null}
        </Menu.Popup>
      </Menu.Root>
      <Confirm
        open={asking}
        onOpenChange={setAsking}
        title="Delete message?"
        action="Delete message"
        onConfirm={() => remove.mutate()}
      >
        It cannot be restored.
      </Confirm>
    </>
  );
}

const URLS = /(https?:\/\/[^\s<>"']*[^\s<>"'.,;:!?)\]])/g;

/** A text whose URLs open, each shown whole, so that a link never hides where it goes. */
function Linked({ text }: { text: string }) {
  return text.split(URLS).map((part, i) =>
    i % 2 === 1 ? (
      // biome-ignore lint/suspicious/noArrayIndexKey: the parts of a text do not move
      <a key={i} href={part} target="_blank" rel="noopener noreferrer nofollow" className={LINK}>
        {part}
      </a>
    ) : (
      part
    ),
  );
}

/** A text in its paragraphs. The links of a held message do not open. */
function Text({ message }: { message: Message }) {
  return message.text
    .trim()
    .split(/\r?\n(?:[ \t]*\r?\n)+/)
    .map((paragraph, i) => (
      // biome-ignore lint/suspicious/noArrayIndexKey: the paragraphs of a message do not move
      <p key={i} dir="auto" className="whitespace-pre-wrap">
        {message.status === "held" ? paragraph : <Linked text={paragraph} />}
      </p>
    ));
}

const READ = "flex flex-col gap-3.5 text-read [overflow-wrap:anywhere]";

/** The version people read. What the instance formatted has only one, since its HTML and its text say the same. One to approve opens on the HTML, which is what most recipients see. */
function Body({ message }: { message: Message }) {
  const waits = message.status === "waiting_approval";
  const [view, setView] = useState<"text" | "html">(waits && message.has_html ? "html" : "text");
  const { data: page } = useQuery({ ...pageQuery(message), enabled: Boolean(message.formatted) });
  const formatted = useMemo(() => (page ? formattedOf(page) : undefined), [page]);
  if (formatted) return <div className={READ}>{formatted}</div>;
  return (
    <>
      {message.html_left_out ? (
        <Alert title="Its HTML was left out, since it could hide the line that says an AI agent wrote it." />
      ) : null}
      {waits && message.text_differs ? (
        <Alert
          tone="warn"
          title="The HTML and the text say different things. Read both before you approve."
        />
      ) : null}
      {message.has_html ? (
        <Segmented
          label="Version"
          value={view}
          onValueChange={setView}
          options={[
            { value: "text", label: "Text" },
            { value: "html", label: "HTML" },
          ]}
        />
      ) : null}
      {view === "html" ? (
        <iframe
          title={`HTML of ${subjectOf(message)}`}
          src={`/v1/messages/${message.id}/html`}
          sandbox=""
          className="arrive h-[min(64dvh,620px)] min-h-80 w-full rounded-lg border border-line bg-white"
        />
      ) : (
        <div className={cx(READ, message.has_html && "arrive")}>
          {message.text ? <Text message={message} /> : <span className="text-muted">No text</span>}
        </div>
      )}
      {message.truncated ? (
        <Alert title="The text is cut here. The original has all of it." />
      ) : null}
    </>
  );
}

function Files({ message: m }: { message: Message }) {
  if (!m.attachments?.length) return null;
  return (
    <ul aria-label="Files" className="flex flex-wrap gap-2">
      {m.attachments.map((file) => {
        const name = file.filename || `File ${file.index + 1}`;
        const inside = insideOf(file);
        return (
          <li key={file.index} className="min-w-0 max-w-full">
            <a
              href={`/v1/messages/${m.id}/attachments/${file.index}`}
              download={file.filename}
              title={file.detected_type ?? file.content_type}
              className="flex h-9 items-center gap-2.5 rounded-md border border-line-strong px-3 transition-colors duration-100 hover:bg-hover pointer-coarse:h-11"
            >
              <span className="truncate font-medium text-sm">{name}</span>
              <span className="shrink-0 text-muted text-sm">{size(file.size)}</span>
              {inside ? <Status status="warn">{inside}</Status> : null}
              <Download size={14} aria-label="Download" className="text-muted" />
            </a>
          </li>
        );
      })}
    </ul>
  );
}

const Code = ({ children }: { children: string }) => (
  <div className="flex w-fit items-center gap-3 rounded-lg bg-sunken px-3.5 py-2">
    <span className="text-muted text-sm">Code</span>
    <CopyValue mono>{children}</CopyValue>
  </div>
);

/** The card of a message that waits, and what it turns into once a person decided. */
const CARD = {
  warn: { border: "border-warn-line", wash: "bg-warn-wash" },
  ok: { border: "border-ok-line", wash: "bg-ok-wash" },
  unknown: { border: "border-line-strong", wash: "bg-sunken" },
} as const;

const RETURNED = new Set<Message["status"]>(["failed", "bounced"]);

function MessageView({
  message,
  onDecided,
  onDeleted,
}: {
  message: Message;
  onDecided: OnDecided;
  onDeleted: () => void;
}) {
  const [verdict, setVerdict] = useState<Verdict>();
  const decided = RETURNED.has(message.status) ? undefined : verdict;
  const m = decided?.before ?? message;
  const decision = useDecision(m, (after, kind) => {
    setVerdict({ decision: kind, before: m, after });
    return onDecided(after, kind);
  });
  const [open, setOpen] = useState(false);
  const decides = useRole("approver");
  const approval = approvalOf(m, useMe());
  const details = useId();
  const own = m.direction === "outbound";
  const undecided = m.status === "held" || m.status === "waiting_approval";
  const mark = markOf(m);
  const warnings = warningsOf(m);
  const word = decided ? DECIDED[decided.decision] : STATUS[m.status];
  const card = CARD[word.kind as keyof typeof CARD];
  const name = nameOf(m.from);
  const copies = (m.cc?.length ?? 0) + (m.bcc?.length ?? 0);
  const content = (
    <>
      <header className="flex items-start gap-3">
        <Avatar name={name} own={own} />
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-baseline gap-2">
            <span className="truncate font-medium">{name}</span>
            {m.from.name ? (
              <span className="truncate text-muted text-sm max-sm:hidden">{m.from.address}</span>
            ) : null}
          </div>
          <div className="flex min-w-0 flex-wrap items-center gap-x-3">
            <button
              type="button"
              aria-expanded={open}
              aria-controls={details}
              onClick={() => setOpen(!open)}
              className="-mx-1 flex min-h-6 min-w-0 max-w-full items-center gap-1 rounded-sm px-1 text-muted text-sm hover:text-ink pointer-coarse:min-h-7"
            >
              {m.review && undecided ? (
                "Details"
              ) : (
                <>
                  <span className="truncate">{`to ${addresses(m.to) || "-"}`}</span>
                  {copies ? <span className="shrink-0">{`+${copies} in copy`}</span> : null}
                  <span className="sr-only">Details</span>
                </>
              )}
              <ChevronDown
                size={14}
                aria-hidden
                className={cx(
                  "transition-transform duration-200 ease-swift motion-reduce:transition-none",
                  open && "rotate-180",
                )}
              />
            </button>
            {own && m.created_by ? (
              <span className="text-muted text-sm">{`by ${m.created_by}`}</span>
            ) : null}
            {mark && !(own && undecided) ? <Status status={mark.kind}>{mark.word}</Status> : null}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-1.5 text-muted text-sm">
          <Timestamp value={m.created_at}>{when(m.created_at)}</Timestamp>
          <MessageMenu message={m} onDeleted={onDeleted} />
        </div>
      </header>
      <div className="flex min-w-0 flex-col gap-4 sm:pl-11">
        <Reveal id={details} open={open}>
          <div className="flex flex-col gap-4 rounded-lg bg-sunken p-4">
            <KeyValue items={facts(m)} />
            {m.review && !undecided ? <Review message={m} review={m.review} /> : null}
            <History id={m.id} open={open} />
          </div>
        </Reveal>
        {!undecided && reasonOf(m) ? (
          <Alert tone={mark?.kind === "fail" ? "fail" : "info"} title={reasonOf(m)} />
        ) : null}
        {m.note ? <Alert title={m.note}>{`Note from ${m.decided_by ?? "a person"}`}</Alert> : null}
        {m.screening?.note ? (
          <Alert title="The screening program wrote:">{m.screening.note}</Alert>
        ) : null}
        {warnings.length ? (
          <Alert
            tone="warn"
            title={warnings.map((warning) => (
              <span key={warning} className="block not-first:mt-1">
                {warning}
              </span>
            ))}
          />
        ) : null}
        {(m.status === "held" ? [] : (m.codes ?? [])).map((code) => (
          <Code key={code}>{code}</Code>
        ))}
        <Body message={m} />
        <Files message={m} />
      </div>
    </>
  );
  if (!undecided)
    return (
      <article id={m.id} className="flex scroll-mt-4 flex-col gap-4 py-7">
        <FormError title="Nothing was decided." error={decision.error} />
        {content}
      </article>
    );
  return (
    <article
      id={m.id}
      className={cx(
        "my-4 scroll-mt-4 overflow-clip rounded-xl border transition-colors duration-300",
        card.border,
      )}
    >
      <div
        className={cx(
          "flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 transition-colors duration-300 sm:px-5",
          card.wash,
        )}
      >
        <Status status={word.kind}>
          <span className="font-medium text-ink">{word.word}</span>
        </Status>
        {whyOf(m) ? (
          <span className="min-w-0 text-muted text-sm [overflow-wrap:anywhere]">{whyOf(m)}</span>
        ) : null}
        {m.found_in ? (
          <A href={threadPath(m.found_in.thread_id, m.found_in.id)} className={cx(LINK, "text-sm")}>
            Show where it arrived
          </A>
        ) : null}
        {approval && !decides ? <Status status={approval.kind}>{approval.word}</Status> : null}
      </div>
      {m.review ? (
        <div className="border-line border-b px-4 py-2.5 sm:px-5">
          <Review message={m} review={m.review} />
        </div>
      ) : null}
      <div className="flex flex-col gap-4 p-4 sm:p-5">{content}</div>
      {decides ? (
        <div className="sticky bottom-0 flex flex-wrap items-center gap-2 border-line border-t bg-surface px-4 py-3 sm:px-5">
          <span role="status" className="contents">
            {decided ? (
              <span className="flex min-h-8 min-w-0 items-center gap-2 font-medium pointer-coarse:min-h-11">
                <span className="land">
                  {decided.decision === "reject" ? (
                    <CircleX size={18} aria-hidden className="text-muted" />
                  ) : (
                    <StatusIcon status={word.kind} size={18} />
                  )}
                </span>
                <span className="arrive min-w-0 [overflow-wrap:anywhere]">
                  {followsOf(
                    message.status === decided.before.status ? decided.after : message,
                    decided.decision,
                  )}
                </span>
              </span>
            ) : null}
          </span>
          {decided ? null : <Decide message={m} decision={decision} />}
        </div>
      ) : null}
    </article>
  );
}

/** Who else a message names, besides its inbox and who an answer goes to. */
function othersOf(m: Message, answered: string): string[] {
  const own = (address: string) => address.replace(/\+[^@]*@/, "@") === m.inbox;
  const named = [...m.to, ...(m.cc ?? [])].map((a) => a.address.toLowerCase());
  return [...new Set(named)].filter((a) => !own(a) && a !== answered.toLowerCase());
}

/** A person's own answer. It leaves at once, unless two people approve what the inbox sends. */
function Reply({ to, primary, go }: { to: Message; primary: boolean; go: (href: string) => void }) {
  const [text, setText] = useState("");
  const [everyone, setEveryone] = useState(false);
  const sendingOff = useQuery(instanceQuery()).data?.sending === "off";
  const admin = useRole("admin");
  const domains = useQuery(domainsQuery()).data?.data;
  const field = useRef<HTMLTextAreaElement>(null);
  const address = to.reply_to || to.from.address;
  const others = othersOf(to, address);
  const { send, findings, changed } = useSend({ onDone: () => setText("") });
  useShortcut({
    keys: "r",
    description: "Reply",
    group: "Mail",
    run: () => field.current?.focus(),
  });
  if (sendingOff && domains && !domains.some((d) => address.endsWith(`@${d.name}`)))
    return (
      <Alert
        title={`Sending is off, so a reply cannot reach ${address}.`}
        action={
          admin ? (
            <Button size="sm" onClick={() => go(SENDING)}>
              Set up sending
            </Button>
          ) : undefined
        }
      />
    );
  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        send.mutate({ in_reply_to: to.id, text, ...(everyone ? { reply_all: true } : {}) });
      }}
    >
      <FormError title="The reply was not sent." error={send.error} />
      <Findings of={findings} />
      <span className="sr-only" role="status">
        {send.data && !text
          ? send.data.status === "waiting_approval"
            ? "Another person approves the reply before it leaves"
            : `Replied to ${address}`
          : ""}
      </span>
      {others.length ? (
        <Checkbox
          label={`Reply also to ${others.join(", ")}`}
          checked={everyone}
          onChange={(e) => {
            setEveryone(e.currentTarget.checked);
            changed();
          }}
        />
      ) : null}
      <div className="flex items-end gap-2 rounded-xl border border-line-strong bg-surface p-1.5 pl-3.5 shadow-control focus-within:border-focus focus-within:outline-1 focus-within:outline-focus">
        <textarea
          ref={field}
          dir="auto"
          required
          rows={1}
          aria-label={`Reply to ${address}`}
          placeholder={`Reply to ${address}`}
          className="field-sizing-content scroll-quiet block max-h-[40dvh] min-h-8 w-full min-w-0 resize-none bg-transparent py-1.5 outline-none placeholder:truncate pointer-coarse:min-h-10 pointer-coarse:py-2 pointer-coarse:text-[16px]"
          value={text}
          onChange={(e) => {
            setText(e.currentTarget.value);
            changed();
          }}
          onKeyDown={submitKeys}
        />
        <Button
          type="submit"
          variant={primary ? "primary" : "secondary"}
          disabled={!text.trim()}
          loading={send.isPending}
        >
          {findings.length ? "Send anyway" : "Send reply"}
        </Button>
      </div>
    </form>
  );
}

function BarButton({
  label,
  keys,
  children,
  ...rest
}: ButtonProps & { label: string; keys?: string }) {
  return (
    <Tooltip label={label} keys={keys}>
      <Button variant="ghost" iconOnly aria-label={label} {...rest}>
        {children}
      </Button>
    </Tooltip>
  );
}

/** A thread: its messages in order, what waits for a person among them, and an answer. */
export function ThreadView({
  id,
  anchor,
  split,
  back,
  before,
  after,
  onDecided,
  onEmpty,
  go,
}: {
  id: string;
  anchor: string;
  /** Whether its list is beside it. */
  split: boolean;
  back: string;
  before?: string;
  after?: string;
  /** What the page does about a decision, before everything on it is read again. */
  onDecided: OnDecided;
  /** Its last message was deleted. */
  onEmpty: () => void;
  go: (href: string) => void;
}) {
  const query = useThread(id);
  const writes = useRole("approver");
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = query;
  const messages = useMemo(
    () => query.data?.pages.toReversed().flatMap((page) => page.data),
    [query.data],
  );
  const first = messages?.[0];
  const title = first ? subjectOf(first).replace(/^re: /i, "") : "Thread";
  useTitle(first ? title : undefined);

  const scrolled = useRef("");
  useEffect(() => {
    if (!anchor || !messages || scrolled.current === anchor) return;
    if (hasNextPage && !messages.some((m) => m.id === anchor)) {
      if (!isFetchingNextPage) void fetchNextPage();
      return;
    }
    const moved = Boolean(scrolled.current);
    scrolled.current = anchor;
    if (messages[0]?.id !== anchor)
      document
        .getElementById(anchor)
        ?.scrollIntoView({ block: "start", behavior: moved && !isStill() ? "smooth" : "auto" });
  }, [anchor, messages, hasNextPage, isFetchingNextPage, fetchNextPage]);

  const answered = messages?.findLast(
    (m) => m.direction === "inbound" && m.status === "received" && !m.test,
  );
  const undecided = messages?.some((m) => m.status === "held" || m.status === "waiting_approval");
  let content: ReactNode = null;
  if (messages && first)
    content = (
      <div className="mx-auto flex min-h-full w-full max-w-[760px] flex-col px-4 sm:px-8">
        <h1 dir="auto" className="pt-6 font-medium text-xl [overflow-wrap:anywhere] sm:pt-8">
          {title}
        </h1>
        {hasNextPage ? (
          <div className="pt-4">
            <Button size="sm" loading={isFetchingNextPage} onClick={() => void fetchNextPage()}>
              Show earlier messages
            </Button>
          </div>
        ) : null}
        <div className="flex-1 pb-4 [&>article:not(.rounded-xl)+article:not(.rounded-xl)]:border-line [&>article:not(.rounded-xl)+article:not(.rounded-xl)]:border-t">
          {messages.map((m) => (
            <MessageView
              key={m.id}
              message={m}
              onDecided={onDecided}
              onDeleted={() => {
                if (messages.length === 1) onEmpty();
              }}
            />
          ))}
        </div>
        {answered && writes ? (
          <div className={cx("bg-surface pb-4 sm:pb-6", !undecided && "sticky bottom-0")}>
            <Reply key={answered.id} to={answered} primary={!undecided} go={go} />
          </div>
        ) : null}
      </div>
    );
  else if (query.isError) content = <LoadFailed what="The thread" error={query.error} />;
  return (
    <section
      aria-label="Thread"
      className="flex min-h-0 min-w-0 flex-1 flex-col bg-surface [view-transition-name:mail-thread]"
    >
      <div className="flex h-12 shrink-0 items-center gap-0.5 border-line border-b px-2">
        <Tooltip label={split ? "Close" : "Back to the list"} keys="escape">
          <Button
            variant="ghost"
            iconOnly
            aria-label={split ? "Close" : "Back to the list"}
            render={<A href={back} />}
          >
            {split ? <X size={17} aria-hidden /> : <ArrowLeft size={17} aria-hidden />}
          </Button>
        </Tooltip>
        <span className="flex-1" />
        <BarButton
          label="Previous"
          keys="k"
          disabled={!before}
          onClick={() => before && go(before)}
        >
          <ChevronUp size={17} aria-hidden />
        </BarButton>
        <BarButton label="Next" keys="j" disabled={!after} onClick={() => after && go(after)}>
          <ChevronDown size={17} aria-hidden />
        </BarButton>
        {first ? (
          <CopyButton value={first.url.replace(/#.*$/, "")} label="Copy link" icon={Link2} />
        ) : null}
      </div>
      <div
        data-scroll-restoration-id={id}
        className="scroll-quiet relative min-h-0 flex-1 overflow-y-auto"
      >
        {content}
      </div>
    </section>
  );
}
