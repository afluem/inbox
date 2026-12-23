export const INBOXES = "/inboxes";
export const REVIEW = "/review";
export const DOMAINS = "/domains";
export const SENDING = "/sending";
export const AGENTS = "/agents";
export const KEYS = "/keys";
export const WEBHOOKS = "/webhooks";
export const ACTIVITY = "/activity";
export const SETTINGS = "/settings";
export const SETUP = "/setup";
export const LOGIN = "/login";
export const CONSENT = "/authorize";

export const inboxPath = (address: string, tab?: "held" | "rules") =>
  `${INBOXES}/${encodeURIComponent(address)}${tab ? `?tab=${tab}` : ""}`;

export const domainPath = (name: string) => `${DOMAINS}/${encodeURIComponent(name)}`;

/** A thread, opened at one of its messages. From Review, a decision goes on to the next message. */
export const threadPath = (id: string, message?: string, review?: "approve" | "held") =>
  `/threads/${id}${review ? `?review=${review}` : ""}${message ? `#${message}` : ""}`;

/**
 * Splits an href from the design system into the parts TanStack Router takes.
 * A link to the page on screen, such as a tab, keeps the scroll.
 */
export function splitHref(href: string) {
  const url = new URL(href, "http://console.local");
  return {
    to: url.pathname,
    search: Object.fromEntries(url.searchParams),
    hash: url.hash.replace(/^#/, ""),
    resetScroll: url.pathname !== globalThis.location?.pathname,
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
