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
import { type ReactNode, useEffect, useState } from "react";
import { errorText, type Instance, isSignedOut, needsPasskey, type Role } from "./api.ts";
import {
  Button,
  type Command,
  CommandMenu,
  EmptyState,
  LINK,
  Page,
  PageIcon,
} from "./kit/index.ts";
import { ActivityPage } from "./pages/activity.tsx";
import { AgentsPage } from "./pages/agents.tsx";
import { agentClientOf } from "./pages/agents-model.ts";
import { LinkPage, LoginPage, PasskeyPage, SetupPage } from "./pages/auth.tsx";
import { ConsentPage } from "./pages/consent.tsx";
import { DomainPage, DomainsPage } from "./pages/domains.tsx";
import { InboxesPage } from "./pages/inboxes.tsx";
import { KeysPage } from "./pages/keys.tsx";
import { MailPage } from "./pages/mail.tsx";
import { PeoplePage } from "./pages/people.tsx";
import { SendingPage } from "./pages/sending.tsx";
import { SettingsPage } from "./pages/settings.tsx";
import { WebhooksPage } from "./pages/webhooks.tsx";
import {
  ACTIVITY,
  AGENTS,
  CONSENT,
  DOMAINS,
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
import { GoToKeys, navOf, Shell } from "./shell.tsx";
import { isStill, useRole } from "./ui.tsx";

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
  if (needsPasskey(instance.error)) return <PasskeyPage />;
  if (instance.data) return <Frame instance={instance.data} />;
  if (instance.isError)
    return (
      <main className="grid min-h-dvh place-items-center">
        <EmptyState title="The console did not load." description={errorText(instance.error)} />
      </main>
    );
  return null;
}

/** Holds the page. An inbox has a frame of its own, which leaves the rest of the instance out. */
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
  const commands: Command[] = [
    ...pages.map(({ label, href, key, icon }) => ({
      id: href,
      label,
      group: "Go to",
      keys: `g ${key}`,
      icon: <PageIcon name={icon} />,
      run: () => go(href),
    })),
    ...inboxes.map((inbox) => ({
      id: inbox.id,
      label: inbox.address,
      group: "Inboxes",
      keywords: [inbox.name],
      icon: <PageIcon name="envelope" />,
      run: () => go(inboxPath(inbox.address)),
    })),
  ];
  return (
    <>
      <GoToKeys role={instance.role} go={go} />
      {inInbox ? (
        <Outlet />
      ) : (
        <Shell
          instance={instance}
          current={thread ? REVIEW : (current ?? "")}
          path={path}
          bare={thread}
          onSearch={() => setSearching(true)}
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
  { bare = false, role }: { bare?: boolean; role?: Role } = {},
) {
  const route = createRoute({
    getParentRoute: () => root,
    path,
    validateSearch: (search: Search): Search => search,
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

function useEntered() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  return () => {
    queryClient.clear();
    void navigate({ to: "/", replace: true });
  };
}

function Setup({ code }: { code: string }) {
  const state = useQuery(stateQuery());
  const onDone = useEntered();
  if (state.data && !state.data.setup_required) return <Leave to={LOGIN} />;
  return <SetupPage code={code} onDone={onDone} />;
}

function UseLink({ kind, token }: { kind: "invitation" | "password"; token: string }) {
  return <LinkPage key={token} kind={kind} token={token} onDone={useEntered()} />;
}

function Login() {
  return <LoginPage onDone={useEntered()} />;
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
    <MailPage
      at={{
        inbox: params.address,
        thread: params.id,
        anchor,
        place: placeOf(inReview ? { review: queueOf(search.tab, instance), q: search.q } : search),
      }}
      instance={instance}
      go={(href, how) =>
        void navigate({
          ...splitHref(href, how),
          ...(how?.move ? { viewTransition: moves(how.move) } : {}),
        })
      }
      onSearch={(q) =>
        void navigate({
          to: match.pathname,
          search: { ...search, q: q || undefined },
          replace: true,
          resetScroll: false,
          viewTransition: false,
        })
      }
    />
  );
}

const mailRoute = createRoute({ getParentRoute: () => root, id: "mail", component: Mail });

const mailPaths = [`${INBOXES}/$address`, "/threads/$id", REVIEW].map((path) =>
  createRoute({
    getParentRoute: () => mailRoute,
    path,
    validateSearch: (search: Search): Search => search,
  }),
);

const mail = mailRoute.addChildren(mailPaths);

const BARE = { bare: true };
const ADMIN = { role: "admin" } as const;

const routes = [
  home,
  page(SETUP, ({ hash }) => <Setup code={hash} />, BARE),
  page(LOGIN, () => <Login />, BARE),
  page(JOIN, ({ hash }) => <UseLink kind="invitation" token={hash} />, BARE),
  page(PASSWORD, ({ hash }) => <UseLink kind="password" token={hash} />, BARE),
  page(
    CONSENT,
    ({ search, href }) => (
      <ConsentPage search={search} href={href} onLeave={(to) => window.location.assign(to)} />
    ),
    BARE,
  ),
  page(INBOXES, ({ search, go, replace }) => (
    <InboxesPage q={queryOf(search)} onSearch={(q) => replace(q ? { q } : {})} onNavigate={go} />
  )),
  mail,
  page(PEOPLE, () => <PeoplePage />, ADMIN),
  page(DOMAINS, ({ go }) => <DomainsPage onNavigate={go} />, ADMIN),
  page(
    `${DOMAINS}/$name`,
    ({ params, go }) => <DomainPage key={params.name} name={params.name ?? ""} onNavigate={go} />,
    ADMIN,
  ),
  page(
    SENDING,
    ({ search, go }) => {
      const service = search.service === undefined ? undefined : String(search.service);
      return <SendingPage key={service} service={service} onNavigate={go} />;
    },
    ADMIN,
  ),
  page(
    AGENTS,
    ({ search, go }) => <AgentsPage current={agentClientOf(search.client)} onNavigate={go} />,
    ADMIN,
  ),
  page(KEYS, () => <KeysPage />, ADMIN),
  page(WEBHOOKS, () => <WebhooksPage />, ADMIN),
  page(ACTIVITY, () => <ActivityPage />, ADMIN),
  page(SETTINGS, () => <SettingsPage />),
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
