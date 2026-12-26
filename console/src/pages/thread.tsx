import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import {
  ArrowLeft,
  ChevronDown,
  ChevronUp,
  Download,
  Ellipsis,
  Info,
  Link2,
  X,
} from "lucide-react";
import {
  type KeyboardEvent,
  type MouseEvent,
  type ReactElement,
  type ReactNode,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { ApiError, ask, client, errorText, type HistoryEvent, type Message } from "../api.ts";
import {
  ACCOUNT,
  approvalOf,
  approvedBy,
  checksOf,
  DECIDED,
  type Decision,
  decidedOf,
  decisionOf,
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
  sameLine,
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
  EmptyState,
  Field,
  Kbd,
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
import { type Going, type Place, SENDING, threadPath } from "../paths.ts";
import { domainsQuery, historyQuery, instanceQuery, pageQuery, threadQuery } from "../queries.ts";
import {
  Confirm,
  FormError,
  isStill,
  Proof,
  submitKeys,
  useAction,
  useMe,
  usePhone,
  useRole,
  useTitle,
} from "../ui.tsx";
import { formattedOf } from "./formatted.tsx";
import { Loading } from "./mail-list.tsx";
import { Review } from "./review.tsx";
import { Findings, useSend } from "./write.tsx";

/** The messages of a thread, loaded from its end. */
export const useThread = (id: string | undefined) =>
  useInfiniteQuery({ ...threadQuery(id ?? ""), enabled: Boolean(id) });

/** What became of a message that waited: what was decided, when this console knows it, and whether the message left its queue. */
export interface Decided {
  decision?: Decision;
  leaves: boolean;
}

type OnDecided = (id: string, decided: Decided) => unknown;

/** What a person decided about a message, and the message as it was before and is after. */
interface Verdict {
  decision: Decision;
  before: Message;
  after: Message;
}

const waits = (m: Pick<Message, "status">) =>
  m.status === "held" || m.status === "waiting_approval";

/** The refusals that say a message was decided already, by somebody else or by the person before. */
const SETTLED = new Set(["not_waiting", "not_held", "already_approved"]);

const settledElsewhere = (error: unknown): error is ApiError =>
  error instanceof ApiError && error.status === 409 && SETTLED.has(error.code);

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

const useDecision = (message: Message, onDone: (after: Message, decision: Decision) => unknown) =>
  useAction({
    run: ({ kind, note }: { kind: Decision; note?: string }) => decide(message, kind, note),
    onDone: (after, { kind }) => onDone(after, kind),
  });

const useRemove = (message: Message, onDeleted: () => void) =>
  useAction({
    run: () => ask(client.DELETE("/v1/messages/{id}", { params: { path: { id: message.id } } })),
    done: () => "Deleted the message",
    failed: "The message was not deleted.",
    onDone: onDeleted,
  });

const REJECT = ["Reject without a note", "Reject message"];

function Reject({
  open,
  onOpenChange,
  onReject,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onReject: (note: string) => void;
}) {
  const [note, setNote] = useState("");
  const says = REJECT[note.trim() ? 1 : 0];
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Popup>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            event.stopPropagation();
            onOpenChange(false);
            onReject(note);
          }}
        >
          <Dialog.Body>
            <Dialog.Title>Reject message?</Dialog.Title>
            <Field label="Note to the agent">
              <Textarea
                maxLength={1000}
                value={note}
                onChange={(e) => setNote(e.currentTarget.value)}
                onKeyDown={submitKeys}
              />
            </Field>
          </Dialog.Body>
          <Dialog.Footer>
            <Kbd keys="mod+enter" className="mr-1 pointer-coarse:hidden" />
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="danger" type="submit">
              <span className="grid text-center">
                {REJECT.map((label) => (
                  <span
                    key={label}
                    aria-hidden={label === says ? undefined : true}
                    className={cx("col-start-1 row-start-1", label !== says && "invisible")}
                  >
                    {label}
                  </span>
                ))}
              </span>
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

/** Whether something covers the page or takes what a person types, so that a key is not meant for a message. */
const elsewhere = () =>
  Boolean(document.querySelector('[role="dialog"]:not([aria-modal="false"]), [role="menu"]')) ||
  (document.activeElement instanceof HTMLElement &&
    (document.activeElement.isContentEditable ||
      /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName)));

/** A key held down presses a button once. */
const ONCE = {
  onKeyDown: (event: KeyboardEvent) => {
    if (event.repeat) event.preventDefault();
  },
};

/** A button of a decision, which names its keys to who points at it while they work. */
const Keyed = ({
  label,
  keys,
  children,
}: {
  label: string;
  keys?: string;
  children: ReactElement<Record<string, unknown>>;
}) =>
  keys ? (
    <Tooltip label={label} keys={keys}>
      {children}
    </Tooltip>
  ) : (
    children
  );

/**
 * What only a person does with a message that waits: send it or not, show it
 * to agents or delete it. Command and Enter approve or release the message the
 * page is at, and X opens the rejection. A message whose sender is forged or
 * that has a virus is released by its button alone, which is not the filled one.
 */
function Decide({
  message,
  decision,
  keys,
  guarded,
  onDeleted,
}: {
  message: Message;
  decision: ReturnType<typeof useDecision>;
  /** Whether the keys decide about this message. */
  keys: boolean;
  /** Whether the message has just come, and takes no decision yet. */
  guarded: () => boolean;
  onDeleted: () => void;
}) {
  const me = useMe();
  const [rejecting, setRejecting] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const reject = useRef<HTMLButtonElement>(null);
  const remove = useRemove(message, onDeleted);
  const pending = decision.isPending ? decision.variables.kind : undefined;
  const held = message.status === "held";
  const risky = senderStatus(message).kind === "fail" || Boolean(message.virus);
  const given = message.approvals ?? [];
  const needed = message.approvals_needed ?? 1;
  const last = given.length + 1 >= needed;
  const mine = approvedBy(message, me);
  const label = held ? "Release to agents" : last ? "Approve and send" : "Approve";
  const act = () => {
    if (guarded() || decision.isPending) return;
    decision.mutate({ kind: held ? "release" : "approve" });
  };
  const byKey = keys && (held ? !risky : !mine);
  useShortcut(
    byKey
      ? {
          keys: "mod+enter",
          description: label,
          group: "Mail",
          run: () => {
            if (!elsewhere()) act();
          },
        }
      : undefined,
  );
  useShortcut(
    keys && !held
      ? {
          keys: "x",
          description: "Reject",
          group: "Mail",
          run: () => {
            if (guarded()) return;
            reject.current?.focus({ preventScroll: true });
            setRejecting(true);
          },
        }
      : undefined,
  );
  const failure = (
    <div className="basis-full empty:hidden">
      <FormError title="Nothing was decided." error={decision.error} />
    </div>
  );
  if (held)
    return (
      <>
        {failure}
        <Keyed label={label} keys={byKey ? "mod+enter" : undefined}>
          <Button
            variant={risky ? "secondary" : "primary"}
            loading={pending === "release"}
            onClick={act}
            {...ONCE}
          >
            {label}
          </Button>
        </Keyed>
        <Button
          loading={remove.isPending}
          onClick={() => {
            if (!guarded()) setDeleting(true);
          }}
          {...ONCE}
        >
          Delete
        </Button>
        <Confirm
          open={deleting}
          onOpenChange={setDeleting}
          title="Delete message?"
          action="Delete message"
          onConfirm={() => remove.mutate()}
        >
          It cannot be restored.
        </Confirm>
      </>
    );
  let state = "";
  if (mine) state = "You approved it. Another person has to.";
  else if (!last) state = "Another person approves it after you.";
  else if (needed > 1) state = `${given.map((a) => a.by).join(", ")} approved it.`;
  return (
    <>
      {failure}
      {mine ? null : (
        <Keyed label={label} keys={byKey ? "mod+enter" : undefined}>
          <Button variant="primary" loading={pending === "approve"} onClick={act} {...ONCE}>
            {label}
          </Button>
        </Keyed>
      )}
      <Keyed label="Reject" keys={keys ? "x" : undefined}>
        <Button
          ref={reject}
          loading={pending === "reject"}
          onClick={() => {
            if (!guarded()) setRejecting(true);
          }}
          {...ONCE}
        >
          Reject
        </Button>
      </Keyed>
      <Reject
        open={rejecting}
        onOpenChange={setRejecting}
        onReject={(note) => decision.mutate({ kind: "reject", note })}
      />
      {state ? (
        <span className="min-w-0 text-muted text-sm [overflow-wrap:anywhere]">{state}</span>
      ) : null}
      <Proof before={decision} />
    </>
  );
}

const addresses = (list: { address: string }[] | undefined) =>
  (list ?? []).map((a) => a.address).join(", ");

/** What the details say of a message, beside what happened to it, which its history says. */
function facts(m: Message, marked: boolean): KeyValueItem[] {
  const items: KeyValueItem[] = [
    { label: "From", value: m.from.address },
    { label: "To", value: addresses(m.to) || "-" },
  ];
  if (m.cc?.length) items.push({ label: "Cc", value: addresses(m.cc) });
  if (m.bcc?.length) items.push({ label: "Bcc", value: m.bcc.join(", ") });
  if (m.reply_to) items.push({ label: "Reply to", value: m.reply_to });
  if (m.label) items.push({ label: "AI label", value: m.label });
  const inbound = m.direction === "inbound";
  const a = inbound ? m.authentication : undefined;
  if (a) items.push({ label: "Checks", value: checksOf(a) });
  const sender = [marked ? "" : senderStatus(m).word, relationOf(m)].filter(Boolean).join(". ");
  if (inbound && sender) items.push({ label: "Sender", value: sender });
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

function HistoryItem({
  event,
  last,
  known,
}: {
  event: HistoryEvent;
  last: boolean;
  /** What the details say already, which an event does not say again. */
  known: string;
}) {
  const { kind, word } = EVENT[event.kind];
  const said = evidenceOf(event);
  const evidence = sameLine(said, known) ? "" : said;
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
            <Timestamp value={event.at}>{stamp(event.at)}</Timestamp>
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
function History({ id, open, known }: { id: string; open: boolean; known: string }) {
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
        <HistoryItem key={i} event={event} last={i === events.length - 1} known={known} />
      ))}
    </ol>
  );
}

function MessageMenu({ message, onDeleted }: { message: Message; onDeleted: () => void }) {
  const deletes = useRole(message.status === "held" ? "approver" : "admin");
  const [asking, setAsking] = useState(false);
  const remove = useRemove(message, onDeleted);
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

const FILE = "flex h-9 items-center gap-2.5 rounded-md border border-line-strong px-3";

/** The files of a message. The ones of a held message do not download here, as its links do not open. */
function Files({ message: m }: { message: Message }) {
  if (!m.attachments?.length) return null;
  return (
    <ul aria-label="Files" className="flex flex-wrap gap-2">
      {m.attachments.map((file) => {
        const name = file.filename || `File ${file.index + 1}`;
        const inside = insideOf(file);
        return (
          <li key={file.index} className="min-w-0 max-w-full">
            {m.status === "held" ? (
              <span title={file.detected_type ?? file.content_type} className={FILE}>
                <span className="truncate font-medium text-sm">{name}</span>
                <span className="shrink-0 text-muted text-sm">{size(file.size)}</span>
                {inside ? <Status status="warn">{inside}</Status> : null}
              </span>
            ) : (
              <a
                href={`/v1/messages/${m.id}/attachments/${file.index}`}
                download={file.filename}
                title={file.detected_type ?? file.content_type}
                className={cx(
                  FILE,
                  "transition-colors duration-100 hover:bg-hover pointer-coarse:h-11",
                )}
              >
                <span className="truncate font-medium text-sm">{name}</span>
                <span className="shrink-0 text-muted text-sm">{size(file.size)}</span>
                {inside ? <Status status="warn">{inside}</Status> : null}
                <Download size={14} aria-label="Download" className="text-muted" />
              </a>
            )}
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
  declined: { border: "border-line-strong", wash: "bg-sunken" },
} as const;

const RETURNED = new Set<Message["status"]>(["failed", "bounced"]);

/**
 * One message of a thread. One that waits is a card with what a person decides,
 * and stays that card once it is decided, by the person or by somebody else,
 * with a line that says what became of it.
 */
function MessageView({
  message,
  place,
  keys,
  guarded,
  onDecided,
  onDeleted,
}: {
  message: Message;
  place: Place;
  /** Whether the keys of a decision are about this message. */
  keys: boolean;
  guarded: () => boolean;
  onDecided: OnDecided;
  onDeleted: () => void;
}) {
  const [verdict, setVerdict] = useState<Verdict>();
  const waited = useRef<Message>(undefined);
  if (waits(message)) waited.current = message;
  const returned = RETURNED.has(message.status);
  const decided = returned ? undefined : verdict;
  const m = returned ? message : (verdict?.before ?? waited.current ?? message);
  const told = useRef(false);
  const tell = (how: Decided) => {
    if (told.current) return undefined;
    told.current = true;
    return onDecided(m.id, how);
  };
  const decision = useDecision(m, (after, kind) => {
    setVerdict({ decision: kind, before: m, after });
    return tell({ decision: kind, leaves: after.status !== "waiting_approval" });
  });
  const conflict = settledElsewhere(decision.error) ? decision.error : undefined;
  const other =
    !returned && !verdict && !decision.isPending && !waits(message) && waited.current
      ? decisionOf(waited.current, message)
      : undefined;
  const settled = Boolean(conflict || other);
  const telling = useRef(tell);
  telling.current = tell;
  const stays = conflict?.code === "already_approved";
  useEffect(() => {
    if (settled) void telling.current({ decision: other, leaves: !stays });
  }, [settled, other, stays]);
  const [open, setOpen] = useState(false);
  const decides = useRole("approver");
  const approval = approvalOf(m, useMe());
  const details = useId();
  const own = m.direction === "outbound";
  const undecided = waits(m);
  const mark = markOf(m);
  const marked = Boolean(mark && !(own && undecided));
  const why = whyOf(m);
  const warnings = warningsOf(m).filter((warning) => !sameLine(warning, why));
  const word = decided ? DECIDED[decided.decision] : other ? DECIDED[other] : STATUS[m.status];
  const card = CARD[word.kind as keyof typeof CARD];
  let result = "";
  if (decided)
    result = followsOf(
      message.status === decided.before.status ? decided.after : message,
      decided.decision,
    );
  else if (conflict) result = errorText(conflict);
  else if (other) result = decidedOf(message, other);
  const bar = useRef<HTMLDivElement>(null);
  const status = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    const active = document.activeElement;
    const lost = !active || active === document.body || !active.isConnected;
    if (result && (lost || bar.current?.contains(active)))
      status.current?.focus({ preventScroll: true });
  }, [result]);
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
              className="-mx-1 flex min-h-6 min-w-0 max-w-full items-center gap-1 rounded-sm px-1 text-muted text-sm hover:text-ink pointer-coarse:min-h-11"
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
            {mark && marked ? <Status status={mark.kind}>{mark.word}</Status> : null}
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
            <KeyValue items={facts(m, marked)} />
            {m.review && !undecided ? (
              <Review message={m} review={m.review} place={place} recipients={false} />
            ) : null}
            <History
              id={m.id}
              open={open}
              known={!own && m.authentication ? checksOf(m.authentication) : ""}
            />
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
        {content}
      </article>
    );
  return (
    <article
      id={m.id}
      tabIndex={-1}
      aria-label={`${word.word}, ${subjectOf(m)}`}
      className={cx(
        "my-4 scroll-mt-4 overflow-clip rounded-xl border outline-none transition-colors duration-300",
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
        {why ? (
          <span
            aria-hidden={result ? true : undefined}
            className={cx(
              "min-w-0 text-muted text-sm [overflow-wrap:anywhere]",
              result && "invisible",
            )}
          >
            {why}
          </span>
        ) : null}
        {m.found_in ? (
          <A
            href={threadPath(m.found_in.thread_id, m.found_in.id, place)}
            className={cx(LINK, "inline-flex min-h-6 items-center text-sm pointer-coarse:min-h-11")}
          >
            Show where it arrived
          </A>
        ) : null}
        {approval && !decides ? <Status status={approval.kind}>{approval.word}</Status> : null}
      </div>
      {m.review ? (
        <div className="border-line border-b px-4 py-2.5 sm:px-5">
          <Review message={m} review={m.review} place={place} />
        </div>
      ) : null}
      <div className="flex flex-col gap-4 p-4 sm:p-5">{content}</div>
      {decides ? (
        <div
          ref={bar}
          className="sticky bottom-0 flex flex-wrap items-center gap-2 border-line border-t bg-surface px-4 py-3 sm:px-5"
        >
          <span
            ref={status}
            role="status"
            tabIndex={-1}
            className={cx(
              "outline-none",
              result
                ? "flex min-h-8 min-w-0 items-center gap-2 font-medium pointer-coarse:min-h-11"
                : "contents",
            )}
          >
            {result ? (
              <>
                <span className="land">
                  {decided || other ? (
                    <StatusIcon status={word.kind} size={18} />
                  ) : (
                    <Info size={18} aria-hidden className="text-muted" />
                  )}
                </span>
                <span className="arrive min-w-0 [overflow-wrap:anywhere]">{result}</span>
              </>
            ) : null}
          </span>
          {result ? null : (
            <Decide
              message={m}
              decision={decision}
              keys={keys}
              guarded={guarded}
              onDeleted={onDeleted}
            />
          )}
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
function Reply({
  to,
  primary,
  place,
  go,
}: {
  to: Message;
  primary: boolean;
  place: Place;
  go: (href: string, how?: Going) => void;
}) {
  const [text, setText] = useState("");
  const [everyone, setEveryone] = useState(false);
  const sendingOff = useQuery(instanceQuery()).data?.sending === "off";
  const admin = useRole("admin");
  const domains = useQuery(domainsQuery()).data?.data;
  const field = useRef<HTMLTextAreaElement>(null);
  const address = to.reply_to || to.from.address;
  const others = othersOf(to, address);
  const { send, findings, reading, changed } = useSend({
    done: (m) =>
      m.status === "waiting_approval" ? "Another person approves it before it leaves" : "",
    onDone: (m) => {
      setText("");
      go(threadPath(m.thread_id, m.id, place), { replace: true });
    },
  });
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
        if (reading) return;
        send.mutate({ in_reply_to: to.id, text, ...(everyone ? { reply_all: true } : {}) });
      }}
    >
      <FormError title="The reply was not sent." error={send.error} />
      <Findings of={findings} />
      <span className="sr-only" role="status">
        {send.data && !text && send.data.status !== "waiting_approval"
          ? `Replied to ${address}`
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
      <div className="flex items-end gap-2 rounded-xl border border-control bg-surface p-1.5 pl-3.5 shadow-control focus-within:border-focus focus-within:outline-1 focus-within:outline-focus">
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
          aria-disabled={reading || undefined}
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

/** What the pane of a thread says when it did not load, with another try and the way back. */
function Failed({
  error,
  back,
  toMessage,
  trying,
  onRetry,
}: {
  error: unknown;
  back: string;
  toMessage: boolean;
  trying: boolean;
  onRetry: () => void;
}) {
  const gone = error instanceof ApiError && error.status === 404;
  return (
    <EmptyState
      title={gone ? "The thread does not exist." : "The thread did not load."}
      description={gone ? undefined : errorText(error)}
      action={
        <span className="flex flex-wrap items-center justify-center gap-4">
          {gone ? null : (
            <Button loading={trying} onClick={onRetry}>
              Load it again
            </Button>
          )}
          <A href={back} className={LINK}>
            {toMessage ? "Back" : "Back to the list"}
          </A>
        </span>
      }
    />
  );
}

/**
 * A thread: its messages in order, what waits for a person among them, and an
 * answer. It opens at the message its address names, with the focus on that
 * message when it waits and on the subject otherwise, and the bar repeats the
 * subject while the one of the page is out of sight.
 */
export function ThreadView({
  id,
  anchor,
  place,
  split,
  back,
  toMessage,
  onBack,
  before,
  after,
  guarded,
  onDecided,
  onDeleted,
  go,
}: {
  id: string;
  anchor: string;
  /** The list it is read from. */
  place: Place;
  /** Whether its list is beside it. */
  split: boolean;
  back: string;
  /** Whether the way back leads to the message it was opened from, and not to a list. */
  toMessage: boolean;
  /** Goes back, and leaves the list where it was scrolled. */
  onBack: () => void;
  before?: string;
  after?: string;
  /** Whether the thread has just come after a decision, and takes none yet. */
  guarded: () => boolean;
  /** What the page does about a decision, before everything on it is read again. */
  onDecided: OnDecided;
  /** A message was deleted; `last` says that the thread has no other. */
  onDeleted: (message: Message, last: boolean) => void;
  go: (href: string, how?: Going) => void;
}) {
  const query = useThread(id);
  const writes = useRole("approver");
  const phone = usePhone();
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
    if (!anchor || !messages || scrolled.current === `${id} ${anchor}`) return;
    if (!messages.some((m) => m.id === anchor)) {
      if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
      return;
    }
    const moved = scrolled.current.startsWith(`${id} `);
    scrolled.current = `${id} ${anchor}`;
    if (messages[0]?.id !== anchor)
      document
        .getElementById(anchor)
        ?.scrollIntoView({ block: "start", behavior: moved && !isStill() ? "smooth" : "auto" });
  }, [id, anchor, messages, hasNextPage, isFetchingNextPage, fetchNextPage]);

  const waiting = messages?.filter(waits) ?? [];
  const keyed =
    waiting.find((m) => m.id === anchor) ?? (waiting.length === 1 ? waiting[0] : undefined);
  const section = useRef<HTMLElement>(null);
  const pane = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const focused = useRef<string>(undefined);
  const target = keyed?.id;
  useEffect(() => {
    if (!messages?.length || focused.current === `${id} ${anchor}`) return;
    if (anchor && !messages.some((m) => m.id === anchor)) return;
    const same = focused.current?.startsWith(`${id} `);
    focused.current = `${id} ${anchor}`;
    const active = document.activeElement;
    if (section.current?.contains(active) && (same || active instanceof HTMLTextAreaElement))
      return;
    const card = target ? document.getElementById(target) : null;
    (card ?? heading.current)?.focus({ preventScroll: true });
  }, [id, anchor, messages, target]);

  const [away, setAway] = useState(false);
  const loaded = Boolean(first);
  useEffect(() => {
    const subject = heading.current;
    if (!loaded || !subject || typeof IntersectionObserver === "undefined") return;
    const seen = new IntersectionObserver(([entry]) => setAway(!entry?.isIntersecting), {
      root: pane.current,
    });
    seen.observe(subject);
    return () => seen.disconnect();
  }, [loaded]);

  const answered = messages?.findLast(
    (m) => m.direction === "inbound" && m.status === "received" && !m.test,
  );
  const undecided = waiting.length > 0;
  const backLabel = toMessage ? "Back" : split ? "Close" : "Back to the list";
  let content: ReactNode = null;
  if (messages && first)
    content = (
      <div className="mx-auto flex min-h-full w-full max-w-[760px] flex-col px-4 sm:px-8">
        <h1
          ref={heading}
          tabIndex={-1}
          dir="auto"
          className="pt-6 font-medium text-xl outline-none [overflow-wrap:anywhere] sm:pt-8"
        >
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
              place={place}
              keys={m.id === target}
              guarded={guarded}
              onDecided={onDecided}
              onDeleted={() => onDeleted(m, messages.length === 1)}
            />
          ))}
        </div>
        {answered && writes ? (
          <div className={cx("bg-surface pb-4 sm:pb-6", !undecided && "sticky bottom-0")}>
            <Reply key={answered.id} to={answered} primary={!undecided} place={place} go={go} />
          </div>
        ) : null}
      </div>
    );
  else if (query.isError)
    content = (
      <Failed
        error={query.error}
        back={back}
        toMessage={toMessage}
        trying={query.isFetching}
        onRetry={() => void query.refetch()}
      />
    );
  else if (query.isPending)
    content = (
      <div className="mx-auto w-full max-w-[760px] pt-6 [--gutter:1rem] sm:pt-8 sm:[--gutter:2rem]">
        <Loading />
      </div>
    );
  return (
    <section
      ref={section}
      aria-label="Thread"
      className="flex min-h-0 min-w-0 flex-1 flex-col bg-surface [view-transition-name:mail-thread]"
    >
      <div className="flex h-12 shrink-0 items-center gap-0.5 border-line border-b px-2">
        <Tooltip label={backLabel} keys="escape">
          <Button
            variant="ghost"
            iconOnly
            aria-label={backLabel}
            render={
              <A
                href={back}
                onClick={(event: MouseEvent) => {
                  if (event.button || event.metaKey || event.ctrlKey || event.shiftKey) return;
                  event.preventDefault();
                  onBack();
                }}
              />
            }
          >
            {split && !toMessage ? (
              <X size={17} aria-hidden />
            ) : (
              <ArrowLeft size={17} aria-hidden />
            )}
          </Button>
        </Tooltip>
        <span
          aria-hidden
          className={cx(
            "flex min-w-0 flex-1 items-baseline gap-2 px-1.5 text-sm transition-opacity duration-150 motion-reduce:transition-none",
            away ? "opacity-100" : "opacity-0",
          )}
        >
          {first ? (
            <>
              <span dir="auto" className="truncate font-medium">
                {title}
              </span>
              {place.review && phone ? (
                <span className="truncate text-muted">{first.inbox}</span>
              ) : null}
            </>
          ) : null}
        </span>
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
        ) : (
          <Button size="sm" variant="ghost" iconOnly disabled aria-label="Copy link">
            <Link2 size={14} aria-hidden />
          </Button>
        )}
      </div>
      <div
        ref={pane}
        data-scroll-restoration-id={id}
        className="scroll-quiet relative min-h-0 flex-1 scroll-pb-20 overflow-y-auto"
      >
        {content}
      </div>
    </section>
  );
}
