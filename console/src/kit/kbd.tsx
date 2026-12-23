import { cx } from "./cx.ts";

export const apple = () => /mac|iphone|ipad/i.test(globalThis.navigator?.platform ?? "");

const NAMES: Record<string, string> = {
  enter: "\u{21b5}",
  escape: "Esc",
  arrowdown: "\u{2193}",
  arrowup: "\u{2191}",
};

const nameOf = (key: string) =>
  key
    .split("+")
    .map((part) =>
      part === "mod" ? (apple() ? "\u{2318}" : "Ctrl ") : (NAMES[part] ?? part.toUpperCase()),
    )
    .join("");

/** The keys of a shortcut, as printed on a keyboard. */
export function Kbd({ keys, className }: { keys: string; className?: string }) {
  return (
    <span className={cx("inline-flex gap-1", className)} aria-hidden>
      {keys.split(" ").map((key) => (
        <kbd
          key={key}
          className="inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-sm border border-line-strong px-1 font-sans text-[11px] text-muted leading-none"
        >
          {nameOf(key)}
        </kbd>
      ))}
    </span>
  );
}
