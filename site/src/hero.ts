import { all, find, replay } from "./find.ts";
import { messages } from "./messages.ts";

const names = new Intl.ListFormat("en");
const still = matchMedia("(prefers-reduced-motion: reduce)");

/** Milliseconds from the decision to the next message: after an approval the stamp lands and the brush draws. */
const APPROVE = 1050;
const REJECT = 140;

type Decision = "approved" | "rejected";

/** The console of the first screen: messages wait in it until the visitor approves or rejects them. */
export function hero(): void {
  const panes = find(".window");
  const mails = all("[data-mail]");
  const rows = all("[data-row]");
  const sends = all<HTMLButtonElement>("[data-send]");
  const restores = all<HTMLButtonElement>("[data-restore]");
  const outside = sends.filter((button) => !panes.contains(button));
  const stamp = find(".stamp", panes);
  const toast = find(".toast");
  const none = find(".clear");

  const decided = new Map<number, Decision>();
  let open = 0;
  /** What the last decision has left to do. */
  let rest: { timer: ReturnType<typeof setTimeout>; finish: () => void } | undefined;
  let fades: ReturnType<typeof setTimeout> | undefined;

  const waiting = () => [...messages.keys()].filter((index) => !decided.has(index));
  const those = (decision: Decision) =>
    [...decided].filter(([, made]) => made === decision).map(([index]) => messages[index]);

  const count = () => {
    const left = waiting().length;
    for (const number of all("[data-count]")) number.textContent = String(left);
    const sent = those("approved");
    const rejected = those("rejected").length;
    const bar = find(".count");
    find("b", bar).textContent = `${left} ${left === 1 ? "waits" : "wait"}`;
    bar.dataset.waiting = String(left);
    find("[data-left]").textContent = sent.length
      ? `You sent ${sent.length === 1 ? "one message" : `${sent.length} messages`}, to ${names.format(sent.map((m) => m?.to.name ?? ""))}. ${left ? "The others still wait." : ""}`
      : "Nothing has left this page yet. Nothing does until you press Send.";
    const done = [sent.length && `sent ${sent.length}`, rejected && `rejected ${rejected}`];
    find("[data-end-note]").textContent = decided.size
      ? `You ${names.format(done.filter((part) => typeof part === "string"))}, and ${left ? `${left} still ${left > 1 ? "wait" : "waits"}` : "none waits"}.`
      : "Every message on this page still waits.";
    for (const button of outside) button.disabled = !left;
    find(".end [data-send]").hidden = !left;
    find(".end [data-restore]").hidden = Boolean(left);
  };

  const show = (index: number) => {
    open = index;
    for (const [at, mail] of mails.entries()) mail.hidden = at !== index;
    for (const [at, row] of rows.entries()) {
      find("button", row).ariaCurrent = at === index ? "true" : null;
    }
    const mail = mails[index];
    const row = rows[index];
    none.hidden = Boolean(mail);
    panes.classList.toggle("empty", !mail);
    if (!mail || !row) return;
    find("[data-place]").textContent = `${waiting().indexOf(index) + 1} of ${waiting().length}`;
    find(".reading").scrollTop = 0;
    replay(mail, "arrive");
    const list = find(".rows");
    if (
      row.offsetTop + row.offsetHeight > list.scrollTop + list.clientHeight ||
      row.offsetTop < list.scrollTop
    ) {
      list.scrollTop = row.offsetTop;
    }
  };

  const say = (title: string, text: string) => {
    find("b", toast).textContent = title;
    find("p", toast).textContent = text;
    toast.classList.add("on");
    clearTimeout(fades);
    fades = setTimeout(() => toast.classList.remove("on"), text ? 6000 : 2600);
  };

  /** Ends what a decision began, at once when the visitor does not wait for it. */
  const settle = () => {
    if (!rest) return;
    clearTimeout(rest.timer);
    const { finish } = rest;
    rest = undefined;
    finish();
  };

  const decide = (decision: Decision, pressed: HTMLElement) => {
    settle();
    const index = open;
    const mail = mails[index];
    const row = rows[index];
    const message = messages[index];
    if (!mail || !row || !message || decided.has(index)) return;
    decided.set(index, decision);
    count();
    mail.classList.add(decision);
    if (decision === "approved") {
      find("[data-state]", mail).textContent = "Approved";
      find(".draft", mail).append(stamp);
      stamp.hidden = false;
    }
    const trap = message.trap?.[decision] ?? "";
    const left = waiting().length;
    find("[data-said]").textContent =
      `${decision === "approved" ? "Sent to" : "Rejected the message to"} ${message.to.name}. ${trap} ${left} ${left === 1 ? "waits" : "wait"}.`;
    const within = panes.contains(pressed);
    const finish = () => {
      stamp.hidden = true;
      row.classList.add("gone");
      const after = waiting();
      show(after.find((next) => next > index) ?? after[0] ?? -1);
      say(decision === "approved" ? "Approved the message" : "Rejected the message", trap);
      if (after.length && !within) return;
      const next = after.length
        ? find("[data-send]", mails[open])
        : find("[data-restore]", pressed.closest<HTMLElement>(".end") ?? panes);
      if (next?.offsetParent) next.focus({ preventScroll: true });
    };
    const wait = decision === "approved" && !still.matches ? APPROVE : REJECT;
    rest = { timer: setTimeout(settle, wait), finish };
  };

  for (const button of sends) {
    button.addEventListener("click", () => decide("approved", button));
  }
  for (const button of all("[data-reject]")) {
    button.addEventListener("click", () => decide("rejected", button));
  }
  for (const [index, row] of rows.entries()) {
    find("button", row).addEventListener("click", () => {
      settle();
      if (!decided.has(index)) show(index);
    });
  }
  for (const button of all("[data-go]")) {
    button.addEventListener("click", () => {
      settle();
      const list = waiting();
      const next = list[list.indexOf(open) + Number(button.dataset.go)];
      if (next !== undefined) show(next);
    });
  }
  for (const button of restores) {
    button.addEventListener("click", () => {
      const within = panes.contains(button);
      decided.clear();
      toast.classList.remove("on");
      for (const mail of mails) {
        mail.classList.remove("approved", "rejected");
        find("[data-state]", mail).textContent = "Waits for approval";
      }
      for (const row of rows) row.classList.remove("gone");
      count();
      show(0);
      find("[data-send]", within ? mails[0] : find(".end")).focus({ preventScroll: true });
    });
  }
  count();
}
