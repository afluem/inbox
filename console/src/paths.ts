export const INBOXES = "/inboxes";
export const REVIEW = "/review";
export const DOMAINS = "/domains";
export const SENDING = "/sending";
export const AGENTS = "/agents";
export const KEYS = "/keys";
export const WEBHOOKS = "/webhooks";
export const ACTIVITY = "/activity";
export const SETTINGS = "/settings";
export const PEOPLE = "/people";
export const JOIN = "/join";
export const PASSWORD = "/password";
export const SETUP = "/setup";
export const LOGIN = "/login";
export const CONSENT = "/authorize";

/** What a person sees of an inbox; "rules" is the one that is not a list. */
export type View = "threads" | "approve" | "held" | "practice" | "rules";

/** What waits for a person, in every inbox. */
export type Queue = "approve" | "held";

/** The list a thread is read from: a view of its inbox, or a queue of Review. */
export interface Place {
  view: View;
  q: string;
  review?: Queue;
}

const queryOf = (query: Record<string, string | undefined>) => {
  const text = new URLSearchParams(
    Object.entries(query).flatMap(([k, v]) => (v ? [[k, v]] : [])),
  ).toString();
  return text ? `?${text}` : "";
};

const viewQuery = ({ view, q }: { view?: View; q?: string }) =>
  queryOf({ tab: view === "threads" ? undefined : view, q });

export const inboxPath = (address: string, view?: View, q?: string) =>
  `${INBOXES}/${encodeURIComponent(address)}${viewQuery({ view, q })}`;

/** A queue of Review. Without `chosen`, the address of "To approve" leaves the queue to what waits. */
export const reviewPath = (queue: Queue, q?: string, chosen = queue === "held") =>
  `${REVIEW}${queryOf({ tab: chosen ? queue : undefined, q })}`;

/** How many messages wait for the approval of the person who is logged in: the ones they approved, which wait for somebody else, do not count where the instance says so. */
export const toApprove = (waits: { waiting_approval: number; waiting_for_you?: number }) =>
  waits.waiting_for_you ?? waits.waiting_approval;

/** The queue Review opens: the one its address names, or else the one that has something waiting for the person. */
export const queueOf = (
  tab: unknown,
  waits: { waiting_approval: number; waiting_for_you?: number; held: number },
): Queue =>
  tab === "held" || (tab !== "approve" && toApprove(waits) === 0 && waits.held > 0)
    ? "held"
    : "approve";

/** The page of the documentation that is about a page of the console, by the start of its path. */
const DOCS: [path: string, page: string][] = [
  [AGENTS, "agents.md"],
  [KEYS, "api.md#keys"],
  [WEBHOOKS, "api.md#webhooks"],
  [PEOPLE, "people.md"],
  [SETTINGS, "people.md#passkeys"],
  [DOMAINS, "mail.md#the-records-of-a-domain"],
  [SENDING, "mail.md#send"],
  [ACTIVITY, "security.md#what-the-server-enforces"],
  [REVIEW, "mail.md#what-a-person-looks-at-first"],
];

/** Where the documentation says more about the page at a path, under the address the instance gives for the version that runs. */
export const docsPath = (docs: string, path: string) =>
  `${docs}/${DOCS.find(([start]) => path === start || path.startsWith(`${start}/`))?.[1] ?? "mail.md"}`;

export const domainPath = (name: string) => `${DOMAINS}/${encodeURIComponent(name)}`;

/** A thread, opened at one of its messages, beside the list it is read from. */
export const threadPath = (id: string, message?: string, place?: Partial<Place>) =>
  `/threads/${id}${place?.review ? queryOf({ review: place.review, q: place.q }) : viewQuery(place ?? {})}${message ? `#${message}` : ""}`;

const viewOf = (tab: unknown): View =>
  tab === "approve" || tab === "held" || tab === "practice" || tab === "rules" ? tab : "threads";

/** Reads a place from the query of a URL. */
export function placeOf(search: Record<string, unknown>): Place {
  const review =
    search.review === "approve" || search.review === "held" ? search.review : undefined;
  return {
    view: review ?? viewOf(search.tab),
    q: search.q === undefined ? "" : String(search.q),
    review,
  };
}

/** How a person goes to a page: whether it takes the place of the one before in the history, and whether what scrolls stays where it is. */
export interface Going {
  replace?: boolean;
  keep?: boolean;
}

/**
 * Splits an href into the parts TanStack Router takes.
 * A link to the page on screen, such as a tab, keeps the scroll.
 */
export function splitHref(href: string, { replace, keep }: Going = {}) {
  const url = new URL(href, "http://console.local");
  return {
    to: url.pathname,
    search: Object.fromEntries(url.searchParams),
    hash: url.hash.replace(/^#/, ""),
    resetScroll: !keep && url.pathname !== globalThis.location?.pathname,
    ...(replace ? { replace } : {}),
  };
}

const RETURN_KEY = "inbox.return";

/** Keeps the consent page to come back to after Log in, for this tab only. */
export function rememberReturn(href: string, storage: Storage = sessionStorage) {
  if (href.startsWith(`${CONSENT}?`)) storage.setItem(RETURN_KEY, href);
}

/** The consent page kept before Log in, once; anything else kept there is dropped. */
export function takeReturn(storage: Storage = sessionStorage): string | undefined {
  const href = storage.getItem(RETURN_KEY);
  storage.removeItem(RETURN_KEY);
  return href?.startsWith(`${CONSENT}?`) ? href : undefined;
}
