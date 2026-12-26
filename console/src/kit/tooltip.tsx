import { Tooltip as Base } from "@base-ui/react/tooltip";
import {
  type ReactElement,
  type ReactNode,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { cx } from "./cx.ts";
import { Kbd } from "./kbd.tsx";

/** Whether the Tab key was the last thing a person pressed, so that the focus is where they took it. */
let tabbed = false;
if (typeof document !== "undefined") {
  document.addEventListener(
    "keydown",
    (event) => {
      tabbed = event.key === "Tab";
    },
    true,
  );
  document.addEventListener(
    "pointerdown",
    () => {
      tabbed = false;
    },
    true,
  );
}

export const TooltipProvider = ({ children }: { children: ReactNode }) => (
  <Base.Provider delay={500}>{children}</Base.Provider>
);

/**
 * Names a control that shows only an icon, with its keys, or says the whole of
 * a text that is cut. It opens for the pointer, and for the focus that the Tab
 * key brought: the focus that a dialog or a menu gives back when it closes, or
 * that a shortcut places, opens nothing, so that Escape is free for the page.
 */
export function Tooltip({
  label,
  keys,
  side,
  off,
  children,
}: {
  label: string;
  keys?: string;
  /** Shows nothing, while there is nothing to say. */
  off?: boolean;
  side?: "top" | "right" | "bottom";
  children: ReactElement<Record<string, unknown>>;
}) {
  return (
    <Base.Root
      disabled={off}
      onOpenChange={(open, details) => {
        if (open && details.reason === "trigger-focus" && !tabbed) details.cancel();
      }}
    >
      <Base.Trigger render={children} />
      <Base.Portal>
        <Base.Positioner side={side} sideOffset={6} collisionPadding={8} className="z-50">
          <Base.Popup className="pop flex max-w-[min(420px,var(--available-width))] items-center gap-2 rounded-md bg-raised px-2 py-1 text-ink text-sm shadow-raised [overflow-wrap:anywhere]">
            {label}
            {keys ? <Kbd keys={keys} /> : null}
          </Base.Popup>
        </Base.Positioner>
      </Base.Portal>
    </Base.Root>
  );
}

/**
 * One line that ends in an ellipsis where it does not fit. While it is cut,
 * pointing at it or reaching it with the Tab key says the whole of it: its
 * text, or the `data-full` of what is inside. What has a tooltip of its own
 * (`data-tip`) keeps it.
 */
export function Cut({ className, children }: { className?: string; children: ReactNode }) {
  const line = useRef<HTMLDivElement>(null);
  const [whole, setWhole] = useState<string>();
  const measure = () => {
    const element = line.current;
    if (!element) return;
    const cut =
      element.scrollWidth > element.clientWidth + 1 && !element.querySelector("[data-tip]");
    const full = element.querySelector<HTMLElement>("[data-full]")?.dataset.full;
    setWhole(cut ? (full ?? element.textContent ?? undefined) : undefined);
  };
  useLayoutEffect(measure);
  useEffect(() => {
    if (typeof ResizeObserver === "undefined" || !line.current) return;
    const observer = new ResizeObserver(measure);
    observer.observe(line.current);
    return () => observer.disconnect();
  });
  const own = whole !== undefined && !line.current?.querySelector("a, button, [tabindex]");
  return (
    <Tooltip label={whole ?? ""} off={whole === undefined}>
      <div ref={line} tabIndex={own ? 0 : undefined} className={cx("truncate", className)}>
        {children}
      </div>
    </Tooltip>
  );
}
