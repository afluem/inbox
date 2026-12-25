import { BOX, DRAWINGS } from "../console/src/kit/drawings.ts";
import { messages } from "./src/messages.ts";

export const html = (text: string) =>
  text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");

/** The icons that the console takes from Lucide (lucide.dev, ISC license). */
const ICONS: Record<string, string> = {
  warn: '<circle cx="12" cy="12" r="10"/><path d="M12 8v4M12 16h.01"/>',
  ok: '<circle cx="12" cy="12" r="10"/><path d="m16 9-5.5 5.5L8 12"/>',
  fail: '<circle cx="12" cy="12" r="10"/><path d="m15 9-6 6M9 9l6 6"/>',
  search: '<path d="m21 21-4.34-4.34"/><circle cx="11" cy="11" r="8"/>',
  up: '<path d="m18 15-6-6-6 6"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
};

/** An icon of the console: one of its status and controls, or the brush stroke of a page. */
export function icon(name: string): string {
  if (name in DRAWINGS) {
    const { d, dot } = DRAWINGS[name as keyof typeof DRAWINGS] as {
      d: string;
      dot?: readonly number[];
    };
    const point = dot ? `<circle cx="${dot[0]}" cy="${dot[1]}" r="${dot[2]}"/>` : "";
    return `<svg class="stroke" viewBox="${BOX}" aria-hidden="true"><path d="${d}"/>${point}</svg>`;
  }
  const drawing = ICONS[name];
  if (!drawing) throw new Error(`the console has no icon ${name}`);
  return `<svg class="icon ${name}" viewBox="0 0 24 24" aria-hidden="true">${drawing}</svg>`;
}

const initial = (name: string) => [...name.replace(/[^\p{L}\p{N}]/gu, "")][0]?.toUpperCase() ?? "?";

const paragraphs = (text: string) =>
  text
    .split("\n\n")
    .map((paragraph) => `<p dir="auto">${html(paragraph)}</p>`)
    .join("");

/** The list of Review, a row for each message that waits. */
export const rows = messages
  .map(
    (m, index) =>
      `<li data-row><button type="button"${index ? "" : ' aria-current="true"'}><b>To ${m.to.address}</b><time>${m.at}</time><span dir="auto">${html(m.subject)}</span><span dir="auto">${html(m.text.replaceAll(/\s+/g, " ").slice(0, 90))}</span><small>${m.from.address}</small></button></li>`,
  )
  .join("");

/** The conversations of those messages, of which one is open. */
export const mails = messages
  .map(
    (m, index) => `<article class="mail" data-mail${index ? " hidden" : ""}>
  <p class="title" dir="auto">${html(m.subject.replace(/^Re: /, ""))}</p>
  <div class="draft">
    <p class="band">${icon("warn")}${icon("ok")}<b data-state>Waits for approval</b><span>${html(m.reason)}</span></p>
    <div class="written">
      <div class="sender"><i class="avatar own" aria-hidden="true">${initial(m.from.name)}</i><div><p><b>${html(m.from.name)}</b> <span class="address">${m.from.address}</span></p><p>to ${m.to.address} <span>by ${m.by}</span></p></div><time>${m.at}</time></div>
      <div class="text">${paragraphs(m.text)}</div>
    </div>
    <div class="actions"><button type="button" class="primary" data-send>Approve and send</button><button type="button" class="secondary" data-reject>Reject</button></div>
  </div>
</article>`,
  )
  .join("");

export const waiting = String(messages.length);
