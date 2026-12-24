import { ApiError, type PasskeyChallenge, type PasskeyOptions, type PasskeyProof } from "./api.ts";

/** How long a challenge is used before another is asked for: a minute less than it lasts. */
export const CHALLENGE_FRESH = 4 * 60_000;

/** The browser speaks bytes, and the API their base64url. */
const pack = (bytes: ArrayBuffer | null) =>
  btoa(String.fromCharCode(...new Uint8Array(bytes ?? new ArrayBuffer(0))))
    .replaceAll("+", "-")
    .replaceAll("/", "_")
    .replaceAll("=", "");

const unpack = (text: string) =>
  Uint8Array.from(atob(text.replaceAll("-", "+").replaceAll("_", "/")), (c) => c.charCodeAt(0));

/** Whether this browser has passkeys on this page: over https, or on localhost. */
export const hasPasskeys = () => typeof window.PublicKeyCredential === "function";

const refused = (detail: string) => new ApiError(0, "passkey_failed", detail);

const named = (error: unknown) => (error as DOMException | undefined)?.name;

/** Makes a passkey on this device, or on one the person chooses. */
export async function makePasskey(options: PasskeyOptions, email: string) {
  const made = await navigator.credentials
    .create({
      publicKey: {
        challenge: unpack(options.challenge),
        rp: { id: options.host, name: options.host },
        user: {
          id: new TextEncoder().encode(options.user_id),
          name: email,
          displayName: email,
        },
        pubKeyCredParams: options.algorithms.map((alg) => ({ type: "public-key", alg })),
        excludeCredentials: options.exclude.map((id) => ({ type: "public-key", id: unpack(id) })),
        authenticatorSelection: { residentKey: "required", userVerification: "required" },
      },
    })
    .catch((error: unknown) => {
      if (named(error) === "InvalidStateError")
        throw refused("This device has a passkey of yours already.");
      if (named(error) === "SecurityError") throw elsewhere(options.host);
      throw refused("The browser made no passkey.");
    });
  const { rawId, response } = made as PublicKeyCredential;
  const { clientDataJSON, getAuthenticatorData, getPublicKey } =
    response as AuthenticatorAttestationResponse;
  return {
    credential: pack(rawId),
    client_data: pack(clientDataJSON),
    authenticator_data: pack(getAuthenticatorData.call(response)),
    public_key: pack(getPublicKey.call(response)),
  };
}

const elsewhere = (host: string) => refused(`Passkeys work only at ${host}.`);

/**
 * Asks for a passkey of this instance, and answers nothing when the person
 * closes the question. With a `signal` it does not ask: it offers the
 * passkeys where the browser fills in the email address, until it is aborted.
 */
export async function askPasskey(
  { challenge, host }: PasskeyChallenge,
  signal?: AbortSignal,
): Promise<PasskeyProof | undefined> {
  if (!challenge) return undefined;
  if (signal && !(await PublicKeyCredential.isConditionalMediationAvailable?.())) return undefined;
  const found = await navigator.credentials
    .get({
      publicKey: { challenge: unpack(challenge), rpId: host, userVerification: "required" },
      ...(signal ? { mediation: "conditional", signal } : {}),
    })
    .catch((error: unknown) => {
      if (!signal && named(error) === "SecurityError") throw elsewhere(host ?? "");
      return null;
    });
  if (!found) return undefined;
  const { rawId, response } = found as PublicKeyCredential;
  const { clientDataJSON, authenticatorData, signature, userHandle } =
    response as AuthenticatorAssertionResponse;
  return {
    credential: pack(rawId),
    client_data: pack(clientDataJSON),
    authenticator_data: pack(authenticatorData),
    signature: pack(signature),
    user: pack(userHandle),
  };
}

const BROWSERS: [RegExp, string][] = [
  [/Edg/, "Edge"],
  [/Firefox|FxiOS/, "Firefox"],
  [/Chrome|CriOS/, "Chrome"],
  [/Safari/, "Safari"],
];

const DEVICES: [RegExp, string][] = [
  [/iPhone/, "iPhone"],
  [/iPad/, "iPad"],
  [/Android/, "Android"],
  [/Mac/, "Mac"],
  [/Windows/, "Windows"],
  [/Linux/, "Linux"],
];

/** What to call a passkey made here, such as "Safari on iPhone". */
export function thisBrowser(agent = navigator.userAgent) {
  const of = (names: [RegExp, string][]) => names.find(([is]) => is.test(agent))?.[1];
  return [of(BROWSERS), of(DEVICES)].filter(Boolean).join(" on ") || "This device";
}
