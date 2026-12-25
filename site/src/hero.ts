import { Desk } from "./desk.ts";
import { all, find, replay } from "./find.ts";
import { ink } from "./ink.ts";
import { letters } from "./letters.ts";
import { clear, corner, paper, stamp } from "./paper.ts";

const names = new Intl.ListFormat("en");
const still = matchMedia("(prefers-reduced-motion: reduce)");

/** The queue of the first screen: letters wait there until the visitor sends or rejects them. */
export function hero(): void {
  const waiting = letters.map((_, index) => index);
  const sent: number[] = [];
  const rejected: number[] = [];
  const pages: HTMLCanvasElement[] = [];
  const pad: { ink?: HTMLCanvasElement } = {};
  const fallen = find(".fallen");
  let desk: Desk | undefined;
  let said = "";

  const slip = find(".slip");
  const sends = all<HTMLButtonElement>("[data-send]");
  const reject = find<HTMLButtonElement>("[data-reject]");
  const restores = all<HTMLButtonElement>("[data-restore]");

  /** Puts the letter that waits on the page itself, for a browser without WebGL. */
  const lay = () => {
    if (desk || !pages.length) return;
    document.querySelector(".spot > canvas")?.remove();
    const page = pages[waiting[0] ?? -1];
    if (page) find(".spot").prepend(page);
  };

  const show = () => {
    const letter = letters[waiting[0] ?? -1];
    const left = waiting.length;
    find("[data-state]").textContent = letter ? "Waiting for you" : "Nothing waits for you";
    find("[data-count]").textContent = left ? `${left} of ${letters.length}` : "";
    find("[data-who]").textContent =
      said || (letter ? `${letter.by}, to ${letter.name}` : "Your desk is clear.");
    find("[data-why]").textContent = said
      ? ""
      : (letter?.reason ?? "The next letter an agent writes waits here.");
    find("[data-letter]").textContent = letter ? `${letter.subject}. ${letter.text}` : "";
    slip.classList.toggle("idle", !letter);
    replay(slip, "change");
    for (const button of sends) button.disabled = !letter;
    reject.hidden = !letter;
    for (const button of restores) button.hidden = Boolean(letter);
    for (const button of all(".key[data-send]")) button.hidden = !letter;

    const count = find(".count");
    find("span", count).textContent = left === 1 ? "1 letter waits" : `${left} letters wait`;
    count.dataset.waiting = String(left);

    const to = names.format(sent.map((index) => letters[index]?.name ?? ""));
    find("[data-left]").textContent = sent.length
      ? `You sent ${sent.length === 1 ? "one letter" : `${sent.length} letters`}, to ${to}. ${left ? "The others still wait." : ""}`
      : "No letter has left this page yet. None does until you press Send.";
    lay();
    const done = names.format(
      [
        sent.length && `sent ${sent.length}`,
        rejected.length && `rejected ${rejected.length}`,
      ].filter((part) => part !== 0),
    );
    find("[data-end-note]").textContent =
      sent.length || rejected.length
        ? `You ${done}, and ${left ? `${left} still ${left > 1 ? "wait" : "waits"}` : "none waits"}.`
        : "Every letter on this page still waits.";
  };

  const fall = (index: number) => {
    const page = pages[index];
    if (!page || !pad.ink) return;
    stamp(page, pad.ink);
    page.style.setProperty("--n", String(sent.length - 1));
    fallen.append(page);
  };

  /** Gives the keyboard the button that took the place of the one pressed. */
  const focus = (pressed: Element, next: string) => {
    const near = pressed.closest<HTMLElement>(".end") ?? find(".slip");
    find(next, near).focus({ preventScroll: true });
  };

  const decide = (pressed: Element, pile: number[], word: "sent" | "rejected") => {
    const index = waiting.shift();
    const letter = letters[index ?? -1];
    if (index === undefined || !letter) return;
    pile.push(index);
    if (word === "sent") desk?.send();
    else desk?.reject();
    said = letter.trap?.[word] ?? "";
    if (word === "sent") fall(index);
    show();
    find("[data-said]").textContent =
      said ||
      `${word === "sent" ? "Sent to" : "Rejected the letter to"} ${letter.name}. ${waiting.length} wait.`;
    if (said) {
      const shown = said;
      setTimeout(() => {
        if (said !== shown) return;
        said = "";
        show();
      }, 4200);
    }
    if (!waiting.length) focus(pressed, "[data-restore]");
  };

  for (const button of sends) {
    button.addEventListener("click", () => {
      for (const other of sends) other.classList.add("pressed");
      setTimeout(() => {
        for (const other of sends) other.classList.remove("pressed");
      }, 160);
      decide(button, sent, "sent");
    });
  }
  reject.addEventListener("click", () => decide(reject, rejected, "rejected"));
  for (const button of restores) {
    button.addEventListener("click", () => {
      waiting.push(...letters.keys());
      sent.length = 0;
      rejected.length = 0;
      said = "";
      desk?.restore();
      fallen.replaceChildren();
      pages.forEach(clear);
      show();
      focus(button, "[data-send]");
    });
  }
  show();
  slip.classList.remove("change");
  void draw(pages, pad).then((made) => {
    desk = made;
    for (const index of sent) fall(index);
    lay();
    for (let gone = 0; gone < letters.length - waiting.length; gone++) made?.send();
  });
}

async function draw(
  pages: HTMLCanvasElement[],
  pad: { ink?: HTMLCanvasElement },
): Promise<Desk | undefined> {
  const canvas = find<HTMLCanvasElement>(".desk");
  const room = find(".hero");
  const spot = find(".spot");
  const page = find(".page");
  // A font that does not arrive leaves the letters in another one, not the desk without letters.
  const fonts = Promise.allSettled([
    document.fonts.load('400 36px "Newsreader Variable"', "aé"),
    document.fonts.load('400 36px "Newsreader Variable"', "ń"),
    document.fonts.load('560 36px "Geist Variable"', "aé"),
  ]);
  const [stamps] = await Promise.all([ink(), fonts]);
  pad.ink = stamps;
  pages.push(...letters.map(paper));
  let desk: Desk;
  try {
    desk = new Desk(canvas, pages, { ink: stamps, ...corner });
  } catch {
    room.classList.add("flat");
    return undefined;
  }

  const slot = () => {
    const floor = canvas.getBoundingClientRect().bottom;
    desk.slot = Math.max(0, floor - page.getBoundingClientRect().top);
  };
  const place = () => {
    const box = canvas.getBoundingClientRect();
    const at = spot.getBoundingClientRect();
    slot();
    desk.place({
      x: at.left + at.width / 2 - box.left,
      y: box.bottom - (at.top + at.height / 2),
      height: at.height,
    });
  };
  const move = () => {
    desk.still = still.matches;
    if (still.matches) desk.stop();
    else if (seen) desk.start();
    desk.draw();
  };
  let seen = true;
  new ResizeObserver(place).observe(room);
  new IntersectionObserver(([entry]) => {
    seen = entry?.isIntersecting ?? true;
    if (seen) move();
    else desk.stop();
  }).observe(page.previousElementSibling === room ? canvas : room);
  addEventListener("scroll", slot, { passive: true });
  addEventListener("pointermove", (event) => {
    if (event.pointerType !== "mouse") return;
    desk.point((event.clientX / innerWidth) * 2 - 1, (event.clientY / innerHeight) * 2 - 1);
  });
  still.addEventListener("change", move);
  place();
  move();
  document.documentElement.classList.add("lit");
  return desk;
}
