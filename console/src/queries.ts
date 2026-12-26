import {
  infiniteQueryOptions,
  keepPreviousData,
  MutationCache,
  QueryCache,
  QueryClient,
  queryOptions,
} from "@tanstack/react-query";
import {
  ApiError,
  ask,
  client,
  isSignedOut,
  type Message,
  type MessageStatus,
  needsPasskey,
} from "./api.ts";
import { CHALLENGE_FRESH, hasPasskeys } from "./passkey.ts";

export const PAGE_SIZE = 25;

const LIVE = 10_000;

/** One client for the app and its tests. While a person is signed in, a 401 shows Log in, and a refusal to who has no passkey asks for one. */
export function createQueryClient() {
  const leave = (error: Error) => {
    const { queryKey } = instanceQuery();
    if ((isSignedOut(error) || needsPasskey(error)) && queryClient.getQueryData(queryKey))
      void queryClient.resetQueries({ queryKey, exact: true });
  };
  const queryClient: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError: leave }),
    mutationCache: new MutationCache({ onError: leave }),
    defaultOptions: {
      queries: {
        networkMode: "always",
        retry: (failures, error) => failures < 1 && !(error instanceof ApiError),
        retryDelay: 500,
      },
      mutations: { networkMode: "always" },
    },
  });
  return queryClient;
}

export const stateQuery = () =>
  queryOptions({ queryKey: ["state"], queryFn: () => ask(client.GET("/v1/state")) });

/** What a browser needs to log in with a passkey. A challenge ends, so it is asked for again in time. */
export const passkeyLoginQuery = () =>
  queryOptions({
    queryKey: ["passkey-login"],
    queryFn: () => ask(client.POST("/v1/login/passkey/challenge")),
    enabled: hasPasskeys(),
    staleTime: CHALLENGE_FRESH,
    refetchInterval: CHALLENGE_FRESH,
  });

export const accountQuery = () =>
  queryOptions({ queryKey: ["account"], queryFn: () => ask(client.GET("/v1/account")) });

/** The instance as the signed-in person sees it; a 401 means nobody is signed in. */
export const instanceQuery = () =>
  queryOptions({
    queryKey: ["instance"],
    queryFn: () => ask(client.GET("/v1/instance")),
    refetchInterval: LIVE,
  });

/** Inboxes to choose from or to name, up to the most one answer holds. */
export const inboxesQuery = (q = "") =>
  queryOptions({
    queryKey: ["inboxes", "choices", q],
    queryFn: () =>
      ask(client.GET("/v1/inboxes", { params: { query: { ...(q ? { q } : {}), limit: 500 } } })),
    placeholderData: keepPreviousData,
  });

export const inboxQuery = (inbox: string) =>
  queryOptions({
    queryKey: ["inboxes", "one", inbox],
    queryFn: () => ask(client.GET("/v1/inboxes/{inbox}", { params: { path: { inbox } } })),
    refetchInterval: LIVE,
  });

export interface MailFilter {
  inbox?: string;
  q?: string;
  status?: MessageStatus;
}

const pages = <P extends { next_cursor?: string }>(
  queryKey: unknown[],
  fetch: (cursor: string | undefined, queryClient: QueryClient) => Promise<P>,
) =>
  infiniteQueryOptions({
    queryKey,
    queryFn: ({ pageParam, client: queryClient }) => fetch(pageParam, queryClient),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor,
    placeholderData: keepPreviousData,
    refetchInterval: LIVE,
  });

export const inboxPagesQuery = (q: string) =>
  pages(["inboxes", "pages", q], (cursor) =>
    ask(
      client.GET("/v1/inboxes", {
        params: { query: { ...(q ? { q } : {}), cursor, limit: PAGE_SIZE } },
      }),
    ),
  );

/** The HTML of a message, whose label can change while it waits. */
export const pageQuery = ({ id, status }: Message) =>
  queryOptions({
    queryKey: ["pages", id, status],
    queryFn: () =>
      ask(client.GET("/v1/messages/{id}/html", { params: { path: { id } }, parseAs: "text" })),
    staleTime: Number.POSITIVE_INFINITY,
  });

/** A thread from its end: each next page holds the messages before. The pages of its formatted messages come with it, so that none changes its look on the screen. */
export const threadQuery = (id: string) =>
  pages(["threads", "one", id], async (cursor, queryClient) => {
    const thread = await ask(
      client.GET("/v1/threads/{id}", { params: { path: { id }, query: { cursor } } }),
    );
    await Promise.all(
      thread.data.filter((m) => m.formatted).map((m) => queryClient.prefetchQuery(pageQuery(m))),
    );
    return thread;
  });

/** What happened to a message and why, oldest first. */
export const historyQuery = (id: string) =>
  queryOptions({
    queryKey: ["messages", "history", id],
    queryFn: () => ask(client.GET("/v1/messages/{id}/history", { params: { path: { id } } })),
    refetchInterval: LIVE,
  });

export const threadsQuery = (filter: MailFilter) =>
  pages(["threads", filter], (cursor) =>
    ask(client.GET("/v1/threads", { params: { query: { ...filter, cursor, limit: PAGE_SIZE } } })),
  );

export const messagesQuery = (filter: MailFilter) =>
  pages(["messages", filter], (cursor) =>
    ask(client.GET("/v1/messages", { params: { query: { ...filter, cursor, limit: PAGE_SIZE } } })),
  );

/** The activity, and with q only the entries the instance finds for it. */
export const activityQuery = (q: string) =>
  pages(["activity", { q }], (cursor) =>
    ask(
      client.GET("/v1/activity", {
        params: { query: { ...(q ? { q } : {}), cursor, limit: PAGE_SIZE } },
      }),
    ),
  );

/** Whether a person approved a message lately, among the most entries one answer holds: the last of the first steps. */
export const approvedQuery = () =>
  queryOptions({
    queryKey: ["activity", "approved"],
    queryFn: async () => {
      const log = await ask(client.GET("/v1/activity", { params: { query: { limit: 500 } } }));
      return log.data.some((entry) => entry.action === "message.approved");
    },
  });

/** How long a test message may take to come back before the console says so. */
export const TEST_PATIENCE = 180_000;

/** How mail leaves the instance; asked for often while a test message is on its way. */
export const sendingQuery = () =>
  queryOptions({
    queryKey: ["sending"],
    queryFn: () => ask(client.GET("/v1/sending")),
    refetchInterval: ({ state }) => {
      const test = state.data?.test;
      const away = test?.returns && !test.arrived_at;
      return away && Date.now() - Date.parse(test.sent_at) < TEST_PATIENCE ? 2000 : LIVE;
    },
  });

/** What came back lately, and what no longer sends without a person. */
export const healthQuery = () =>
  queryOptions({
    queryKey: ["sending", "health"],
    queryFn: () => ask(client.GET("/v1/sending/health")),
    refetchInterval: LIVE,
  });

/** The addresses that get no mail. */
export const suppressionsQuery = (q: string) =>
  pages(["suppressions", q], (cursor) =>
    ask(
      client.GET("/v1/suppressions", {
        params: { query: { ...(q ? { q } : {}), cursor, limit: PAGE_SIZE } },
      }),
    ),
  );

export const domainsQuery = () =>
  queryOptions({ queryKey: ["domains"], queryFn: () => ask(client.GET("/v1/domains")) });

export const keysQuery = () =>
  queryOptions({ queryKey: ["keys"], queryFn: () => ask(client.GET("/v1/keys")) });

export const agentsQuery = () =>
  queryOptions({
    queryKey: ["agents"],
    queryFn: () => ask(client.GET("/v1/agents")),
    refetchInterval: LIVE,
  });

/** Who logs in, and who was invited. */
export const peopleQuery = () =>
  queryOptions({
    queryKey: ["people"],
    queryFn: () => ask(client.GET("/v1/people")),
    refetchInterval: LIVE,
  });

export const invitationsQuery = () =>
  queryOptions({
    queryKey: ["invitations"],
    queryFn: () => ask(client.GET("/v1/invitations")),
    refetchInterval: LIVE,
  });

/** The program that is asked about received mail, with an empty URL for none. */
export const screeningQuery = () =>
  queryOptions({
    queryKey: ["screening"],
    queryFn: () => ask(client.GET("/v1/screening")),
    refetchInterval: LIVE,
  });

export const webhooksQuery = () =>
  queryOptions({
    queryKey: ["webhooks"],
    queryFn: () => ask(client.GET("/v1/webhooks")),
    refetchInterval: LIVE,
  });
