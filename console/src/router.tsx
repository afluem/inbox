import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createRootRoute,
  createRoute,
  createRouter,
  Link,
  type NavigateOptions,
  Outlet,
  type RouterHistory,
  redirect,
  useNavigate,
  useRouterState,
} from "@tanstack/react-router";
import { BookOpen, Keyboard, LogOut, Plus } from "lucide-react";
import { type ComponentType, type ReactNode, useEffect, useRef, useState } from "react";
import { errorText, type Instance, isSignedOut, needsPasskey, type Role } from "./api.ts";
import {
  Button,
  type Command,
  CommandMenu,
  covered,
  EmptyState,
  LINK,
  Page,
  PageIcon,
  SkipLink,
  useShortcutsHelp,
} from "./kit/index.ts";
import { agentClientOf, agentsPath } from "./pages/agents-model.ts";
import { InboxesPage } from "./pages/inboxes.tsx";
import {
  ACTIVITY,
  AGENTS,
  CONSENT,
  DOMAINS,
  docsPath,
  INBOXES,
  inboxPath,
  JOIN,
  KEYS,
  LOGIN,
  PASSWORD,
  PEOPLE,
  placeOf,
  queueOf,
  REVIEW,
  SENDING,
  SETTINGS,
  SETUP,
  splitHref,
  takeReturn,
  WEBHOOKS,
} from "./paths.ts";
import { inboxesQuery, instanceQuery, stateQuery } from "./queries.ts";
import { GoToKeys, navOf, Shell, useLogOut } from "./shell.tsx";
import { isStill, openLater, useAnnounced, useRole, useTitle } from "./ui.tsx";

/** A page whose script comes when it is asked for. */
interface Later<Props> {
  load: () => Promise<void>;
  loaded: () => ComponentType<Props> | undefined;
}

const later = <Module, Props>(
  from: () => Promise<Module>,
  pick: (module: Module) => ComponentType<Props>,
): Later<Props> => {
  let loaded: ComponentType<Props> | undefined;
  return {
    load: async () => {
      loaded ??= pick(await from());
    },
    loaded: () => loaded,
  };
};

/**
 * Shows a page whose script comes later. Its route waits for `load`, so the
 * page before it stays on screen until this one is whole, and nothing is empty
 * in between. Outside a route it shows once its script is there.
 */
function Show<Props extends object>({ page, props }: { page: Later<Props>; props: Props }) {
  const [failed, setFailed] = useState<{ error: unknown }>();
  const [, draw] = useState(false);
  const Loaded = page.loaded();
  useEffect(() => {
    if (!page.loaded())
      page.load().then(
        () => draw(true),
        (error: unknown) => setFailed({ error }),
      );
  }, [page]);
  if (failed) throw failed.error;
  return Loaded ? <Loaded {...props} /> : null;
}

const activity = () => import("./pages/activity.tsx");
const agents = () => import("./pages/agents.tsx");
const auth = () => import("./pages/auth.tsx");
const consent = () => import("./pages/consent.tsx");
const domains = () => import("./pages/domains.tsx");
const keys = () => import("./pages/keys.tsx");
const mailbox = () => import("./pages/mail.tsx");
const people = () => import("./pages/people.tsx");
const sending = () => import("./pages/sending.tsx");
const settings = () => import("./pages/settings.tsx");
const webhooks = () => import("./pages/webhooks.tsx");

const Activity = later(activity, (m) => m.ActivityPage);
const Agents = later(agents, (m) => m.AgentsPage);
const Consent = later(consent, (m) => m.ConsentPage);
const Domain = later(domains, (m) => m.DomainPage);
const Domains = later(domains, (m) => m.DomainsPage);
const Keys = later(keys, (m) => m.KeysPage);
const ByLink = later(auth, (m) => m.LinkPage);
const LogIn = later(auth, (m) => m.LoginPage);
const Mailbox = later(mailbox, (m) => m.MailPage);
const Passkey = later(auth, (m) => m.PasskeyPage);
const People = later(people, (m) => m.PeoplePage);
const Sending = later(sending, (m) => m.SendingPage);
const SetUp = later(auth, (m) => m.SetupPage);
const Settings = later(settings, (m) => m.SettingsPage);
const Webhooks = later(webhooks, (m) => m.WebhooksPage);

/** The pages whose script comes when it is asked for, by where the sidebar links to them. */
const LATER: Record<string, () => Promise<unknown>> = {
  [ACTIVITY]: activity,
  [AGENTS]: agents,
  [DOMAINS]: domains,
  [KEYS]: keys,
  [PEOPLE]: people,
  [REVIEW]: mailbox,
  [SENDING]: sending,
  [SETTINGS]: settings,
  [WEBHOOKS]: webhooks,
};

/** Words that find a page in the search for what is on it and not in its name. */
const KEYWORDS: Record<string, string[]> = {
  [AGENTS]: ["mcp", "connect", "limits"],
  [DOMAINS]: ["dns", "dkim", "spf", "dmarc", "mx"],
  [KEYS]: ["limits", "token"],
  [PEOPLE]: ["invite", "invitation", "passkey", "roles"],
  [SENDING]: ["suppressions", "suppressed", "bounces", "smtp", "relay"],
  [SETTINGS]: ["account", "password", "passkey", "theme", "appearance", "notices"],
  [WEBHOOKS]: ["screening", "program"],
};

/** The parts of a page that the search goes to by their own name. */
const PARTS = [
  { label: "Screening", href: `${WEBHOOKS}#screening`, icon: "hook" },
  { label: "Suppressed addresses", href: `${SENDING}#suppressed`, icon: "loop" },
] as const;

/** What the search does on the page that makes it, which opens the dialog when it is asked `open`. */
const MAKES = [
  { label: "Create inbox", href: INBOXES, open: "create-inbox" },
  { label: "Create key", href: KEYS, open: "create-key" },
  { label: "Connect agent", href: agentsPath("claude-code") },
  { label: "Invite", href: PEOPLE, open: "invite" },
  { label: "Add domain", href: DOMAINS, open: "add-domain", server: true },
  { label: "Create webhook", href: WEBHOOKS, open: "create-webhook" },
];

const PUBLIC = [SETUP, LOGIN, JOIN, PASSWORD, CONSENT];

/** The page on screen, which a location that is still loading is not. */
const useCurrent = () => useRouterState({ select: (s) => s.matches.at(-1) });

function Root() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  return PUBLIC.includes(path) ? <Outlet /> : <SignedIn />;
}

/** Goes elsewhere once. The router's own Navigate goes again on every render, and a page renders again when the location changes. */
function Leave({ to }: { to: string }) {
  const navigate = useNavigate();
  useEffect(() => {
    void navigate({ to, replace: true });
  }, [navigate, to]);
  return null;
}

function SignedIn() {
  const instance = useQuery(instanceQuery());
  const signedOut = isSignedOut(instance.error);
  const state = useQuery({ ...stateQuery(), enabled: signedOut });
  if (signedOut)
    return state.data ? <Leave to={state.data.setup_required ? SETUP : LOGIN} /> : null;
  if (needsPasskey(instance.error)) return <Show page={Passkey} props={{}} />;
  if (instance.data) return <Frame instance={instance.data} />;
  if (instance.isError)
    return (
      <main className="grid min-h-dvh place-items-center">
        <EmptyState title="The console did not load." description={errorText(instance.error)} />
      </main>
    );
  return null;
}

/**
 * Holds the page. An inbox has a frame of its own, which leaves the rest of
 * the instance out. A page that opens gets the focus on its title when nothing
 * has it or a shortcut led there; a thread, and the list a thread closes to,
 * place the focus themselves.
 */
function Frame({ instance }: { instance: Instance }) {
  const navigate = useNavigate();
  const go = (href: string) => void navigate(splitHref(href));
  const match = useCurrent();
  const path = match?.pathname ?? "";
  const pages = navOf(instance.role).flatMap((group) => group.pages);
  const current = pages.find(({ href }) => path === href || path.startsWith(`${href}/`))?.href;
  const thread = path.startsWith("/threads/");
  const inInbox = isInInbox({ pathname: path, search: match?.search ?? {} });
  const [searching, setSearching] = useState(false);
  const inboxes = useQuery({ ...inboxesQuery(), enabled: searching }).data?.data ?? [];
  const announced = useAnnounced();
  const openHelp = useShortcutsHelp();
  const logOut = useLogOut();
  const admin = instance.role === "admin";
  const moved = useRef(false);
  const seen = useRef(entered);
  useEffect(() => {
    void mailbox().catch(() => undefined);
  }, []);
  const move = (href: string) => {
    moved.current = true;
    go(href);
  };
  useEffect(() => {
    const [was, asked] = [seen.current, moved.current];
    seen.current = path;
    moved.current = false;
    const closes =
      was.startsWith("/threads/") && (path === REVIEW || path.startsWith(`${INBOXES}/`));
    if (was === "" || !path || path.startsWith("/threads/") || closes) return;
    let tries = 0;
    let mine: HTMLElement | undefined;
    let frame = requestAnimationFrame(function look() {
      tries += 1;
      const active = document.activeElement;
      const lost = !active || active === document.body;
      const title = document.querySelector<HTMLElement>("h1");
      if (!covered() && title && title !== mine && (lost || (asked && !mine))) {
        if (!title.hasAttribute("tabindex")) title.tabIndex = -1;
        title.focus({ preventScroll: true });
        mine = title;
      } else if (mine && !lost && active !== mine) return;
      if (tries < 90) frame = requestAnimationFrame(look);
    });
    return () => cancelAnimationFrame(frame);
  }, [path]);
  const commands: Command[] = [
    ...pages.map(({ label, href, key, icon }) => ({
      id: href,
      label,
      group: "Go to",
      keys: `g ${key}`,
      keywords: KEYWORDS[href],
      icon: <PageIcon name={icon} />,
      run: () => move(href),
    })),
    ...(admin ? PARTS : []).map(({ label, href, icon }) => ({
      id: href,
      label,
      group: "Go to",
      icon: <PageIcon name={icon} />,
      run: () => move(href),
    })),
    ...(admin ? MAKES : [])
      .filter((make) => !(make.server && instance.local))
      .map(({ label, href, open }) => ({
        id: `do ${label}`,
        label,
        group: "Do",
        icon: <Plus size={16} aria-hidden />,
        run: () => {
          if (open) openLater(open);
          go(href);
        },
      })),
    {
      id: "do shortcuts",
      label: "Keyboard shortcuts",
      group: "Do",
      keys: "?",
      icon: <Keyboard size={16} aria-hidden />,
      run: () => openHelp?.(),
    },
    ...(instance.docs_url
      ? [
          {
            id: "do docs",
            label: "Documentation",
            group: "Do",
            keywords: ["docs", "help"],
            icon: <BookOpen size={16} aria-hidden />,
            run: () =>
              void window.open(docsPath(instance.docs_url ?? "", path), "_blank", "noopener"),
          },
        ]
      : []),
    {
      id: "do log out",
      label: "Log out",
      group: "Do",
      icon: <LogOut size={16} aria-hidden />,
      run: () => void logOut(),
    },
    ...inboxes.map((inbox) => ({
      id: inbox.id,
      label: inbox.address,
      group: "Inboxes",
      keywords: [inbox.name],
      icon: <PageIcon name="envelope" />,
      run: () => move(inboxPath(inbox.address)),
    })),
  ];
  return (
    <>
      <SkipLink />
      <span role="status" className="sr-only">
        {announced}
      </span>
      <GoToKeys role={instance.role} go={move} />
      {inInbox ? (
        <Outlet />
      ) : (
        <Shell
          instance={instance}
          current={thread ? REVIEW : (current ?? "")}
          path={path}
          bare={thread}
          onSearch={() => setSearching(true)}
          onNear={(href) => void LATER[href]?.()}
        >
          <Outlet />
        </Shell>
      )}
      <CommandMenu commands={commands} open={searching} onOpenChange={setSearching} />
    </>
  );
}

/** What a page shows when the console itself fails. */
function Broken() {
  return (
    <main className="grid min-h-dvh place-items-center">
      <EmptyState
        title="This page did not load."
        action={<Button onClick={() => window.location.reload()}>Load it again</Button>}
      />
    </main>
  );
}

function NotFound() {
  useTitle("Page not found");
  return (
    <Page>
      <EmptyState
        title="This page does not exist."
        action={
          <Link className={LINK} to={INBOXES}>
            Inboxes
          </Link>
        }
      />
    </Page>
  );
}

/** A page for administrators, or where to go instead. */
function ForAdmin({ children }: { children: ReactNode }) {
  if (useRole("admin")) return children;
  return (
    <EmptyState
      title="Only administrators open this page."
      action={
        <Link className={LINK} to={INBOXES}>
          Inboxes
        </Link>
      }
    />
  );
}

const root = createRootRoute({ component: Root, notFoundComponent: NotFound });

type Search = Record<string, unknown>;

/** A page: its path, and what it renders with the path's parameters and the query. One that is not `bare` scrolls in a column, and with a `role` is only for people who have it. */
function page(
  path: string,
  render: (at: {
    params: Record<string, string>;
    search: Search;
    hash: string;
    href: string;
    go: (href: string) => void;
    replace: (search: Search) => void;
  }) => ReactNode,
  { bare = false, role, load }: { bare?: boolean; role?: Role; load?: () => Promise<void> } = {},
) {
  const route = createRoute({
    getParentRoute: () => root,
    path,
    validateSearch: (search: Search): Search => search,
    loader: load,
    component: function RoutePage() {
      const navigate = useNavigate();
      const location = useRouterState({ select: (s) => s.location });
      const content = render({
        params: route.useParams() as Record<string, string>,
        search: route.useSearch(),
        hash: location.hash,
        href: location.href,
        go: (href) => void navigate(splitHref(href)),
        replace: (search) =>
          void navigate({
            to: location.pathname,
            search,
            replace: true,
            resetScroll: false,
            viewTransition: false,
          }),
      });
      if (bare) return content;
      return <Page>{role === "admin" ? <ForAdmin>{content}</ForAdmin> : content}</Page>;
    },
  });
  return route;
}

const queryOf = (search: Search) => (search.q === undefined ? "" : String(search.q));

const home = createRoute({
  getParentRoute: () => root,
  path: "/",
  beforeLoad: () => {
    throw redirect({ href: takeReturn() ?? INBOXES, replace: true });
  },
});

/** The page a person logged in on, which the frame takes as the one its first page follows. */
let entered = "";

/** What follows a login: nothing of who was there before stays, an account exists, and the first page opens. */
function useEntered() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  return () => {
    entered = window.location.pathname;
    queryClient.setQueryData(stateQuery().queryKey, { setup_required: false });
    queryClient.removeQueries({ predicate: (query) => query.queryKey[0] !== "state" });
    void navigate({ to: "/", replace: true });
  };
}

function Setup({ code }: { code: string }) {
  const state = useQuery(stateQuery());
  const onDone = useEntered();
  if (state.data && !state.data.setup_required) return <Leave to="/" />;
  return <Show page={SetUp} props={{ code, onDone }} />;
}

function UseLink({ kind, token }: { kind: "invitation" | "password"; token: string }) {
  return <Show key={token} page={ByLink} props={{ kind, token, onDone: useEntered() }} />;
}

function Login() {
  return <Show page={LogIn} props={{ onDone: useEntered() }} />;
}

/** Whether a place has the frame of one inbox around it, and not the one of the instance. */
function isInInbox({ pathname, search }: { pathname: string; search: Search }): boolean {
  if (pathname.startsWith("/threads/")) return !placeOf(search).review;
  return pathname.startsWith(`${INBOXES}/`);
}

/** How one page gives way to another: `page` for any, `next` for the next message of a queue. */
const moves = (type: "page" | "next"): Extract<NavigateOptions["viewTransition"], object> => ({
  types: ({ fromLocation, toLocation, pathChanged }) => {
    if (!fromLocation || document.hidden || isStill()) return false;
    const [was, is]: Search[] = [fromLocation.search, toLocation.search];
    const typed = was?.q !== is?.q;
    if (!pathChanged && (typed || fromLocation.searchStr === toLocation.searchStr)) return false;
    return isInInbox(fromLocation) === isInInbox(toLocation) ? [type] : [type, "frame"];
  },
});

/** Mail: one component behind three paths, so that a list stays while its threads open. */
function Mail() {
  const instance = useQuery(instanceQuery()).data;
  const match = useCurrent();
  const anchor = useRouterState({ select: (s) => s.location.hash });
  const navigate = useNavigate();
  if (!instance || !match) return null;
  const params = match.params as Record<string, string>;
  const search = match.search as Search;
  const inReview = match.pathname === REVIEW;
  return (
    <Show
      page={Mailbox}
      props={{
        at: {
          inbox: params.address,
          thread: params.id,
          anchor,
          place: placeOf(
            inReview ? { review: queueOf(search.tab, instance), q: search.q } : search,
          ),
        },
        instance,
        go: (href, how) =>
          void navigate({
            ...splitHref(href, how),
            ...(how?.move ? { viewTransition: moves(how.move) } : {}),
          }),
        onSearch: (q) =>
          void navigate({
            to: match.pathname,
            search: { ...search, q: q || undefined },
            replace: true,
            resetScroll: false,
            viewTransition: false,
          }),
      }}
    />
  );
}

const mailRoute = createRoute({
  getParentRoute: () => root,
  id: "mail",
  loader: Mailbox.load,
  component: Mail,
});

const mailPaths = [`${INBOXES}/$address`, "/threads/$id", REVIEW].map((path) =>
  createRoute({
    getParentRoute: () => mailRoute,
    path,
    validateSearch: (search: Search): Search => search,
  }),
);

const mail = mailRoute.addChildren(mailPaths);

const ADMIN = "admin";

const routes = [
  home,
  page(SETUP, ({ hash }) => <Setup code={hash} />, { bare: true, load: SetUp.load }),
  page(LOGIN, () => <Login />, { bare: true, load: LogIn.load }),
  page(JOIN, ({ hash }) => <UseLink kind="invitation" token={hash} />, {
    bare: true,
    load: ByLink.load,
  }),
  page(PASSWORD, ({ hash }) => <UseLink kind="password" token={hash} />, {
    bare: true,
    load: ByLink.load,
  }),
  page(
    CONSENT,
    ({ search, href }) => (
      <Show page={Consent} props={{ search, href, onLeave: (to) => window.location.assign(to) }} />
    ),
    { bare: true, load: Consent.load },
  ),
  page(INBOXES, ({ search, go, replace }) => (
    <InboxesPage q={queryOf(search)} onSearch={(q) => replace(q ? { q } : {})} onNavigate={go} />
  )),
  mail,
  page(PEOPLE, () => <Show page={People} props={{}} />, { role: ADMIN, load: People.load }),
  page(DOMAINS, ({ go }) => <Show page={Domains} props={{ onNavigate: go }} />, {
    role: ADMIN,
    load: Domains.load,
  }),
  page(
    `${DOMAINS}/$name`,
    ({ params, go }) => (
      <Show key={params.name} page={Domain} props={{ name: params.name ?? "", onNavigate: go }} />
    ),
    { role: ADMIN, load: Domain.load },
  ),
  page(
    SENDING,
    ({ search, go }) => {
      const service = search.service === undefined ? undefined : String(search.service);
      return <Show key={service} page={Sending} props={{ service, onNavigate: go }} />;
    },
    { role: ADMIN, load: Sending.load },
  ),
  page(
    AGENTS,
    ({ search, go }) => (
      <Show page={Agents} props={{ current: agentClientOf(search.client), onNavigate: go }} />
    ),
    { role: ADMIN, load: Agents.load },
  ),
  page(KEYS, () => <Show page={Keys} props={{}} />, { role: ADMIN, load: Keys.load }),
  page(WEBHOOKS, () => <Show page={Webhooks} props={{}} />, { role: ADMIN, load: Webhooks.load }),
  page(ACTIVITY, () => <Show page={Activity} props={{}} />, { role: ADMIN, load: Activity.load }),
  page(SETTINGS, () => <Show page={Settings} props={{}} />, { load: Settings.load }),
];

/** The console's router; tests give it a history in memory. */
export const createConsoleRouter = (history?: RouterHistory) =>
  createRouter({
    routeTree: root.addChildren(routes),
    defaultErrorComponent: Broken,
    scrollRestoration: true,
    defaultViewTransition: moves("page"),
    scrollToTopSelectors: ["#page"],
    parseSearch: (query) => Object.fromEntries(new URLSearchParams(query)),
    stringifySearch: (search) => {
      const query = new URLSearchParams(
        Object.entries(search).flatMap(([k, v]) => (v === undefined ? [] : [[k, String(v)]])),
      ).toString();
      return query ? `?${query}` : "";
    },
    ...(history ? { history } : {}),
  });

export const router = createConsoleRouter();
