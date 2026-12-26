import createClient from "openapi-fetch";
import type { components, paths } from "./schema.d.ts";

type Schemas = components["schemas"];

export type Access = Schemas["NewKey"]["access"];
export type Account = Schemas["Account"];
export type ActivityEntry = Schemas["ActivityEntry"];
export type ConnectedAgent = Schemas["ConnectedAgent"];
export type ConsentAnswer = Schemas["ConsentAnswer"];
export type CreatedKey = Schemas["CreatedKey"];
export type CreatedWebhook = Schemas["CreatedWebhook"];
export type DnsCheck = Schemas["Check"];
export type Domain = Schemas["Domain"];
export type DomainSigning = Schemas["Signing"];
export type Finding = Schemas["Finding"];
export type HistoryEvent = Schemas["HistoryEvent"];
export type Inbox = Schemas["Inbox"];
export type InboxChanges = Schemas["InboxChanges"];
export type Instance = Schemas["Instance"];
export type Invitation = Schemas["Invitation"];
export type CreatedInvitation = Schemas["CreatedInvitation"];
export type Key = Schemas["Key"];
export type Limits = Schemas["Limits"];
export type Message = Schemas["Message"];
export type NewMessage = Schemas["NewMessage"];
export type NewSending = Schemas["NewSending"];
export type Passkey = Schemas["Passkey"];
export type PasskeyChallenge = Schemas["PasskeyChallenge"];
export type PasskeyOptions = Schemas["PasskeyOptions"];
export type PasskeyProof = Schemas["PasskeyLogin"];
export type Person = Schemas["Person"];
export type Pause = Schemas["Pause"];
export type Recipient = Schemas["Recipient"];
export type Review = Schemas["Review"];
export type Role = Instance["role"];
export type ScreeningAnswer = Schemas["ScreeningAnswer"];
export type ScreeningHook = Schemas["ScreeningHook"];
export type Sending = Schemas["Sending"];
export type SendingTest = Schemas["SendingTest"];
export type SentFile = Schemas["SentFile"];
export type SentLink = Schemas["SentLink"];
export type Suppression = Schemas["Suppression"];
export type MessageStatus = Message["status"];
export type Summary = Schemas["Summary"];
export type Thread = Schemas["Thread"];
export type Usage = Schemas["Usage"];
export type Webhook = Schemas["Webhook"];
export type WebhookEvent = NonNullable<Schemas["NewWebhook"]["events"]>[number];

const ROLES: Role[] = ["reader", "approver", "admin"];

/** Whether a role is enough for what asks for another. */
export const reaches = (role: Role | undefined, needs: Role) =>
  role !== undefined && ROLES.indexOf(role) >= ROLES.indexOf(needs);

/** An answer of the API that is not a success. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  /** The field of the request it is about, when the instance names one. */
  readonly field?: string;
  /** What it says about that field. */
  readonly said?: string;

  constructor(status: number, code: string, detail: string, field?: string, said?: string) {
    super(detail);
    this.status = status;
    this.code = code;
    this.field = field;
    this.said = said;
  }
}

/** The field a refusal is about when its code says so and its detail starts with something else. */
const ABOUT: Record<string, string> = {
  address_taken: "address",
  domain_exists: "name",
  person_exists: "email",
};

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
  const detail = problem?.detail ?? `The instance answered ${response.status}.`;
  const listed = problem?.errors?.find((e) => e.location && e.message);
  const named = /^([a-z_]+): (.+)$/s.exec(detail);
  const code = problem?.code ?? "unknown";
  throw new ApiError(
    response.status,
    code,
    detail,
    listed?.location?.split(".").pop() ?? named?.[1] ?? ABOUT[code],
    listed?.message ?? named?.[2] ?? detail,
  );
}

/** A text as a sentence. One that starts with an address or a host keeps it as it is. */
function sentence(text: string): string {
  const name = /^\S*[@._/:]\S/.test(text);
  return `${name ? text.charAt(0) : text.charAt(0).toUpperCase()}${text.slice(1)}${/[.!?]$/.test(text) ? "" : "."}`;
}

/** What to tell a person about a failed call. */
export function errorText(error: unknown): string {
  if (!(error instanceof ApiError)) return "The instance did not answer.";
  if (error.code === "no_relay") return "Turn sending on first.";
  return sentence(error.message);
}

/** What a refusal says about one field of the request, for the `error` of its `Field`. */
export function fieldError(error: unknown, field: string): string | undefined {
  if (!(error instanceof ApiError) || error.field !== field || !error.said) return undefined;
  return sentence(error.said);
}

export const isSignedOut = (error: unknown) => error instanceof ApiError && error.status === 401;

/** Whether the instance does nothing for the person until they add a passkey. */
export const needsPasskey = (error: unknown) =>
  error instanceof ApiError && error.status === 403 && error.code === "add_passkey";
