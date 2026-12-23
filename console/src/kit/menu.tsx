import { Menu as Base } from "@base-ui/react/menu";
import { Check } from "lucide-react";
import type { ComponentProps, ReactNode } from "react";
import { cx } from "./cx.ts";

const ITEM =
  "flex min-h-8 w-full select-none items-center gap-2 rounded-md px-2 text-left text-base outline-none data-highlighted:bg-hover data-disabled:opacity-50 pointer-coarse:min-h-10";

function Popup({ children, align = "start" }: { children: ReactNode; align?: "start" | "end" }) {
  return (
    <Base.Portal>
      <Base.Positioner align={align} sideOffset={6} className="z-50">
        <Base.Popup className="pop scroll-quiet max-h-[min(420px,var(--available-height))] min-w-48 max-w-[min(340px,92vw)] overflow-y-auto rounded-lg bg-raised p-1 text-ink shadow-raised outline-none">
          {children}
        </Base.Popup>
      </Base.Positioner>
    </Base.Portal>
  );
}

const Item = ({
  variant,
  ...rest
}: Omit<Base.Item.Props, "className"> & { variant?: "danger" }) => (
  <Base.Item className={cx(ITEM, variant === "danger" && "text-fail")} {...rest} />
);

const RadioItem = ({ children, ...rest }: Omit<Base.RadioItem.Props, "className">) => (
  <Base.RadioItem className={ITEM} {...rest}>
    <span className="min-w-0 flex-1 truncate">{children}</span>
    <Base.RadioItemIndicator>
      <Check size={14} aria-hidden />
    </Base.RadioItemIndicator>
  </Base.RadioItem>
);

const Label = ({ className, ...rest }: ComponentProps<"div">) => (
  <div className={cx("truncate px-2 pt-1.5 pb-1 text-faint text-sm", className)} {...rest} />
);

export const Menu = {
  Root: Base.Root,
  Trigger: Base.Trigger,
  Popup,
  Item,
  RadioGroup: Base.RadioGroup,
  RadioItem,
  Label,
  Separator: () => <Base.Separator className="mx-2 my-1 h-px bg-line" />,
};
