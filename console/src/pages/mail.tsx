import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouterState } from "@tanstack/react-router";
import { ArrowLeft, ChevronsUpDown, Ellipsis, Keyboard } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { ask, client, type Inbox, type Instance } from "../api.ts";
import { approvedBy } from "../format.ts";
import {
  A,
  Button,
  CopyButton,
  Current,
  cx,
  Mark,
  Menu,
  PageIcon,
  type PageIconName,
  Tooltip,
  useShortcut,
  useShortcutsHelp,
  useToast,
} from "../kit/index.ts";
import {
  type Going,
  INBOXES,
  inboxPath,
  type Place,
  REVIEW,
  reviewPath,
  threadPath,
  type View,
} from "../paths.ts";
import { inboxesQuery, inboxQuery, messagesQuery, threadQuery } from "../queries.ts";
import { AccountMenu, PANEL } from "../shell.tsx";
import { Confirm, LoadFailed, useAction, usePhone, useRole, useTitle, useWide } from "../ui.tsx";
import { type Left, MailList, type Settled, useEntries, waitingFilter } from "./mail-list.tsx";
import { Rules, RulesInForce } from "./rules.tsx";
import { type Decided, ThreadView, useThread } from "./thread.tsx";
import { Compose } from "./write.tsx";

type Go = (href: string, how?: Going & { move?: "next" }) => void;

/** How long a decision stays on screen before the next message comes, and how long its line takes to leave the list. */
const SHOWN_MS = 800;
const FOLD_MS = 200;

/** How long the message that came after a decision takes no decision, so that a second click meant for the one before does not land on it. */
const GUARD_MS = 300;

/** Waits while a person stays on a page, and answers whether they did. */
function useStay(page: string): (ms: number) => Promise<boolean> {
  const visit = useRef({ page, leave: () => {} });
  useEffect(() => {
    const now = { page, leave: () => {} };
    visit.current = now;
    return () => now.leave();
  }, [page]);
  return (ms) =>
    new Promise((resolve) => {
      const timer = setTimeout(() => resolve(true), ms);
      visit.current.leave = () => {
        clearTimeout(timer);
        resolve(false);
      };
    });
}

const VIEWS: { view: View; label: string; icon: PageIconName }[] = [
  { view: "threads", label: "Inbox", icon: "envelope" },
  { view: "approve", label: "To approve", icon: "rubberStamp" },
  { view: "held", label: "Held", icon: "lock" },
  { view: "practice", label: "Practice", icon: "loop" },
  { view: "rules", label: "Rules", icon: "cog" },
];

/** The views an inbox has now: Practice only while it is on, or has messages from when it was. */
const viewsOf = (inbox: Inbox | undefined, current: View) =>
  VIEWS.filter(
    ({ view }) =>
      view !== "practice" || current === "practice" || inbox?.practice || inbox?.practice_messages,
  );

const waitingIn = (inbox: Inbox | undefined, view: View) =>
  (view === "approve" && inbox?.waiting_approval) || (view === "held" && inbox?.held) || 0;

/** The views of an inbox: a column of icons, and a row of words on a phone. */
function Rail({
  address,
  inbox,
  view,
  email,
  hidden,
}: {
  address: string;
  inbox?: Inbox;
  view: View;
  email: string;
  hidden: boolean;
}) {
  const openHelp = useShortcutsHelp();
  return (
    <nav
      aria-label="Views"
      className={cx(
        "row-start-2 flex min-w-0 gap-1 overflow-x-auto border-line border-b px-2 pb-2 [scrollbar-width:none] md:[view-transition-name:side] md:row-span-2 md:row-start-1 md:flex-col md:items-center md:overflow-visible md:border-0 md:px-0 md:py-2.5",
        hidden && "max-md:hidden",
      )}
    >
      <Tooltip label="All inboxes" side="right">
        <A
          href={INBOXES}
          aria-label="All inboxes"
          className="mb-3 grid size-9 place-items-center rounded-md hover:bg-hover max-md:hidden"
        >
          <Mark />
        </A>
      </Tooltip>
      {(address ? viewsOf(inbox, view) : []).map(({ view: id, label, icon }) => {
        const waiting = waitingIn(inbox, id);
        return (
          <Tooltip key={id} label={label} side="right">
            <A
              href={inboxPath(address, id)}
              aria-current={id === view ? "page" : undefined}
              className={cx(
                "relative isolate flex h-9 shrink-0 items-center gap-2 rounded-md px-2.5 font-medium transition-colors duration-100 pointer-coarse:max-md:h-11 md:size-9 md:justify-center md:px-0",
                id === view ? "text-ink" : "text-muted hover:bg-hover hover:text-ink",
              )}
            >
              {id === view ? <Current name="view-current" /> : null}
              <PageIcon name={icon} size={20} className="max-md:hidden" />
              <span className="md:sr-only">{label}</span>
              {waiting ? (
                <span className="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 font-medium text-[10px] text-on-primary tabular-nums ring-ground md:absolute md:-top-1 md:-right-1 md:ring-2">
                  {waiting}
                </span>
              ) : null}
            </A>
          </Tooltip>
        );
      })}
      <div className="mt-auto flex flex-col items-center gap-1 max-md:hidden">
        <Tooltip label="Keyboard shortcuts" keys="?" side="right">
          <Button
            variant="ghost"
            iconOnly
            className="size-9"
            aria-label="Keyboard shortcuts"
            onClick={openHelp}
          >
            <Keyboard size={17} aria-hidden />
          </Button>
        </Tooltip>
        <AccountMenu rail email={email} />
      </div>
    </nav>
  );
}

/** Names the inbox, and goes to another one. */
function Switcher({ address, go }: { address: string; go: Go }) {
  const inboxes = useQuery(inboxesQuery()).data?.data ?? [];
  return (
    <Menu.Root>
      <Menu.Trigger className="flex h-8 min-w-0 items-center gap-1.5 rounded-md px-2 font-medium max-sm:gap-1 max-sm:px-1 transition-colors duration-100 hover:bg-hover data-popup-open:bg-hover pointer-coarse:h-10">
        <span className="truncate">{address}</span>
        <ChevronsUpDown size={14} aria-hidden className="text-muted" />
      </Menu.Trigger>
      <Menu.Popup>
        <Menu.Item onClick={() => go(INBOXES)}>All inboxes</Menu.Item>
        <Menu.Separator />
        <Menu.RadioGroup value={address} onValueChange={(next: string) => go(inboxPath(next))}>
          {inboxes.map((inbox) => (
            <Menu.RadioItem key={inbox.id} value={inbox.address} closeOnClick>
              {inbox.address}
            </Menu.RadioItem>
          ))}
        </Menu.RadioGroup>
      </Menu.Popup>
    </Menu.Root>
  );
}

function InboxMenu({
  address,
  copies,
  onTest,
  go,
}: {
  address: string;
  /** Whether it also copies the address, which a phone has no room to do beside the title. */
  copies: boolean;
  onTest: () => void;
  go: Go;
}) {
  const [deleting, setDeleting] = useState(false);
  const admin = useRole("admin");
  const toast = useToast();
  const remove = useAction({
    run: () => ask(client.DELETE("/v1/inboxes/{inbox}", { params: { path: { inbox: address } } })),
    done: () => `Deleted ${address}`,
    failed: "The inbox was not deleted.",
    onDone: () => go(INBOXES),
  });
  return (
    <>
      <Menu.Root>
        <Menu.Trigger
          render={
            <Button
              size="sm"
              variant="ghost"
              iconOnly
              aria-label="More actions"
              loading={remove.isPending}
            />
          }
        >
          <Ellipsis size={16} aria-hidden />
        </Menu.Trigger>
        <Menu.Popup>
          {copies ? (
            <Menu.Item
              onClick={() =>
                void navigator.clipboard
                  .writeText(address)
                  .then(() => toast.add({ kind: "ok", title: "Copied the address" }))
              }
            >
              Copy address
            </Menu.Item>
          ) : null}
          {admin ? (
            <>
              <Menu.Item onClick={onTest}>Send test message</Menu.Item>
              <Menu.Separator />
              <Menu.Item variant="danger" onClick={() => setDeleting(true)}>
                Delete inbox
              </Menu.Item>
            </>
          ) : null}
        </Menu.Popup>
      </Menu.Root>
      <Confirm
        open={deleting}
        onOpenChange={setDeleting}
        title={`Delete ${address}?`}
        action="Delete inbox"
        onConfirm={() => remove.mutate()}
      >
        Its mail is deleted too and cannot be restored. New mail to the address is refused.
      </Confirm>
    </>
  );
}

/** The frame of one inbox: its views, its name, and a new message. */
function InboxFrame({
  address,
  inbox,
  view,
  instance,
  reading,
  quiet,
  onTest,
  go,
  children,
}: {
  address: string;
  inbox?: Inbox;
  view: View;
  instance: Instance;
  /** Whether a thread takes the screen of a phone, which has room for one bar. */
  reading: boolean;
  /** Whether the page has a filled button of its own, so that Compose is not one. */
  quiet: boolean;
  onTest: () => void;
  go: Go;
  children: ReactNode;
}) {
  const phone = usePhone();
  const admin = useRole("admin");
  const writes = useRole("approver");
  return (
    <div className="grid h-dvh grid-cols-[minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)] md:grid-cols-[56px_minmax(0,1fr)] md:grid-rows-[52px_minmax(0,1fr)]">
      <Rail address={address} inbox={inbox} view={view} email={instance.email} hidden={reading} />
      <header
        className={cx(
          "row-start-1 flex h-13 min-w-0 items-center gap-2 px-2 max-sm:gap-1 md:col-start-2 md:grid md:grid-cols-[1fr_auto_1fr] md:pr-2 md:pl-0",
          reading && "max-md:hidden",
        )}
      >
        <div className="flex min-w-0 items-center gap-0.5 max-md:flex-1 md:col-start-2">
          <A
            href={INBOXES}
            className="flex h-8 shrink-0 items-center rounded-md px-2 text-muted transition-colors duration-100 hover:bg-hover hover:text-ink pointer-coarse:h-10"
          >
            <ArrowLeft size={17} aria-hidden className="md:hidden" />
            <span className="max-md:sr-only">Inboxes</span>
          </A>
          {address ? (
            <>
              <span aria-hidden className="text-faint max-md:hidden">
                /
              </span>
              <Switcher address={address} go={go} />
            </>
          ) : null}
          {inbox?.practice ? (
            <Tooltip label="Nothing agents write here leaves">
              <A
                href={inboxPath(address, "practice")}
                className="arrive flex h-6 shrink-0 items-center rounded-full border border-line-strong px-2 font-medium text-muted text-xs transition-colors duration-100 hover:text-ink"
              >
                Practice
              </A>
            </Tooltip>
          ) : null}
          {inbox ? (
            <>
              {phone ? null : <CopyButton value={address} label="Copy address" />}
              {admin || phone ? (
                <InboxMenu address={address} copies={phone} onTest={onTest} go={go} />
              ) : null}
            </>
          ) : null}
        </div>
        <div className="flex shrink-0 justify-end">
          {inbox && writes ? (
            <Compose key={address} from={address} quiet={quiet} onNavigate={go} />
          ) : null}
        </div>
      </header>
      <div className="row-start-3 flex min-h-0 min-w-0 md:col-start-2 md:row-start-2 md:pr-2 md:pb-2">
        <div className={PANEL}>{children}</div>
      </div>
    </div>
  );
}

/** Where a person is in the mail: a place, and the thread that is open. */
export interface MailAt {
  /** The address in the URL; a thread's URL has none. */
  inbox?: string;
  thread?: string;
  /** The message a URL points at. */
  anchor: string;
  place: Place;
}

/** Reads mail: a list, and the thread open beside it, or over it on a small window. */
export function MailPage({
  at,
  instance,
  go,
  onSearch,
}: {
  at: MailAt;
  instance: Instance;
  go: Go;
  onSearch: (q: string) => void;
}) {
  const { place, thread, anchor } = at;
  const queryClient = useQueryClient();
  const wide = useWide();
  const admin = useRole("admin");
  const opened = useThread(thread);
  const known = useRef("");
  const address = at.inbox ?? opened.data?.pages[0]?.data[0]?.inbox ?? known.current;
  known.current = address;
  const inbox = useQuery({ ...inboxQuery(address), enabled: Boolean(address) && !place.review });
  const mail = useEntries(place, address || undefined);
  const { entries } = mail;
  const listHref = place.review
    ? reviewPath(place.review, place.q)
    : inboxPath(address, place.view, place.q);
  const byMessage = entries.findIndex((e) => e.id === anchor);
  const index = byMessage >= 0 ? byMessage : entries.findIndex((e) => e.thread === thread);
  const current = thread ? entries[index] : undefined;
  const beside = (by: 1 | -1) => (current ? entries[index + by]?.href : undefined);
  const [before, after] = [beside(-1), beside(1)];

  const left = useRef<Left>(undefined);
  if (current) left.current = { id: current.id, index };
  else if (thread) left.current ??= { index: -1 };
  const origin = useRef<{ thread: string; href: string }>(undefined);
  if (!thread) origin.current = undefined;
  else if (current) origin.current = { thread, href: threadPath(thread, current.id, place) };
  const source =
    thread && !current && origin.current?.thread !== thread ? origin.current : undefined;
  const back = source?.href ?? listHref;
  const leave = () => go(back, { keep: !source });

  useShortcut(
    after ? { keys: "j", description: "Next", group: "Mail", run: () => go(after) } : undefined,
  );
  useShortcut(
    before
      ? { keys: "k", description: "Previous", group: "Mail", run: () => go(before) }
      : undefined,
  );
  useShortcut(
    thread
      ? {
          keys: "escape",
          description: source ? "Back" : "Back to the list",
          group: "Mail",
          run: leave,
        }
      : undefined,
  );
  const missing = inbox.isError && !inbox.data;
  const queueTitle = place.review === "held" ? "Held" : "To approve";
  const viewTitle =
    place.view === "rules"
      ? `Rules of ${address}`
      : place.view === "practice"
        ? `Practice of ${address}`
        : address;
  useTitle(thread ? undefined : place.review ? queueTitle : address ? viewTitle : undefined);
  const test = useAction({
    run: () =>
      ask(
        client.POST("/v1/inboxes/{inbox}/test-message", { params: { path: { inbox: address } } }),
      ),
    done: () => "A test message arrived",
    failed: "The test message was not created.",
  });

  const tabless = useRouterState({
    select: (s) =>
      s.location.pathname === REVIEW && (s.location.search as { tab?: string }).tab === undefined,
  });
  const chosen = tabless && place.review === "held";
  const heldHref = reviewPath("held", place.q);
  const going = useRef(go);
  going.current = go;
  useEffect(() => {
    if (chosen) going.current(heldHref, { replace: true });
  }, [chosen, heldHref]);

  const queue = place.view === "approve" || place.view === "held";
  const [settled, setSettled] = useState<Settled>();
  const stay = useStay(`${thread} ${anchor}`);
  const advanced = useRef(0);

  /** Goes on to the message of a queue that waits below one, or else to the first. Review goes on to what is held once nothing is left to approve. */
  const advance = async (from?: string) => {
    const list = await queryClient
      .fetchInfiniteQuery({ ...messagesQuery(waitingFilter(place, address)), staleTime: 0 })
      .catch(() => undefined);
    const all = list?.pages.flatMap((p) => p.data);
    const waits = all?.filter((m) => !approvedBy(m, instance.email));
    const below = entries.slice(entries.findIndex((e) => e.id === from) + 1).map((e) => e.id);
    const next = waits?.find((m) => below.includes(m.id)) ?? waits?.[0];
    advanced.current = Date.now();
    if (!next) {
      const held = place.review === "approve" && !place.q && all?.length === 0 && instance.held > 0;
      return go(held ? heldHref : listHref, { move: "next", replace: true });
    }
    await queryClient.prefetchInfiniteQuery({ ...threadQuery(next.thread_id), staleTime: 10_000 });
    advanced.current = Date.now();
    go(threadPath(next.thread_id, next.id, place), { move: "next", replace: true });
  };

  /** Shows a decision for a moment. In a queue its line then leaves the list, and the next message comes. */
  const onDecided = async (id: string, { decision, leaves }: Decided) => {
    if (!queue) return;
    if (leaves) setSettled({ id, decision, gone: false });
    const stayed = await stay(SHOWN_MS);
    if (leaves) setSettled({ id, decision, gone: true });
    if ((await stay(FOLD_MS)) && stayed) await advance(id);
  };

  const split = wide && Boolean(thread);
  const panes = (
    <main className="flex min-h-0 flex-1">
      {split || !thread ? (
        <MailList
          place={place}
          name={address}
          mail={mail}
          settled={settled}
          current={thread ? (current?.id ?? "") : undefined}
          split={split}
          left={() => {
            const was = left.current;
            left.current = undefined;
            return was;
          }}
          onSearch={onSearch}
          action={
            admin ? (
              <Button loading={test.isPending} onClick={() => test.mutate()}>
                Send test message
              </Button>
            ) : undefined
          }
        />
      ) : null}
      {thread ? (
        <ThreadView
          key={thread}
          id={thread}
          anchor={anchor}
          place={place}
          split={split}
          back={back}
          toMessage={Boolean(source)}
          onBack={leave}
          before={before}
          after={after}
          guarded={() => Date.now() - advanced.current < GUARD_MS}
          onDecided={onDecided}
          onDeleted={(m, last) => {
            if (queue && (last || m.id === current?.id)) void advance(m.id);
            else if (last) go(listHref);
          }}
          go={go}
        />
      ) : null}
    </main>
  );
  if (place.review) return panes;
  return (
    <InboxFrame
      address={missing ? "" : address}
      inbox={inbox.data}
      view={place.view}
      instance={instance}
      reading={Boolean(thread)}
      quiet={Boolean(thread) || place.view === "rules"}
      onTest={() => test.mutate()}
      go={go}
    >
      {missing && !thread ? (
        <LoadFailed what="The inbox" error={inbox.error} />
      ) : place.view === "rules" && !thread ? (
        <main className="scroll-quiet relative min-h-0 flex-1 scroll-pb-20 overflow-y-auto [view-transition-name:page]">
          <div
            id="content"
            tabIndex={-1}
            className="mx-auto flex max-w-[600px] flex-col gap-6 px-4 pt-6 pb-16 outline-none sm:pt-10"
          >
            <h1 tabIndex={-1} className="font-medium text-2xl outline-none">
              Rules
            </h1>
            {inbox.data && admin ? <Rules key={inbox.data.id} inbox={inbox.data} /> : null}
            {inbox.data && !admin ? <RulesInForce inbox={inbox.data} /> : null}
          </div>
        </main>
      ) : (
        panes
      )}
    </InboxFrame>
  );
}
