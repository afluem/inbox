import createClient from "openapi-fetch";
import type { components, paths } from "./schema.d.ts";

type Schemas = components["schemas"];

export type Access = Schemas["NewKey"]["access"];
export type ActivityEntry = Schemas["ActivityEntry"];
export type ConnectedAgent = Schemas["ConnectedAgent"];
export type ConsentAnswer = Schemas["ConsentAnswer"];
export type CreatedKey = Schemas["CreatedKey"];
export type CreatedWebhook = Schemas["CreatedWebhook"];
export type DnsCheck = Schemas["Check"];
export type Domain = Schemas["Domain"];
export type HistoryEvent = Schemas["HistoryEvent"];
export type Inbox = Schemas["Inbox"];
export type InboxChanges = Schemas["InboxChanges"];
export type Instance = Schemas["Instance"];
export type Key = Schemas["Key"];
export type Message = Schemas["Message"];
export type NewSending = Schemas["NewSending"];
export type Sending = Schemas["Sending"];
export type SendingTest = Schemas["SendingTest"];
export type MessageStatus = Message["status"];
export type Summary = Schemas["Summary"];
export type Thread = Schemas["Thread"];
export type Webhook = Schemas["Webhook"];
export type WebhookEvent = NonNullable<Schemas["NewWebhook"]["events"]>[number];

/** An answer of the API that is not a success. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, detail: string) {
    super(detail);
    this.status = status;
    this.code = code;
  }
}

/** The API of the instance that serves the console, typed by its OpenAPI document. */
export const client = createClient<paths>({
  baseUrl: globalThis.location?.origin,
  fetch: (request) => globalThis.fetch(request),
});

interface Answer<T> {
  data?: T;
  error?: unknown;
  response: Response;
}

/** The body of a success; anything else throws an ApiError with what the instance said. */
export async function ask<T>(call: Promise<Answer<T>>): Promise<T> {
  const { data, error, response } = await call;
  if (response.ok) return data as T;
  const problem = (typeof error === "object" ? error : null) as Partial<Schemas["Problem"]> | null;
  throw new ApiError(
    response.status,
    problem?.code ?? "unknown",
    problem?.detail ?? `The instance answered ${response.status}.`,
  );
}

/** What to tell a person about a failed call. One that starts with an address or a host keeps it as it is. */
export function errorText(error: unknown): string {
  if (!(error instanceof ApiError)) return "The instance did not answer.";
  const text = error.message;
  const name = /^\S*[@._/:]\S/.test(text);
  return `${name ? text.charAt(0) : text.charAt(0).toUpperCase()}${text.slice(1)}${/[.!?]$/.test(text) ? "" : "."}`;
}

export const isSignedOut = (error: unknown) => error instanceof ApiError && error.status === 401;
