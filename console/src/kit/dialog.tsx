import { Dialog as Base } from "@base-ui/react/dialog";
import { X } from "lucide-react";
import type { ComponentProps, ReactNode, RefObject } from "react";
import { Button } from "./button.tsx";
import { cx } from "./cx.ts";

const BACKDROP =
  "fixed inset-0 z-40 bg-[light-dark(#1c191433,#000000a6)] transition-opacity duration-150 data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none";

function Popup({
  children,
  initialFocus,
  wide,
  label,
}: {
  children: ReactNode;
  initialFocus?: RefObject<HTMLElement | null>;
  wide?: boolean;
  label?: string;
}) {
  return (
    <Base.Portal>
      <Base.Backdrop className={BACKDROP} />
      <Base.Popup
        initialFocus={initialFocus}
        aria-label={label}
        className={cx(
          "pop-up scroll-quiet fixed inset-x-4 top-[max(16px,12dvh)] z-50 mx-auto max-h-[calc(100dvh-max(32px,20dvh))] overflow-y-auto rounded-xl bg-raised text-ink shadow-raised outline-none",
          wide ? "max-w-[640px]" : "max-w-[460px]",
        )}
      >
        {children}
      </Base.Popup>
    </Base.Portal>
  );
}

const Body = ({ className, ...rest }: ComponentProps<"div">) => (
  <div className={cx("flex flex-col gap-5 p-5", className)} {...rest} />
);

const Title = ({ children }: { children: ReactNode }) => (
  <Base.Title className="font-semibold text-lg">{children}</Base.Title>
);

const Description = ({ children }: { children: ReactNode }) => (
  <Base.Description className="-mt-3 text-muted [overflow-wrap:anywhere]">
    {children}
  </Base.Description>
);

const Footer = ({ className, ...rest }: ComponentProps<"div">) => (
  <div
    className={cx(
      "sticky bottom-0 flex items-center justify-end gap-2 border-line border-t bg-raised px-5 py-3",
      className,
    )}
    {...rest}
  />
);

export const Dialog = {
  Root: Base.Root,
  Trigger: Base.Trigger,
  Close: Base.Close,
  Popup,
  Body,
  Title,
  Description,
  Footer,
};

/** What slides in from the left on a phone. */
export function Drawer({
  open,
  onOpenChange,
  label,
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  label: string;
  children: ReactNode;
}) {
  return (
    <Base.Root open={open} onOpenChange={onOpenChange}>
      <Base.Portal>
        <Base.Backdrop className={BACKDROP} />
        <Base.Popup
          aria-label={label}
          className="fixed inset-y-0 left-0 z-50 flex w-[min(300px,86vw)] flex-col bg-ground shadow-raised outline-none transition-transform duration-200 ease-out data-ending-style:-translate-x-full data-starting-style:-translate-x-full motion-reduce:transition-none"
        >
          <Base.Close
            render={
              <Button
                variant="ghost"
                iconOnly
                aria-label="Close menu"
                className="absolute top-2.5 right-2.5"
              />
            }
          >
            <X size={16} aria-hidden />
          </Base.Close>
          {children}
        </Base.Popup>
      </Base.Portal>
    </Base.Root>
  );
}
