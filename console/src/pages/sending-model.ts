import { SENDING } from "../paths.ts";

export type ServiceId =
  | "ses"
  | "cloudflare"
  | "resend"
  | "postmark"
  | "sendgrid"
  | "mailgun"
  | "brevo"
  | "smtp"
  | "direct";

export interface Service {
  id: ServiceId;
  label: string;
}

/** An email service with a known server: a person enters only what is theirs. */
export interface Preset extends Service {
  port: number;
  security: "starttls" | "tls";
  /** The server, by region for a service that has several. */
  host: (region: string) => string;
  regions?: { value: string; label: string }[];
  /** A user name every account shares, or "token" when the secret is also the user name. */
  username?: { fixed: string } | "token";
  usernameLabel?: string;
  secret: string;
  /** Where the credential is made. */
  create: { label: string; href: (region: string) => string };
  /** Where the service gives the DNS records of a domain that sends through it. */
  dns: string;
  /** What new accounts run into. */
  note?: string;
}

const SES_REGIONS: [string, string][] = [
  ["us-east-1", "N. Virginia"],
  ["us-east-2", "Ohio"],
  ["us-west-1", "N. California"],
  ["us-west-2", "Oregon"],
  ["ca-central-1", "Canada"],
  ["sa-east-1", "São Paulo"],
  ["eu-west-1", "Ireland"],
  ["eu-west-2", "London"],
  ["eu-west-3", "Paris"],
  ["eu-central-1", "Frankfurt"],
  ["eu-north-1", "Stockholm"],
  ["eu-south-1", "Milan"],
  ["af-south-1", "Cape Town"],
  ["il-central-1", "Tel Aviv"],
  ["me-south-1", "Bahrain"],
  ["ap-south-1", "Mumbai"],
  ["ap-southeast-1", "Singapore"],
  ["ap-southeast-2", "Sydney"],
  ["ap-southeast-3", "Jakarta"],
  ["ap-northeast-1", "Tokyo"],
  ["ap-northeast-2", "Seoul"],
  ["ap-northeast-3", "Osaka"],
];

export const PRESETS: Preset[] = [
  {
    id: "ses",
    label: "Amazon SES",
    dns: "https://docs.aws.amazon.com/ses/latest/dg/creating-identities.html",
    port: 587,
    security: "starttls",
    host: (region) => `email-smtp.${region}.amazonaws.com`,
    regions: SES_REGIONS.map(([value, name]) => ({ value, label: `${name}, ${value}` })),
    usernameLabel: "SMTP user name",
    secret: "SMTP password",
    create: {
      label: "Create SMTP credentials",
      href: (region) => `https://${region}.console.aws.amazon.com/ses/home?region=${region}#/smtp`,
    },
    note: "A new SES account writes only to verified addresses until AWS grants production access.",
  },
  {
    id: "cloudflare",
    label: "Cloudflare Email Service",
    dns: "https://developers.cloudflare.com/email-service/configuration/domains/",
    port: 465,
    security: "tls",
    host: () => "smtp.mx.cloudflare.net",
    username: { fixed: "api_token" },
    secret: "API token",
    create: {
      label: "Create an API token with Email Sending: Edit",
      href: () => "https://dash.cloudflare.com/profile/api-tokens",
    },
    note: "The Workers Free plan writes only to verified addresses.",
  },
  {
    id: "resend",
    label: "Resend",
    dns: "https://resend.com/docs/dashboard/domains/introduction",
    port: 587,
    security: "starttls",
    host: () => "smtp.resend.com",
    username: { fixed: "resend" },
    secret: "API key",
    create: { label: "Create an API key", href: () => "https://resend.com/api-keys" },
  },
  {
    id: "postmark",
    label: "Postmark",
    dns: "https://postmarkapp.com/support/article/how-do-i-verify-a-domain",
    port: 587,
    security: "starttls",
    host: () => "smtp.postmarkapp.com",
    username: "token",
    secret: "Server API token",
    create: { label: "Find the token of a server", href: () => "https://account.postmarkapp.com" },
  },
  {
    id: "sendgrid",
    label: "SendGrid",
    dns: "https://www.twilio.com/docs/sendgrid/ui/account-and-settings/how-to-set-up-domain-authentication",
    port: 587,
    security: "starttls",
    host: () => "smtp.sendgrid.net",
    username: { fixed: "apikey" },
    secret: "API key",
    create: {
      label: "Create an API key",
      href: () => "https://app.sendgrid.com/settings/api_keys",
    },
  },
  {
    id: "mailgun",
    label: "Mailgun",
    dns: "https://documentation.mailgun.com/docs/mailgun/user-manual/domains/domains-verify",
    port: 587,
    security: "starttls",
    host: (region) => (region === "eu" ? "smtp.eu.mailgun.org" : "smtp.mailgun.org"),
    regions: [
      { value: "us", label: "United States" },
      { value: "eu", label: "European Union" },
    ],
    usernameLabel: "SMTP login",
    secret: "SMTP password",
    create: { label: "Find the login of a domain", href: () => "https://app.mailgun.com" },
  },
  {
    id: "brevo",
    label: "Brevo",
    dns: "https://developers.brevo.com/docs/domain-authentication-and-verification",
    port: 587,
    security: "starttls",
    host: () => "smtp-relay.brevo.com",
    usernameLabel: "SMTP login",
    secret: "SMTP key",
    create: {
      label: "Create an SMTP key",
      href: () => "https://app.brevo.com/settings/keys/smtp",
    },
  },
];

export const OWN: Service[] = [
  {
    id: "smtp",
    label: "Another SMTP server",
  },
  {
    id: "direct",
    label: "This server",
  },
];

export const serviceOf = (id: unknown): Service | undefined =>
  [...PRESETS, ...OWN].find((s) => s.id === id);

export const presetOf = (id: unknown): Preset | undefined => PRESETS.find((s) => s.id === id);

/** The region in the name of a server, to open the form as it was saved. */
export const regionOf = (preset: Preset, host: string | undefined) =>
  preset.regions?.find((r) => preset.host(r.value) === host)?.value ??
  preset.regions?.[0]?.value ??
  "";

/** Who sends the mail, in words: the service, or the server when nobody named one. */
export function senderOf(s: { mode: string; service?: string; host?: string }) {
  if (s.mode === "direct") return "This server";
  const named =
    presetOf(s.service) ??
    PRESETS.find((p) => (p.regions ?? [{ value: "" }]).some((r) => p.host(r.value) === s.host));
  return named?.label ?? s.host ?? "";
}

export const sendingPath = (service?: ServiceId | "choose") =>
  service ? `${SENDING}?service=${service}` : SENDING;
