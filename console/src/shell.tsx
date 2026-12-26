import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { BookOpen, Keyboard, LogOut, Menu as MenuIcon, Search, UserRound } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { ask, client, type Instance, type Role, reaches } from "./api.ts";
import {
  A,
  Avatar,
  Button,
  Count,
  Current,
  cx,
  Drawer,
  Kbd,
  Mark,
  Menu,
  PageIcon,
  type PageIconName,
  Status,
  useShortcut,
  useShortcutsHelp,
} from "./kit/index.ts";
import {
  ACTIVITY,
  AGENTS,
  DOMAINS,
  docsPath,
  INBOXES,
  KEYS,
  LOGIN,
  PEOPLE,
  REVIEW,
  SENDING,
  SETTINGS,
  toApprove,
  WEBHOOKS,
} from "./paths.ts";
import { instanceQuery } from "./queries.ts";

export interface NavPage {
  label: string;
  href: string;
  /** Goes there after G. */
  key: string;
  icon: PageIconName;
  /** Who opens it, when not everybody does. */
  role?: Role;
}

const PAGES: { group: string; pages: NavPage[] }[] = [
  {
    group: "mail",
    pages: [
      { label: "Inboxes", href: INBOXES, key: "i", icon: "envelope" },
      { label: "Review", href: REVIEW, key: "r", icon: "rubberStamp" },
    ],
  },
  {
    group: "connect",
    pages: [
      { label: "Agents", href: AGENTS, key: "a", icon: "bubble", role: "admin" },
      { label: "API keys", href: KEYS, key: "k", icon: "key", role: "admin" },
      { label: "Webhooks", href: WEBHOOKS, key: "w", icon: "hook", role: "admin" },
    ],
  },
  {
    group: "instance",
    pages: [
      { label: "People", href: PEOPLE, key: "p", icon: "people", role: "admin" },
      { label: "Domains", href: DOMAINS, key: "d", icon: "at", role: "admin" },
      { label: "Sending", href: SENDING, key: "s", icon: "loop", role: "admin" },
      { label: "Activity", href: ACTIVITY, key: "t", icon: "receipt", role: "admin" },
      { label: "Settings", href: SETTINGS, key: "e", icon: "cog" },
    ],
  },
];

/** The pages a role opens, in their groups. */
export const navOf = (role: Role) =>
  PAGES.map(({ group, pages }) => ({
    group,
    pages: pages.filter((page) => reaches(role, page.role ?? "reader")),
  })).filter(({ pages }) => pages.length > 0);

/** Ends the session and shows Log in. */
export function useLogOut() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  return async () => {
    await ask(client.POST("/v1/logout")).catch(() => undefined);
    queryClient.clear();
    void navigate({ to: LOGIN, replace: true });
  };
}

/** The account: its settings, the shortcuts, what the documentation of this version says about the page on screen, and the way out. */
export function AccountMenu({ email, rail }: { email: string; rail?: boolean }) {
  const navigate = useNavigate();
  const docs = useQuery({ ...instanceQuery(), enabled: false }).data?.docs_url;
  const path = useRouterState({ select: (s) => s.location.pathname });
  const openHelp = useShortcutsHelp();
  const logOut = useLogOut();
  return (
    <Menu.Root>
      <Menu.Trigger
        aria-label={rail ? `Account ${email}` : undefined}
        className={cx(
          "flex items-center gap-2.5 rounded-md text-left transition-colors duration-100 hover:bg-hover data-popup-open:bg-hover",
          rail ? "p-1" : "w-full px-2 py-1.5",
        )}
      >
        <Avatar name={email} small />
        {rail ? null : <span className="min-w-0 truncate text-muted">{email}</span>}
      </Menu.Trigger>
      <Menu.Popup>
        {rail ? <Menu.Label>{email}</Menu.Label> : null}
        <Menu.Item onClick={() => void navigate({ to: SETTINGS })}>
          <UserRound size={15} aria-hidden className="text-muted" />
          Account
        </Menu.Item>
        <Menu.Item onClick={openHelp}>
          <Keyboard size={15} aria-hidden className="text-muted" />
          Keyboard shortcuts
        </Menu.Item>
        {docs ? (
          <Menu.Item render={<a href={docsPath(docs, path)} target="_blank" rel="noreferrer" />}>
            <BookOpen size={15} aria-hidden className="text-muted" />
            Documentation
          </Menu.Item>
        ) : null}
        <Menu.Item onClick={() => void logOut()}>
          <LogOut size={15} aria-hidden className="text-muted" />
          Log out
        </Menu.Item>
      </Menu.Popup>
    </Menu.Root>
  );
}

function GoTo({ page, go }: { page: NavPage; go: (href: string) => void }) {
  useShortcut({
    keys: `g ${page.key}`,
    description: page.label,
    group: "Go to",
    run: () => go(page.href),
  });
  return null;
}

/** The shortcuts that go to a page, on every screen. */
export const GoToKeys = ({ role, go }: { role: Role; go: (href: string) => void }) =>
  navOf(role)
    .flatMap(({ pages }) => pages)
    .map((page) => <GoTo key={page.href} page={page} go={go} />);

function Sidebar({
  instance,
  current,
  onSearch,
  onNear,
}: {
  instance: Instance;
  current: string;
  onSearch: () => void;
  onNear?: (href: string) => void;
}) {
  return (
    <>
      <A href={INBOXES} className="flex h-13 shrink-0 items-center gap-2.5 rounded-md px-4">
        <Mark />
        <span className="min-w-0 truncate font-medium">{instance.hostname}</span>
      </A>
      <div className="px-2.5 pb-3">
        <button
          type="button"
          onClick={onSearch}
          className="flex h-8 w-full items-center gap-2.5 rounded-md border border-control bg-surface px-2 text-muted shadow-control transition-colors duration-100 hover:text-ink pointer-coarse:h-10"
        >
          <Search size={15} aria-hidden />
          <span className="flex-1 text-left">Search</span>
          <Kbd keys="mod+k" className="pointer-coarse:hidden" />
        </button>
      </div>
      <nav
        aria-label="Console"
        className="scroll-quiet relative flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-2.5"
      >
        {navOf(instance.role).map(({ group, pages }) => (
          <div key={group} className="flex flex-col gap-px">
            {pages.map(({ label, href, icon }) => (
              <A
                key={href}
                href={href}
                aria-current={href === current ? "page" : undefined}
                onPointerEnter={() => onNear?.(href)}
                onFocus={() => onNear?.(href)}
                className={cx(
                  "relative isolate flex h-8 items-center gap-2.5 rounded-md px-2 font-medium transition-colors duration-100 pointer-coarse:h-10",
                  href === current ? "text-ink" : "text-muted hover:bg-hover hover:text-ink",
                )}
              >
                {href === current ? <Current /> : null}
                <PageIcon name={icon} />
                <span className="flex-1">{label}</span>
                {href === REVIEW && toApprove(instance) + instance.held > 0 ? (
                  <Count>{toApprove(instance) + instance.held}</Count>
                ) : null}
              </A>
            ))}
          </div>
        ))}
      </nav>
      <div className="flex flex-col gap-1 p-2.5">
        {instance.sending === "off" && instance.role === "admin" ? (
          <A
            href={SENDING}
            className="flex h-8 items-center rounded-md px-2 hover:bg-hover pointer-coarse:h-10"
          >
            <Status status="warn">Sending is off</Status>
          </A>
        ) : null}
        <AccountMenu email={instance.email} />
      </div>
    </>
  );
}

/** What the pages of a console sit on. */
export const PANEL =
  "flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-surface [view-transition-group:contain] [view-transition-name:panel] md:rounded-xl md:border md:border-line";

/** The frame of the pages about the whole instance. */
export function Shell({
  instance,
  current,
  path,
  bare,
  onSearch,
  onNear,
  children,
}: {
  instance: Instance;
  /** The page of the sidebar that is open. */
  current: string;
  path: string;
  /** Leaves out the bar of a phone, for a thread that has its own. */
  bare?: boolean;
  onSearch: () => void;
  /** Called with a page when the pointer or the focus reaches its link, to have it ready. */
  onNear?: (href: string) => void;
  children: ReactNode;
}) {
  const [menu, setMenu] = useState(false);
  // biome-ignore lint/correctness/useExhaustiveDependencies: the menu closes when the page changes
  useEffect(() => setMenu(false), [path]);
  const sidebar = (
    <Sidebar instance={instance} current={current} onSearch={onSearch} onNear={onNear} />
  );
  return (
    <div className="flex h-dvh flex-col md:flex-row">
      <aside className="flex w-[232px] shrink-0 flex-col [view-transition-name:side] max-md:hidden">
        {sidebar}
      </aside>
      <div
        className={cx(
          "flex h-13 shrink-0 items-center gap-2 border-line border-b px-2 md:hidden",
          bare && "hidden",
        )}
      >
        <Button variant="ghost" iconOnly aria-label="Menu" onClick={() => setMenu(true)}>
          <MenuIcon size={18} aria-hidden />
        </Button>
        <Mark />
        <span className="min-w-0 truncate font-medium">{instance.hostname}</span>
      </div>
      <Drawer open={menu} onOpenChange={setMenu} label="Menu">
        {sidebar}
      </Drawer>
      <div className="flex min-h-0 min-w-0 flex-1 md:py-2 md:pr-2">
        <div className={PANEL}>{children}</div>
      </div>
    </div>
  );
}
