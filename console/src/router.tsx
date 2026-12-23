import {
  AppShell,
  type CommandItem,
  CommandMenu,
  EmptyState,
  PageIcon,
  type ShellPage,
  type ShellView,
  Status,
} from "@afluem/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createRootRoute,
  createRoute,
  createRouter,
  Link,
  Outlet,
  type RouterHistory,
  redirect,
  useNavigate,
  useRouterState,
} from "@tanstack/react-router";
import { CloudOff } from "lucide-react";
import { useEffect, useState } from "react";
import { ask, client, errorText, type Instance, isSignedOut } from "./api.ts";
import { ActivityPage } from "./pages/activity.tsx";
import { AgentsPage } from "./pages/agents.tsx";
import { agentClientOf } from "./pages/agents-model.ts";
import { LoginPage, SetupPage } from "./pages/auth.tsx";
import { ConsentPage } from "./pages/consent.tsx";
import { DomainPage, DomainsPage } from "./pages/domains.tsx";
import { InboxPage } from "./pages/inbox.tsx";
import { InboxesPage } from "./pages/inboxes.tsx";
import { KeysPage } from "./pages/keys.tsx";
import { ReviewPage } from "./pages/review.tsx";
import { SendingPage } from "./pages/sending.tsx";
import { SettingsPage } from "./pages/settings.tsx";
import { ThreadPage } from "./pages/thread.tsx";
import { WebhooksPage } from "./pages/webhooks.tsx";
import {
  ACTIVITY,
  AGENTS,
  CONSENT,
  DOMAINS,
  INBOXES,
  inboxPath,
  KEYS,
  LOGIN,
  REVIEW,
  SENDING,
  SETTINGS,
  SETUP,
  splitHref,
  takeReturn,
  WEBHOOKS,
} from "./paths.ts";
import { inboxesQuery, instanceQuery, stateQuery } from "./queries.ts";

const pages = (waiting?: number): (ShellPage | { group: string })[] => [
  { id: "inboxes", label: "Inboxes", href: INBOXES, key: "i", icon: <PageIcon name="envelope" /> },
  {
    id: "review",
    label: "Review",
    href: REVIEW,
    key: "r",
    icon: <PageIcon name="rubberStamp" />,
    count: waiting,
  },
  { group: "Connect" },
  { id: "agents", label: "Agents", href: AGENTS, key: "a", icon: <PageIcon name="bubble" /> },
  { id: "keys", label: "API keys", href: KEYS, key: "k", icon: <PageIcon name="key" /> },
  { id: "webhooks", label: "Webhooks", href: WEBHOOKS, key: "w", icon: <PageIcon name="hook" /> },
  { group: "Instance" },
  { id: "domains", label: "Domains", href: DOMAINS, key: "d", icon: <PageIcon name="at" /> },
  { id: "sending", label: "Sending", href: SENDING, key: "s", icon: <PageIcon name="loop" /> },
  {
    id: "activity",
    label: "Activity",
    href: ACTIVITY,
    key: "t",
    icon: <PageIcon name="receipt" />,
  },
];

const view = (waiting?: number): ShellView => ({
  id: "inbox",
  label: "Inbox",
  icon: <PageIcon name="envelope" />,
  density: "comfortable",
  pages: pages(waiting),
});

/** The sidebar page of a path; a thread belongs to Inboxes. */
export function pageOf(path: string) {
  if (path.startsWith("/threads/")) return "inboxes";
  const page = pages().find(
    (p) => "href" in p && (path === p.href || path.startsWith(`${p.href}/`)),
  );
  return page && "id" in page ? page.id : "";
}

const isPublic = (path: string) => path === SETUP || path === LOGIN || path === CONSENT;

function Root() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  return isPublic(path) ? <Outlet /> : <SignedIn />;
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
  if (instance.data) return <Shell instance={instance.data} />;
  if (instance.isError)
    return (
      <main className="grid min-h-dvh place-items-center px-4">
        <EmptyState
          icon={<CloudOff size={16} aria-hidden />}
          title="The console did not load."
          description={errorText(instance.error)}
        />
      </main>
    );
  return null;
}

function Shell({ instance }: { instance: Instance }) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const go = (href: string) => navigate(splitHref(href));
  const path = useRouterState({ select: (s) => s.location.pathname });
  const reviewing = useRouterState({ select: (s) => "review" in s.location.search });
  const [commandOpen, setCommandOpen] = useState(false);
  const inboxes = useQuery({ ...inboxesQuery(), enabled: commandOpen }).data?.data ?? [];
  const commands: CommandItem[] = [
    ...pages().flatMap((page) =>
      "id" in page
        ? [
            {
              id: page.id,
              label: page.label,
              group: "Go to",
              icon: page.icon,
              keys: `g ${page.key}`,
              onSelect: () => go(page.href),
            },
          ]
        : [],
    ),
    { id: "settings", label: "Instance", group: "Go to", onSelect: () => go(SETTINGS) },
    ...inboxes.map((inbox) => ({
      id: inbox.id,
      label: inbox.address,
      group: "Inboxes",
      keywords: [inbox.name],
      icon: <PageIcon name="envelope" />,
      onSelect: () => go(inboxPath(inbox.address)),
    })),
  ];
  return (
    <>
      <AppShell
        workspace={{ name: instance.hostname, initials: "In" }}
        user={{ name: instance.email.split("@")[0] ?? "", email: instance.email }}
        views={[view(instance.waiting_approval)]}
        view="inbox"
        page={reviewing ? "review" : pageOf(path)}
        settingsHref={SETTINGS}
        onNavigate={go}
        renderLink={({ href, ...props }) => (
          <Link {...splitHref(href)} activeOptions={{ exact: true }} {...props} />
        )}
        onOpenCommandMenu={() => setCommandOpen(true)}
        onLogOut={async () => {
          await ask(client.POST("/v1/logout")).catch(() => undefined);
          queryClient.clear();
          navigate({ to: LOGIN, replace: true });
        }}
        sidebarFooter={
          instance.sending === "off" ? (
            <Link to={SENDING} className="af-health af-health--foot">
              <Status status="warn">Sending is off</Status>
            </Link>
          ) : undefined
        }
      >
        <Outlet />
      </AppShell>
      <CommandMenu items={commands} open={commandOpen} onOpenChange={setCommandOpen} />
    </>
  );
}

function NotFound() {
  return (
    <EmptyState
      icon={<CloudOff size={16} aria-hidden />}
      title="This page does not exist."
      action={
        <Link className="af-link" to={INBOXES}>
          Inboxes
        </Link>
      }
    />
  );
}

const root = createRootRoute({ component: Root, notFoundComponent: NotFound });

type Search = Record<string, unknown>;

/** A page: its path, and what it renders with the path's parameters and the query. */
function page(
  path: string,
  render: (at: {
    params: Record<string, string>;
    search: Search;
    hash: string;
    href: string;
    go: (href: string) => void;
    replace: (search: Search) => void;
  }) => React.ReactNode,
) {
  const route = createRoute({
    getParentRoute: () => root,
    path,
    validateSearch: (search: Search): Search => search,
    component: function Page() {
      const navigate = useNavigate();
      const location = useRouterState({ select: (s) => s.location });
      return render({
        params: route.useParams() as Record<string, string>,
        search: route.useSearch(),
        hash: location.hash,
        href: location.href,
        go: (href) => void navigate(splitHref(href)),
        replace: (search) =>
          void navigate({ to: location.pathname, search, replace: true, resetScroll: false }),
      });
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

function Login() {
  return <LoginPage onDone={useEntered()} />;
}

const routes = [
  home,
  page(SETUP, ({ hash }) => <Setup code={hash} />),
  page(LOGIN, () => <Login />),
  page(CONSENT, ({ search, href }) => (
    <ConsentPage search={search} href={href} onLeave={(to) => window.location.assign(to)} />
  )),
  page(INBOXES, ({ search, go, replace }) => (
    <InboxesPage q={queryOf(search)} onSearch={(q) => replace(q ? { q } : {})} onNavigate={go} />
  )),
  page(`${INBOXES}/$address`, ({ params, search, go, replace }) => (
    <InboxPage
      key={params.address}
      address={params.address ?? ""}
      tab={search.tab === "held" || search.tab === "rules" ? search.tab : "threads"}
      q={queryOf(search)}
      onSearch={(q) => replace(q ? { q } : {})}
      onNavigate={go}
    />
  )),
  page("/threads/$id", ({ params, search, hash, go }) => (
    <ThreadPage
      key={params.id}
      id={params.id ?? ""}
      anchor={hash}
      review={search.review === "approve" || search.review === "held" ? search.review : undefined}
      onNavigate={go}
    />
  )),
  page(REVIEW, ({ search }) => <ReviewPage tab={search.tab === "held" ? "held" : "approve"} />),
  page(DOMAINS, ({ go }) => <DomainsPage onNavigate={go} />),
  page(`${DOMAINS}/$name`, ({ params, go }) => (
    <DomainPage key={params.name} name={params.name ?? ""} onNavigate={go} />
  )),
  page(SENDING, ({ search, go }) => {
    const service = search.service === undefined ? undefined : String(search.service);
    return <SendingPage key={service} service={service} onNavigate={go} />;
  }),
  page(AGENTS, ({ search }) => <AgentsPage current={agentClientOf(search.client)} />),
  page(KEYS, () => <KeysPage />),
  page(WEBHOOKS, () => <WebhooksPage />),
  page(ACTIVITY, () => <ActivityPage />),
  page(SETTINGS, () => <SettingsPage />),
];

/** The console's router; tests give it a history in memory. */
export const createConsoleRouter = (history?: RouterHistory) =>
  createRouter({
    routeTree: root.addChildren(routes),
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
