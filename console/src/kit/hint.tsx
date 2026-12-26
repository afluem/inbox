import { Popover } from "@base-ui/react/popover";
import { Info } from "lucide-react";
import type { ReactNode } from "react";

/**
 * What explains a label, for who asks: it opens by pointing at it, by the keyboard or by touch.
 * Beside a control that is `described` by the same text, the Tab key passes it by.
 */
export function Hint({
  about,
  described,
  children,
}: {
  about: string;
  /** The control it stands beside says the text itself to a screen reader. */
  described?: boolean;
  children: ReactNode;
}) {
  return (
    <Popover.Root>
      <Popover.Trigger
        openOnHover
        delay={150}
        tabIndex={described ? -1 : undefined}
        aria-label={`About ${about}`}
        className="relative grid size-4 shrink-0 place-items-center rounded-full text-faint transition-colors duration-100 before:absolute before:-inset-1.5 hover:text-ink data-popup-open:text-ink pointer-coarse:before:-inset-3.5"
      >
        <Info size={14} aria-hidden />
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner
          side="top"
          align="start"
          sideOffset={6}
          alignOffset={-14}
          collisionPadding={12}
          className="z-50"
        >
          <Popover.Popup
            aria-label={`About ${about}`}
            className="pop w-max max-w-[min(320px,var(--available-width))] rounded-lg bg-raised px-3.5 py-2.5 text-ink text-sm shadow-raised outline-none [overflow-wrap:anywhere]"
          >
            {children}
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
