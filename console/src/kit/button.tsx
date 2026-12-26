import { useRender } from "@base-ui/react/use-render";
import { Check, Copy, LoaderCircle, type LucideIcon } from "lucide-react";
import { type ComponentProps, type Ref, useEffect, useState } from "react";
import { cx } from "./cx.ts";
import { Tooltip } from "./tooltip.tsx";

const VARIANT = {
  primary:
    "bg-primary text-on-primary shadow-control not-disabled:not-aria-disabled:hover:bg-primary-hover disabled:bg-selected disabled:text-faint disabled:opacity-100 aria-disabled:opacity-100",
  secondary:
    "border border-line-strong bg-surface text-ink shadow-control not-disabled:not-aria-disabled:hover:border-control not-disabled:not-aria-disabled:hover:bg-sunken data-popup-open:bg-sunken",
  ghost:
    "text-muted hover:bg-hover hover:text-ink data-popup-open:bg-hover data-popup-open:text-ink",
  danger:
    "bg-danger text-white shadow-control not-disabled:not-aria-disabled:hover:bg-danger-hover",
};

export interface ButtonProps extends ComponentProps<"button"> {
  variant?: keyof typeof VARIANT;
  size?: "sm" | "md";
  /** A square with an icon; it needs an `aria-label`. */
  iconOnly?: boolean;
  /** Shows a spinner and takes no click. It keeps the focus, which a disabled button loses. */
  loading?: boolean;
  /** Another element that looks like the button, such as a link. */
  render?: useRender.RenderProp;
}

const width = (size: "sm" | "md", iconOnly?: boolean) => {
  if (iconOnly) return size === "sm" ? "w-7 pointer-coarse:w-11" : "w-8 pointer-coarse:w-11";
  return size === "sm" ? "px-2.5" : "px-3";
};

export function Button({
  variant = "secondary",
  size = "md",
  iconOnly,
  loading,
  disabled,
  render,
  className,
  children,
  ...rest
}: ButtonProps) {
  return useRender({
    defaultTagName: "button",
    render,
    props: {
      ...(render ? {} : { type: "button", disabled }),
      "aria-busy": loading || undefined,
      "aria-disabled": loading || undefined,
      ...rest,
      onClick: loading
        ? (event: { preventDefault(): void }) => event.preventDefault()
        : rest.onClick,
      className: cx(
        "inline-flex shrink-0 select-none items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-[color,background-color,border-color,scale] duration-100 active:scale-[0.98] disabled:cursor-default disabled:opacity-50 disabled:active:scale-100 aria-disabled:cursor-default aria-disabled:opacity-50 aria-disabled:active:scale-100",
        size === "sm" ? "h-7 text-sm pointer-coarse:h-11" : "h-8 text-base pointer-coarse:h-11",
        width(size, iconOnly),
        VARIANT[variant],
        className,
      ),
      children: (
        <>
          {loading ? <Spinner /> : null}
          {loading && iconOnly ? null : children}
        </>
      ),
    },
  });
}

export const Spinner = () => (
  <LoaderCircle size={15} aria-hidden className="animate-spin motion-reduce:animate-none" />
);

/** Copies a value and says so for two seconds. */
export function CopyButton({
  value,
  label = "Copy",
  icon: Icon = Copy,
  disabled,
  ref,
  onCopied,
}: {
  value: string;
  label?: string;
  icon?: LucideIcon;
  /** Keeps its place while there is nothing to copy yet. */
  disabled?: boolean;
  ref?: Ref<HTMLButtonElement>;
  onCopied?: () => void;
}) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 2000);
    return () => clearTimeout(timer);
  }, [copied]);
  return (
    <Tooltip label={copied ? "Copied" : label}>
      <Button
        size="sm"
        variant="ghost"
        iconOnly
        aria-label={copied ? "Copied" : label}
        disabled={disabled}
        ref={ref}
        onClick={() => {
          void navigator.clipboard.writeText(value).then(() => {
            setCopied(true);
            onCopied?.();
          });
        }}
      >
        {copied ? (
          <Check size={14} aria-hidden className="text-ok" />
        ) : (
          <Icon size={14} aria-hidden />
        )}
      </Button>
    </Tooltip>
  );
}
