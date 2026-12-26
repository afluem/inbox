import {
  type InfiniteData,
  useInfiniteQuery,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { Paperclip, Reply } from "lucide-react";
import {
  type ReactNode,
  type Ref,
  type RefObject,
  useEffect,
  useLayoutEffect,
  useRef,
} from "react";
import { errorText, type Instance, type MessageStatus, type Summary, type Thread } from "../api.ts";
import {
  approvalOf,
  approvedBy,
  DECIDED,
  type Decision,
  NOTABLE,
  nameOf,
  partyOf,
  STATUS,
  subjectOf,
  WOULD,
  warningWord,
  when,
} from "../format.ts";
import {
  A,
  Button,
  Count,
  Current,
  cx,
  EmptyState,
  ListSearch,
  LoadMore,
  moveRow,
  onRowKeys,
  Status,
  StatusIcon,
  Timestamp,
  Tooltip,
  useShortcut,
} from "../kit/index.ts";
import { type Place, type Queue, reviewPath, threadPath, type View } from "../paths.ts";
import {
  instanceQuery,
  type MailFilter,
  messagesQuery,
  threadQuery,
  threadsQuery,
} from "../queries.ts";
import { isStill, LoadFailed, rowsOf, useMe, useRole } from "../ui.tsx";
import { NoticesOffer } from "./account.tsx";
import { sendingPath } from "./sending-model.ts";

/** One line of a list of mail: a thread, or a message that waits for a person. */
export interface Entry {
  id: string;
  thread: string;
  href: string;
  party: string;
  /** How many messages the thread has. */
  messages: number;
  subject: string;
  preview: string;
  /** Whether the preview is of a message this inbox wrote to who the line names. */
  own: boolean;
  status: MessageStatus;
  at: string;
  attachments: number;
  inbox: string;
  /** What the rules would have done with a message written in practice. */
  would?: Summary["would_have"];
  approvals?: Summary["approvals"];
  approvals_needed?: Summary["approvals_needed"];
  /** Why a message waits for a person, or else the first thing that speaks against believing a received one. */
  reason?: string;
}

const entryOf = (m: Summary, place: Place) => ({
  thread: m.thread_id,
  party: partyOf(m),
  subject: subjectOf(m),
  preview: m.preview,
  own: false,
  status: m.status,
  at: m.created_at,
  attachments: m.attachments,
  inbox: m.inbox,
  would: m.would_have,
  approvals: m.approvals,
  approvals_needed: m.approvals_needed,
  reason: m.reason || (m.warnings?.[0] && warningWord(m.warnings[0])),
  messages: 1,
  href: threadPath(m.thread_id, m.id, place),
});

const threadEntry = (thread: Thread, place: Place): Entry => ({
  ...entryOf(thread.last, place),
  id: thread.id,
  ...(thread.from ? { party: nameOf(thread.from), own: thread.last.direction === "outbound" } : {}),
  messages: thread.messages,
  subject: subjectOf(thread.returned ?? thread.last).replace(/^re: /i, ""),
  ...(thread.returned
    ? {
        party: `To ${thread.returned.to.map(nameOf).join(", ")}`,
        own: false,
        status: "bounced" as const,
      }
    : {}),
  ...(thread.waiting ? { status: thread.waiting } : {}),
  href: threadPath(thread.id, thread.last.id, place),
});

/** What the list of a view asks the instance for. */
export const waitingFilter = (place: Place, inbox: string | undefined): MailFilter => ({
  ...(place.review ? {} : { inbox }),
  status: place.view === "approve" ? "waiting_approval" : (place.view as "held" | "practice"),
  ...(place.q ? { q: place.q } : {}),
});

/** The mail of a place, newest first. In the queue of Review, what the person approved and somebody else still has to comes last. */
export function useEntries(place: Place, inbox: string | undefined) {
  const { view, q, review } = place;
  const me = useMe();
  const threads = useInfiniteQuery({
    ...threadsQuery({ inbox, ...(q ? { q } : {}) }),
    enabled: view === "threads" && Boolean(inbox),
  });
  const messages = useInfiniteQuery({
    ...messagesQuery(waitingFilter(place, inbox)),
    enabled: view !== "threads" && view !== "rules" && Boolean(review || inbox),
  });
  if (view === "threads") {
    const { rows, more } = rowsOf(threads);
    return { list: threads, more, entries: rows.map((t) => threadEntry(t, place)) };
  }
  const { rows, more } = rowsOf(messages);
  const mine = (m: Summary) => review === "approve" && approvedBy(m, me);
  const ordered = [...rows.filter((m) => !mine(m)), ...rows.filter(mine)];
  return {
    list: messages,
    more,
    entries: ordered.map((m) => ({ id: m.id, ...entryOf(m, place) })),
  };
}

const EMPTY: Record<View, string> = {
  threads: "No mail yet.",
  approve: "Nothing waits for approval.",
  held: "No held messages.",
  practice: "Nothing was written in practice.",
  rules: "",
};

const LOADING = ["a", "b", "c", "d", "e", "f"];

/** The bars that stand for mail that is on its way. They show only when it takes a while. */
export const Loading = () => (
  <ul aria-label="Loading" className="late">
    {LOADING.map((id) => (
      <li key={id} className="flex h-12 items-center gap-4 border-line border-b px-(--gutter)">
        <span className="h-3 w-32 rounded-sm bg-selected" />
        <span className="h-3 flex-1 rounded-sm bg-hover" />
      </li>
    ))}
  </ul>
);

/** What a person has just decided about a line, and whether it goes from the list now. */
export interface Settled {
  id: string;
  /** Absent when somebody else decided, and the list does not know what. */
  decision?: Decision;
  gone: boolean;
}

function Row({
  entry,
  current,
  place,
  settled,
}: {
  entry: Entry;
  current: boolean;
  place: Place;
  settled?: Settled;
}) {
  const queryClient = useQueryClient();
  const status = STATUS[entry.status];
  const approval = approvalOf(entry, useMe());
  const load = () =>
    void queryClient.prefetchInfiniteQuery({ ...threadQuery(entry.thread), staleTime: 10_000 });
  const verdict = settled?.decision && DECIDED[settled.decision];
  const line = (
    <A
      data-row
      data-id={entry.id}
      href={entry.href}
      aria-current={current ? "true" : undefined}
      onPointerEnter={load}
      onFocus={load}
      className={cx(
        "grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 px-(--gutter) py-3 transition-colors duration-100 focus-visible:-outline-offset-2 @3xl:h-12 @3xl:grid-cols-[210px_minmax(0,1fr)_auto_minmax(52px,auto)] @3xl:items-center @3xl:gap-x-4 @3xl:py-0",
        current ? "bg-selected" : "hover:bg-hover",
      )}
    >
      <span className="col-start-1 row-start-1 flex min-w-0 items-baseline gap-1.5">
        <span dir="auto" className="truncate font-medium">
          {entry.party}
        </span>
        {entry.messages > 1 ? (
          <span className="text-faint text-sm tabular-nums">
            {entry.messages}
            <span className="sr-only"> messages</span>
          </span>
        ) : null}
      </span>
      <span className="col-start-2 row-start-1 flex items-center justify-end gap-2 text-muted text-sm @3xl:col-start-4">
        {verdict ? (
          <span className="arrive">
            <Status status={verdict.kind}>{verdict.word}</Status>
          </span>
        ) : (
          <>
            {entry.attachments > 0 ? <Paperclip size={13} aria-label="Has files" /> : null}
            <Timestamp value={entry.at}>{when(entry.at)}</Timestamp>
          </>
        )}
      </span>
      <span className="col-span-2 row-start-2 flex min-w-0 flex-col @3xl:col-span-1 @3xl:col-start-2 @3xl:row-start-1 @3xl:flex-row @3xl:items-baseline @3xl:gap-2.5">
        <span dir="auto" className="truncate text-left @3xl:max-w-[60%] @3xl:shrink-0">
          {entry.subject}
        </span>
        <span className="flex min-w-0 items-baseline gap-1.5 text-muted @max-3xl:text-sm @3xl:flex-1">
          {entry.own ? (
            <Reply size={14} aria-label="Answered:" className="shrink-0 self-center text-faint" />
          ) : null}
          <span dir="auto" className="truncate text-left">
            {entry.preview}
          </span>
        </span>
      </span>
      <span className="col-span-2 row-start-3 flex min-w-0 items-center gap-3 empty:hidden not-empty:pt-1 @3xl:col-span-1 @3xl:col-start-3 @3xl:row-start-1 @3xl:pt-0!">
        {place.review ? <span className="truncate text-muted text-sm">{entry.inbox}</span> : null}
        {place.view === "threads" && NOTABLE.has(entry.status) ? (
          <Status status={status.kind}>{status.word}</Status>
        ) : null}
        {place.view === "approve" && approval && !verdict ? (
          <Status status={approval.kind}>{approval.word}</Status>
        ) : null}
        {(place.view === "approve" || place.view === "held") && entry.reason && !verdict ? (
          <span className="inline-flex min-w-0 items-center gap-1.5 text-muted text-sm @3xl:max-w-64">
            <StatusIcon status="warn" className="shrink-0" />
            <span dir="auto" className="truncate">
              {entry.reason}
            </span>
          </span>
        ) : null}
        {place.view === "practice" && entry.would ? (
          <Status status={WOULD[entry.would].kind}>{WOULD[entry.would].word}</Status>
        ) : null}
      </span>
    </A>
  );
  return (
    <li inert={settled?.gone} className={settled?.gone ? "relative h-0" : "border-line border-b"}>
      <div className={settled?.gone ? "fold absolute inset-x-0 top-0" : undefined}>{line}</div>
    </li>
  );
}

/** The two queues of Review, with what waits in each, and a search through both. */
function QueueTabs({
  place,
  current,
  split,
  instance,
  heading,
  crowded,
  onSearch,
}: {
  place: Place;
  current: Queue;
  split: boolean;
  /** Whether the row has to make room beside it, so that the key of the search is left out. */
  crowded: boolean;
  instance?: Instance;
  heading: Ref<HTMLHeadingElement>;
  onSearch: (q: string) => void;
}) {
  const tabs = [
    {
      id: "approve",
      label: "To approve",
      count: instance?.waiting_for_you ?? instance?.waiting_approval,
    },
    { id: "held", label: "Held", count: instance?.held },
  ] as const;
  const Heading = split ? "h2" : "h1";
  return (
    <div className="flex h-full items-center pr-(--gutter)">
      <Heading
        ref={heading}
        tabIndex={-1}
        className={cx("pl-(--gutter) font-medium outline-none max-sm:sr-only", split && "sr-only")}
      >
        Review
      </Heading>
      <div className={cx("h-full min-w-0 flex-1", crowded && "[&_kbd]:hidden")}>
        <ListSearch bare value={place.q} onSearch={onSearch} label="Search" />
      </div>
      <nav aria-label="Review" className="flex shrink-0 gap-1">
        {tabs.map((tab) => (
          <A
            key={tab.id}
            href={reviewPath(tab.id, place.q, true)}
            aria-current={tab.id === current ? "page" : undefined}
            className={cx(
              "relative isolate flex h-7 items-center gap-1.5 rounded-md px-2.5 font-medium text-sm transition-colors duration-100 pointer-coarse:h-11",
              tab.id === current ? "text-ink" : "text-muted hover:bg-hover hover:text-ink",
            )}
          >
            {tab.id === current ? <Current name="tab-current" /> : null}
            {tab.label}
            {tab.count ? <Count>{tab.count}</Count> : null}
          </A>
        ))}
      </nav>
    </div>
  );
}

/** What the place of a row on screen was, by the id of its entry. */
interface Kept {
  id: string;
  top: number;
}

/** The row a person was at before a thread covered the list: its entry, and where it stood, which is nowhere for a thread the list does not have. */
export interface Left {
  id?: string;
  index: number;
}

const rowsIn = (list: HTMLElement | null) => [
  ...(list?.querySelectorAll<HTMLElement>("[data-row]") ?? []),
];

/** Where each line of a list and what stands under the list is on screen. */
const placesOf = (list: HTMLElement | null) =>
  new Map(
    [...(list?.children ?? []), ...(list ? following(list) : [])].map((element) => [
      element as HTMLElement,
      element.getBoundingClientRect().top,
    ]),
  );

function* following(element: Element) {
  for (let next = element.nextElementSibling; next; next = next.nextElementSibling) yield next;
}

/**
 * Closes the gap that a line leaves in a list without a shift of layout: the
 * line takes no room at once, and what moved because of it starts where it
 * stood and slides to its new place.
 */
function useClosing(list: RefObject<HTMLElement | null>, gone: string | undefined) {
  const was = useRef<string>(undefined);
  const stood = useRef<Map<HTMLElement, number>>(undefined);
  if (was.current !== gone) {
    was.current = gone;
    stood.current = gone && !isStill() ? placesOf(list.current) : undefined;
  }
  useLayoutEffect(() => {
    const before = stood.current;
    stood.current = undefined;
    if (!gone || !before) return;
    for (const [element, top] of before) {
      const gap = top - element.getBoundingClientRect().top;
      if (!gap) continue;
      element.style.setProperty("--gap", `${gap}px`);
      element.dataset.closes = "";
      element.addEventListener(
        "animationend",
        () => {
          element.style.removeProperty("--gap");
          delete element.dataset.closes;
        },
        { once: true },
      );
    }
  }, [gone]);
}

/** How far each list was scrolled, for when a thread that covered it closes. */
const scrolled = new Map<string, number>();

/** The mail of one place. It keeps its scroll while a thread is open, and the row that was opened stays where the pointer is. */
export function MailList({
  place,
  name,
  mail: { list, entries, more },
  current,
  settled,
  split,
  action,
  left,
  onSearch,
}: {
  place: Place;
  /** The address of the inbox, for a reader that does not see the frame. */
  name: string;
  mail: ReturnType<typeof useEntries>;
  current?: string;
  settled?: Settled;
  split: boolean;
  /** What to do about an inbox without mail. */
  action?: ReactNode;
  /** Gives, once, the row of the thread that was open, which gets the focus when no control has it; without that row, the title of the list gets it. */
  left?: () => Left | undefined;
  onSearch: (q: string) => void;
}) {
  const rows = useRef<HTMLUListElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const instance = useQuery({ ...instanceQuery(), enabled: false });
  const admin = useRole("admin");
  const id = ["mail", place.review ? "" : name, place.review ?? "", place.view, place.q]
    .map(encodeURIComponent)
    .join("/");
  useLayoutEffect(() => {
    const top = scrolled.get(id) ?? 0;
    const restore = () => {
      if (scroller.current) scroller.current.scrollTop = top;
    };
    restore();
    const frame = requestAnimationFrame(restore);
    return () => cancelAnimationFrame(frame);
  }, [id]);
  const open = current !== undefined;
  const move = (by: 1 | -1) => () => moveRow(rows.current, by);
  useShortcut(open ? undefined : { keys: "j", description: "Next", group: "Mail", run: move(1) });
  useShortcut(
    open ? undefined : { keys: "k", description: "Previous", group: "Mail", run: move(-1) },
  );

  useClosing(rows, settled?.gone ? settled.id : undefined);

  const kept = useRef<Kept>(undefined);
  const keep = (entry: string | undefined) => {
    const row = rowsIn(rows.current).find((r) => r.dataset.id === entry);
    kept.current = row && entry ? { id: entry, top: row.getBoundingClientRect().top } : undefined;
  };
  const wasSplit = useRef(split);
  const anchored = useRef(false);
  useLayoutEffect(() => {
    if (wasSplit.current === split) return;
    wasSplit.current = split;
    const row = rowsIn(rows.current).find((r) => r.dataset.id === kept.current?.id);
    if (!row || !kept.current || !scroller.current) return;
    scroller.current.scrollTop += row.getBoundingClientRect().top - kept.current.top;
    anchored.current = true;
    const top = scroller.current.scrollTop;
    const frame = requestAnimationFrame(() => {
      if (scroller.current) scroller.current.scrollTop = top;
    });
    return () => cancelAnimationFrame(frame);
  }, [split]);
  useEffect(() => {
    if (split && current) keep(current);
  });
  useEffect(() => {
    if (current && !anchored.current)
      rows.current?.querySelector('[aria-current="true"]')?.scrollIntoView({ block: "nearest" });
    anchored.current = false;
  }, [current]);

  const take = useRef(left);
  take.current = left;
  useEffect(() => {
    if (open) return;
    const was = take.current?.();
    const active = document.activeElement;
    if (!was || (active && active !== document.body && active.isConnected)) return;
    const all = rowsIn(rows.current);
    const row =
      all.find((r) => r.dataset.id === was.id) ??
      (was.index < 0 ? undefined : all[Math.min(was.index, all.length - 1)]);
    (row ?? heading.current)?.focus({ preventScroll: true });
  }, [open]);

  const data = list.data as InfiniteData<unknown> | undefined;
  const stale = list.isRefetchError || instance.isRefetchError;
  const sendingOff = instance.data?.sending === "off";
  return (
    <section
      id={open ? undefined : "content"}
      tabIndex={-1}
      aria-label="Messages"
      className={cx(
        "@container flex min-h-0 min-w-0 flex-col bg-surface outline-none [--gutter:max(1rem,calc((100cqw-1180px)/2))] [view-transition-name:mail-list]",
        split ? "w-[360px] shrink-0 border-line border-r" : "flex-1",
      )}
    >
      <div className="flex h-12 shrink-0 items-center border-line border-b">
        <div className="h-full min-w-0 flex-1">
          {place.review ? (
            <QueueTabs
              place={place}
              current={place.review}
              split={split}
              instance={instance.data}
              heading={heading}
              crowded={split && stale}
              onSearch={onSearch}
            />
          ) : (
            <>
              {split || !name ? null : (
                <h1 ref={heading} tabIndex={-1} className="sr-only">
                  {name}
                </h1>
              )}
              <ListSearch
                bare
                value={place.q}
                onSearch={onSearch}
                label="Search sender, subject or text"
              />
            </>
          )}
        </div>
        <span role="status" className="shrink-0 empty:hidden">
          {stale ? (
            <Tooltip label={errorText(list.error ?? instance.error)}>
              <span
                // biome-ignore lint/a11y/noNoninteractiveTabindex: the focus shows what pointing at it shows
                tabIndex={0}
                className="arrive mr-(--gutter) flex items-center gap-1.5 rounded-sm text-sm"
              >
                <StatusIcon status="warn" />
                <span className={cx(place.review && "@max-3xl:sr-only")}>Not updated</span>
              </span>
            </Tooltip>
          ) : null}
        </span>
      </div>
      <div
        ref={scroller}
        data-scroll-restoration-id={id}
        onScroll={(event) => {
          scrolled.set(id, event.currentTarget.scrollTop);
          if (split && current) keep(current);
        }}
        className="scroll-quiet relative min-h-0 flex-1 overflow-y-auto"
      >
        {list.isError && !data ? <LoadFailed what="The mail" error={list.error} /> : null}
        {!data && !list.isError ? <Loading /> : null}
        {entries.length > 0 ? (
          <ul
            ref={rows}
            aria-label="Mail"
            onKeyDown={onRowKeys}
            onClickCapture={(event) =>
              keep((event.target as Element).closest<HTMLElement>("[data-row]")?.dataset.id)
            }
          >
            {entries.map((entry) => (
              <Row
                key={entry.id}
                entry={entry}
                current={entry.id === current}
                place={place}
                settled={settled?.id === entry.id ? settled : undefined}
              />
            ))}
          </ul>
        ) : null}
        {more ? (
          <div className="px-(--gutter)">
            <LoadMore {...more} />
          </div>
        ) : null}
        {data && entries.length === 0 ? (
          place.q ? (
            <EmptyState
              title={`Nothing matches "${place.q}".`}
              action={<Button onClick={() => onSearch("")}>Clear search</Button>}
            />
          ) : (
            <EmptyState
              title={EMPTY[place.view]}
              action={
                place.view === "approve" && sendingOff && admin ? (
                  <Button render={<A href={sendingPath()} />}>Set up sending</Button>
                ) : place.review ? (
                  <NoticesOffer />
                ) : place.view === "threads" ? (
                  action
                ) : null
              }
            />
          )
        ) : null}
      </div>
    </section>
  );
}
