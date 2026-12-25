import type { HeldEvent, MessageEvent } from "./types.ts";

/** What an instance sends to a webhook. */
export type WebhookEvent =
  | (Omit<MessageEvent, "type"> & {
      type:
        | "message.received"
        | "message.waiting_approval"
        | "message.rejected"
        | "message.sent"
        | "message.failed"
        | "message.bounced";
    })
  | HeldEvent
  | { type: "webhook.test"; timestamp: string; data: Record<string, unknown> };

/** The request did not come from the instance, or came too late. Answer it with 400. */
export class WebhookError extends Error {
  override name = "WebhookError";
}

type Sent = Headers | Record<string, string | string[] | undefined>;

const TOLERANCE = 5 * 60;

/**
 * Answers the event of a webhook once its signature holds (Standard Webhooks). Body is the request as it
 * came: a body that was parsed and written again has another signature. An event can come more than once,
 * always with the same webhook-id.
 */
export async function verifyWebhook(secret: string, headers: Sent, body: string | Uint8Array): Promise<WebhookEvent> {
  const header = (name: string) => {
    const value = headers instanceof Headers ? headers.get(name) : headers[name];
    if (typeof value !== "string" || !value) throw new WebhookError(`the request has no ${name}`);
    return value;
  };
  const id = header("webhook-id");
  const sent = header("webhook-timestamp");
  const signatures = header("webhook-signature");
  if (!/^\d+$/.test(sent) || Math.abs(Date.now() / 1000 - Number(sent)) > TOLERANCE)
    throw new WebhookError("the request was not signed in the last five minutes");

  const text = typeof body === "string" ? body : new TextDecoder().decode(body);
  const signed = new TextEncoder().encode(`${id}.${sent}.${text}`);
  const raw = bytes(secret.replace(/^whsec_/, ""));
  if (!raw || raw.length < 16) throw new TypeError("secret is not the secret of a webhook");
  const hmac = { name: "HMAC", hash: "SHA-256" };
  const key = await crypto.subtle.importKey("raw", raw, hmac, false, ["verify"]);
  for (const one of signatures.split(" ")) {
    const [version, signature] = one.split(",");
    const given = version === "v1" && signature ? bytes(signature) : undefined;
    if (given && (await crypto.subtle.verify("HMAC", key, given, signed))) return JSON.parse(text) as WebhookEvent;
  }
  throw new WebhookError("no signature of the request holds");
}

function bytes(base64: string): Uint8Array<ArrayBuffer> | undefined {
  try {
    return Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
  } catch {
    return undefined;
  }
}
