import type {
  CodeWaited,
  CreatedWebhook,
  HistoryEvent,
  Inbox,
  Me,
  Message,
  NewInbox,
  NewMessage,
  NewWebhook,
  Problem,
  Summary,
  Thread,
  Waited,
  Webhook,
  WebhookChanges,
  WholeThread,
} from "./types.ts";

export interface ClientOptions {
  /** The address of the instance, such as https://inbox.example.com. Without it, INBOX_URL. */
  url?: string;
  /** An API key from the console. Without it, INBOX_API_KEY. */
  key?: string;
  /** How many times a request is tried again after a failure that may pass: 2 unless you say otherwise. */
  retries?: number;
  /** Stands in for the fetch of the platform. */
  fetch?: typeof fetch;
}

/** Which messages to wait for. Each of from, to and subject is a part of the value. */
export interface WaitFilter {
  from?: string;
  to?: string;
  subject?: string;
  /** The cursor of the last wait, or the id of a message: only what came later counts. */
  after?: string;
  /** Counts what came from this time on. Without after and since, the last five minutes count too. */
  since?: Date | string | undefined;
}

/** Which messages or threads to list, newest first. */
export interface ListFilter {
  /** The address or the id of an inbox. */
  inbox?: string;
  status?: Message["status"];
  /** Words that the subject, the names, the addresses or the text start with. */
  q?: string;
}

interface Call {
  query?: Record<string, string | number | undefined>;
  body?: unknown;
  headers?: Record<string, string>;
  /** How long the server may hold the answer, in seconds. */
  held?: number;
  signal?: AbortSignal | undefined;
  /** Whether doing it twice does it once. */
  repeatable?: boolean;
  /** Goes on for as long as it takes when the instance is away. */
  patient?: boolean;
}

const PATIENCE = 30;
const PASSING = new Set([429, 502, 503, 504]);

/** What the instance refused, and what to do about it. */
export class InboxError extends Error {
  override name = "InboxError";
  /** The HTTP status. */
  readonly status: number;
  /** A stable name for a program to act on, such as not_found. */
  readonly code: Problem["code"] | "unknown";
  /** The fields that are wrong, if any. */
  readonly errors: NonNullable<Problem["errors"]>;
  /** The seconds to wait before another try, when waiting helps. */
  readonly retryAfter: number | undefined;

  constructor(status: number, problem: Partial<Problem>, retryAfter?: number) {
    super(problem.detail ?? `the instance answered ${status}`);
    this.status = status;
    this.code = problem.code ?? "unknown";
    this.errors = problem.errors ?? [];
    this.retryAfter = retryAfter;
  }
}

/** Uses the REST API of an inbox instance with an API key. */
export class Client {
  readonly #url: string;
  readonly #key: string;
  readonly #retries: number;
  readonly #fetch: typeof fetch;

  constructor(options: ClientOptions = {}) {
    const env = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env ?? {};
    const url = options.url ?? env.INBOX_URL;
    const key = options.key ?? env.INBOX_API_KEY;
    if (!url) throw new TypeError("pass url, the address of the instance, or set INBOX_URL");
    if (!key) throw new TypeError("pass key, an API key from the console, or set INBOX_API_KEY");
    this.#url = url.replace(/\/+$/, "");
    this.#key = key;
    this.#retries = options.retries ?? 2;
    this.#fetch = options.fetch ?? ((...call) => fetch(...call));
  }

  /** What the key may do, its limits and what is left of them today. */
  me(): Promise<Me> {
    return this.#json("GET", "/v1/me");
  }

  /** The inboxes the key sees, by address. */
  inboxes(filter: { q?: string } = {}): AsyncGenerator<Inbox> {
    return this.#pages<Inbox>("/v1/inboxes", filter);
  }

  inbox(address: string): Promise<Inbox> {
    return this.#json("GET", `/v1/inboxes/${encodeURIComponent(address)}`);
  }

  /** Creates an inbox, with a random address when none is given. Needs manage access. */
  createInbox(inbox: NewInbox = {}): Promise<Inbox> {
    return this.#json("POST", "/v1/inboxes", { body: inbox });
  }

  /** Deletes an inbox and all its mail for good. Needs manage access. */
  async deleteInbox(address: string): Promise<void> {
    await this.#ask("DELETE", `/v1/inboxes/${encodeURIComponent(address)}`);
  }

  /**
   * Waits for one message, up to timeout seconds: 60, or at most 300. The answer has timed_out, the message
   * when one came, and a cursor for the after of the next wait.
   */
  wait(
    inbox: string,
    filter: WaitFilter = {},
    options: { timeout?: number; signal?: AbortSignal } = {},
  ): Promise<Waited> {
    return this.#wait(inbox, filter, options);
  }

  /**
   * Waits for the one-time code or the link that a service sends, from its domain, up to timeout seconds: 60,
   * or at most 300. It answers only with what a verified sender of that domain sent, and with no word around
   * it. With timed_out, detail says what came instead.
   */
  waitForCode(
    inbox: string,
    from: string,
    options: { after?: string; timeout?: number; signal?: AbortSignal } = {},
  ): Promise<CodeWaited> {
    const { after, timeout = 60, signal } = options;
    return this.#json("POST", `/v1/inboxes/${encodeURIComponent(inbox)}/wait-for-code`, {
      body: { from, after, timeout },
      held: timeout,
      repeatable: true,
      signal,
    });
  }

  /**
   * Goes through the messages that arrive, one after the other, and misses none. Once it has reached the
   * instance, it goes on while the instance is away. It ends with the signal. To go on after a restart of
   * your program, pass the id of the last message as after.
   */
  async *watch(
    inbox: string,
    filter: WaitFilter = {},
    options: { signal?: AbortSignal } = {},
  ): AsyncGenerator<Message> {
    let next = filter;
    let patient = false;
    while (!options.signal?.aborted) {
      let answer: Waited;
      try {
        answer = await this.#wait(inbox, next, { ...options, patient });
      } catch (error) {
        if (options.signal?.aborted) return;
        throw error;
      }
      patient = true;
      next = { ...filter, since: undefined, after: answer.cursor };
      if (answer.message) yield answer.message;
    }
  }

  #wait(
    inbox: string,
    filter: WaitFilter,
    options: { timeout?: number; signal?: AbortSignal; patient?: boolean },
  ): Promise<Waited> {
    const { timeout = 60, ...call } = options;
    const since = filter.since instanceof Date ? filter.since.toISOString() : filter.since;
    return this.#json("GET", `/v1/inboxes/${encodeURIComponent(inbox)}/wait`, {
      ...call,
      query: { ...filter, since, timeout },
      held: timeout,
    });
  }

  /** Lists messages, newest first, without their text. */
  messages(filter: ListFilter & { thread?: string } = {}): AsyncGenerator<Summary> {
    return this.#pages<Summary>("/v1/messages", { ...filter });
  }

  /** Reads a message. With wait, it answers once the message waits for nobody, or after that many seconds. */
  message(id: string, options: { wait?: number; signal?: AbortSignal } = {}): Promise<Message> {
    const { wait = 0, ...call } = options;
    return this.#json("GET", `/v1/messages/${encodeURIComponent(id)}`, {
      ...call,
      query: { wait: wait || undefined },
      held: wait,
    });
  }

  /** Lists what happened to a message and why, oldest first. */
  async history(id: string): Promise<HistoryEvent[]> {
    return (await this.#json<{ data: HistoryEvent[] }>("GET", `/v1/messages/${encodeURIComponent(id)}/history`)).data;
  }

  /** Downloads a file of a message, by its index in attachments. */
  async attachment(id: string, index: number): Promise<Uint8Array<ArrayBuffer>> {
    const response = await this.#ask("GET", `/v1/messages/${encodeURIComponent(id)}/attachments/${index}`, {
      held: 300,
    });
    return new Uint8Array(await response.arrayBuffer());
  }

  /** Deletes a message for good. Needs manage access. */
  async deleteMessage(id: string): Promise<void> {
    await this.#ask("DELETE", `/v1/messages/${encodeURIComponent(id)}`);
  }

  /** Lists conversations, the one with the newest message first. */
  threads(filter: ListFilter = {}): AsyncGenerator<Thread> {
    return this.#pages<Thread>("/v1/threads", { ...filter });
  }

  /** Reads the last 50 messages of a conversation, oldest first. next_cursor leads to the ones before. */
  thread(id: string, options: { cursor?: string } = {}): Promise<WholeThread> {
    return this.#json("GET", `/v1/threads/${encodeURIComponent(id)}`, { query: options });
  }

  /**
   * Sends a message, or answers one with in_reply_to. The status of the answer says whether it went out or
   * waits for a person, at url. A try after a lost answer sends nothing twice; to cover a restart of your
   * program too, pass an idempotencyKey of your own.
   */
  send(message: NewMessage, options: { idempotencyKey?: string } = {}): Promise<Message> {
    return this.#json("POST", "/v1/messages", {
      body: message,
      headers: { "Idempotency-Key": options.idempotencyKey ?? crypto.randomUUID() },
      repeatable: true,
      held: 60,
    });
  }

  async webhooks(): Promise<Webhook[]> {
    return (await this.#json<{ data: Webhook[] }>("GET", "/v1/webhooks")).data;
  }

  /** Creates a webhook. Its secret is shown this once. Needs manage access to every inbox. */
  createWebhook(webhook: NewWebhook): Promise<CreatedWebhook> {
    return this.#json("POST", "/v1/webhooks", { body: webhook });
  }

  updateWebhook(id: string, changes: WebhookChanges): Promise<Webhook> {
    return this.#json("PATCH", `/v1/webhooks/${encodeURIComponent(id)}`, {
      body: changes,
      repeatable: true,
    });
  }

  /** Sends a test event, webhook.test, and what still waits for the webhook. */
  async testWebhook(id: string): Promise<void> {
    await this.#ask("POST", `/v1/webhooks/${encodeURIComponent(id)}/test`);
  }

  async deleteWebhook(id: string): Promise<void> {
    await this.#ask("DELETE", `/v1/webhooks/${encodeURIComponent(id)}`);
  }

  async *#pages<T>(path: string, query: Record<string, string | undefined>): AsyncGenerator<T> {
    let cursor: string | undefined;
    do {
      const page: { data: T[]; next_cursor?: string } = await this.#json("GET", path, {
        query: { ...query, limit: 100, cursor },
      });
      yield* page.data;
      cursor = page.next_cursor;
    } while (cursor);
  }

  async #json<T>(method: string, path: string, call: Call = {}): Promise<T> {
    return (await (await this.#ask(method, path, call)).json()) as T;
  }

  async #ask(method: string, path: string, call: Call = {}): Promise<Response> {
    const url = new URL(this.#url + path);
    for (const [name, value] of Object.entries(call.query ?? {}))
      if (value !== undefined) url.searchParams.set(name, String(value));
    const headers = {
      ...call.headers,
      Authorization: `Bearer ${this.#key}`,
      ...(call.body ? { "Content-Type": "application/json" } : {}),
    };
    const repeatable = call.repeatable ?? method === "GET";
    for (let tries = 0; ; tries++) {
      const late = AbortSignal.timeout((PATIENCE + (call.held ?? 0)) * 1000);
      const again = call.patient || (repeatable && tries < this.#retries);
      let pause = Math.min(0.5 * 2 ** tries, PATIENCE);
      try {
        const response = await this.#fetch(url, {
          method,
          headers,
          redirect: "error",
          signal: call.signal ? AbortSignal.any([call.signal, late]) : late,
          ...(call.body ? { body: JSON.stringify(call.body) } : {}),
        });
        if (response.ok) return response;
        const after = Number(response.headers.get("Retry-After")) || undefined;
        const error = new InboxError(response.status, await problemOf(response), after);
        if (!again || !PASSING.has(response.status) || (after ?? 0) > PATIENCE) throw error;
        pause = after ?? pause;
      } catch (error) {
        if (error instanceof InboxError || !again || call.signal?.aborted) throw error;
      }
      await sleep(pause, call.signal);
    }
  }
}

async function problemOf(response: Response): Promise<Partial<Problem>> {
  try {
    return (await response.json()) as Problem;
  } catch {
    return {};
  }
}

function sleep(seconds: number, signal?: AbortSignal): Promise<void> {
  return new Promise((done, stop) => {
    const ended = () => {
      clearTimeout(timer);
      stop(signal?.reason);
    };
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", ended);
      done();
    }, seconds * 1000);
    signal?.addEventListener("abort", ended, { once: true });
  });
}
