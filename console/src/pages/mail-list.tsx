import { type InfiniteData, useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { Paperclip, Reply } from "lucide-react";
import { type ReactNode, useEffect, useLayoutEffect, useRef } from "react";
import type { MessageStatus, Summary, Thread } from "../api.ts";
import {
  approvalOf,
  DECIDED,
  type Decision,
  NOTABLE,
  nameOf,
  partyOf,
  STATUS,
  subjectOf,
  WOULD,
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
  Timestamp,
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
import { LoadFailed, rowsOf, useMe } from "../ui.tsx";
import { NoticesOffer } from "./account.tsx";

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
  href: threadPath(thread.id, undefined, place),
});

/** What the list of a view asks the instance for. */
export const waitingFilter = (place: Place, inbox: string | undefined): MailFilter => ({
  ...(place.review ? {} : { inbox }),
  status: place.view === "approve" ? "waiting_approval" : (place.view as "held" | "practice"),
  ...(place.q ? { q: place.q } : {}),
});

/** The mail of a place, newest first. */
export function useEntries(place: Place, inbox: string | undefined) {
  const { view, q, review } = place;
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
  return { list: messages, more, entries: rows.map((m) => ({ id: m.id, ...entryOf(m, place) })) };
}

const EMPTY: Record<View, string> = {
  threads: "No mail yet.",
  approve: "Nothing waits for approval.",
  held: "No held messages.",
  practice: "Nothing was written in practice.",
  rules: "",
};

const LOADING = ["a", "b", "c", "d", "e", "f"];

/** What a person has just decided about a line, and whether it goes from the list now. */
export interface Settled {
  id: string;
  decision: Decision;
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
  const verdict = settled && DECIDED[settled.decision];
  const line = (
    <A
      data-row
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
        {place.view === "practice" && entry.would ? (
          <Status status={WOULD[entry.would].kind}>{WOULD[entry.would].word}</Status>
        ) : null}
      </span>
    </A>
  );
  return (
    <li
      inert={settled?.gone}
      className={cx(
        "grid grid-cols-[minmax(0,1fr)] transition-[grid-template-rows,opacity] duration-200 ease-swift motion-reduce:transition-none",
        settled?.gone ? "grid-rows-[0fr] opacity-0" : "grid-rows-[1fr] border-line border-b",
      )}
    >
      <div className="min-h-0 overflow-hidden">{line}</div>
    </li>
  );
}

/** The two queues of Review, with what waits in each. */
function QueueTabs({ current, split }: { current: Queue; split: boolean }) {
  const instance = useQueryClient().getQueryData(instanceQuery().queryKey);
  const tabs = [
    { id: "approve", label: "To approve", count: instance?.waiting_approval },
    { id: "held", label: "Held", count: instance?.held },
  ] as const;
  const Heading = split ? "h2" : "h1";
  return (
    <div className="flex h-full items-center gap-4 px-(--gutter)">
      <Heading className="font-medium max-sm:sr-only">Review</Heading>
      <nav aria-label="Review" className="flex gap-1 sm:ml-auto">
        {tabs.map((tab) => (
          <A
            key={tab.id}
            href={reviewPath(tab.id)}
            aria-current={tab.id === current ? "page" : undefined}
            className={cx(
              "relative isolate flex h-7 items-center gap-1.5 rounded-md px-2.5 font-medium text-sm transition-colors duration-100 pointer-coarse:h-9",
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

/** How far each list was scrolled, for when a thread that covered it closes. */
const scrolled = new Map<string, number>();

/** The mail of one place. It keeps its scroll while a thread is open. */
export function MailList({
  place,
  name,
  mail: { list, entries, more },
  current,
  settled,
  split,
  action,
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
  onSearch: (q: string) => void;
}) {
  const rows = useRef<HTMLUListElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const id = ["mail", name, place.review ?? "", place.view, place.q]
    .map(encodeURIComponent)
    .join("/");
  useLayoutEffect(() => {
    if (scroller.current) scroller.current.scrollTop = scrolled.get(id) ?? 0;
  }, [id]);
  const open = current !== undefined;
  const move = (by: 1 | -1) => () => moveRow(rows.current, by);
  useShortcut(open ? undefined : { keys: "j", description: "Next", group: "Mail", run: move(1) });
  useShortcut(
    open ? undefined : { keys: "k", description: "Previous", group: "Mail", run: move(-1) },
  );
  useEffect(() => {
    if (current)
      rows.current?.querySelector('[aria-current="true"]')?.scrollIntoView({ block: "nearest" });
  }, [current]);
  const data = list.data as InfiniteData<unknown> | undefined;
  return (
    <section
      aria-label="Messages"
      className={cx(
        "@container flex min-h-0 min-w-0 flex-col bg-surface [--gutter:max(1rem,calc((100cqw-1180px)/2))] [view-transition-name:mail-list]",
        split ? "w-[360px] shrink-0 border-line border-r" : "flex-1",
      )}
    >
      <div className="h-12 shrink-0 border-line border-b">
        {place.review ? (
          <QueueTabs current={place.review} split={split} />
        ) : (
          <>
            {split ? null : <h1 className="sr-only">{name}</h1>}
            <ListSearch
              bare
              value={place.q}
              onSearch={onSearch}
              label="Search sender, subject or text"
            />
          </>
        )}
      </div>
      <div
        ref={scroller}
        data-scroll-restoration-id={id}
        onScroll={(event) => scrolled.set(id, event.currentTarget.scrollTop)}
        className="scroll-quiet relative min-h-0 flex-1 overflow-y-auto"
      >
        {list.isError && !data ? <LoadFailed what="The mail" error={list.error} /> : null}
        {!data && !list.isError ? (
          <ul aria-label="Loading" className="late">
            {LOADING.map((id) => (
              <li
                key={id}
                className="flex h-12 items-center gap-4 border-line border-b px-(--gutter)"
              >
                <span className="h-3 w-32 rounded-sm bg-selected" />
                <span className="h-3 flex-1 rounded-sm bg-hover" />
              </li>
            ))}
          </ul>
        ) : null}
        {entries.length > 0 ? (
          <ul ref={rows} aria-label="Mail" onKeyDown={onRowKeys}>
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
              action={place.review ? <NoticesOffer /> : place.view === "threads" ? action : null}
            />
          )
        ) : null}
      </div>
    </section>
  );
}
