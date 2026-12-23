import { Check, Copy } from "lucide-react";
import { Fragment, type ReactNode, useEffect, useState } from "react";
import { CopyButton } from "./button.tsx";
import { cx } from "./cx.ts";

/** A value that copies itself on a click. */
export function CopyValue({
  children,
  value,
  mono,
}: {
  children: ReactNode;
  /** What is copied, when it is not what is shown. */
  value?: string;
  mono?: boolean;
}) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 2000);
    return () => clearTimeout(timer);
  }, [copied]);
  const text = value ?? (typeof children === "string" ? children : "");
  return (
    <button
      type="button"
      title={copied ? "Copied" : "Copy"}
      className={cx(
        "group -mx-1.5 inline-flex min-w-0 max-w-full items-baseline gap-2 rounded-sm px-1.5 text-left hover:bg-hover",
        mono && "font-mono text-sm",
      )}
      onClick={() => void navigator.clipboard.writeText(text).then(() => setCopied(true))}
    >
      <span className="min-w-0 [overflow-wrap:anywhere]" translate="no">
        {children}
      </span>
      {copied ? (
        <Check size={13} aria-hidden className="translate-y-0.5 text-ok" />
      ) : (
        <Copy size={13} aria-hidden className="translate-y-0.5 text-faint group-hover:text-ink" />
      )}
      <span className="sr-only" role="status">
        {copied ? "Copied" : ""}
      </span>
    </button>
  );
}

export interface KeyValueItem {
  label: string;
  value: ReactNode;
  mono?: boolean;
  /** Copies the value, which is then a string, on a click. */
  copy?: boolean;
}

/** The facts of one record: a label and its value on each line. */
export function KeyValue({ items }: { items: KeyValueItem[] }) {
  return (
    <dl className="grid grid-cols-[minmax(88px,auto)_minmax(0,1fr)] gap-x-6 gap-y-2.5">
      {items.map((item) => (
        <Fragment key={item.label}>
          <dt className="text-muted">{item.label}</dt>
          <dd
            className={cx(
              "min-w-0 [overflow-wrap:anywhere]",
              item.mono && "font-mono text-sm leading-5",
            )}
          >
            {item.copy ? <CopyValue mono={item.mono}>{item.value}</CopyValue> : item.value}
          </dd>
        </Fragment>
      ))}
    </dl>
  );
}

export function CodeBlock({ title, code }: { title: string; code: string }) {
  return (
    <figure className="w-full min-w-0 max-w-full overflow-hidden rounded-lg border border-line bg-sunken">
      <figcaption className="flex h-9 items-center justify-between gap-2 border-line border-b pr-1.5 pl-3.5 text-muted text-sm">
        <span className="truncate">{title}</span>
        <CopyButton value={code} label="Copy" />
      </figcaption>
      {/* biome-ignore lint/a11y/noNoninteractiveTabindex: a long line scrolls with the arrow keys */}
      <pre className="scroll-quiet overflow-x-auto px-3.5 py-3 font-mono text-sm" tabIndex={0}>
        <code translate="no">{code}</code>
      </pre>
    </figure>
  );
}

const UNITS = [
  [86_400, "day"],
  [3600, "hour"],
  [60, "minute"],
  [1, "second"],
] as const;

const relative = new Intl.RelativeTimeFormat("en-US", { numeric: "auto" });

/** How long ago a moment was, or how soon it is: "4 minutes ago". */
export function ago(iso: string, now = Date.now()): string {
  const seconds = Math.round((Date.parse(iso) - now) / 1000);
  const [size, unit] = UNITS.find(([size]) => Math.abs(seconds) >= size) ?? [1, "second"];
  return relative.format(Math.round(seconds / size), unit);
}

/** A moment as a page shows it, with how long ago it was and the time in UTC on hover. */
export function Timestamp({ value, children }: { value: string; children: string }) {
  return (
    <time
      dateTime={value}
      title={`${ago(value)}\n${value.replace("T", " ").slice(0, 19)} UTC`}
      className="whitespace-nowrap tabular-nums"
    >
      {children}
    </time>
  );
}

/** The first letter of who wrote something. */
export function Avatar({ name, own, small }: { name: string; own?: boolean; small?: boolean }) {
  return (
    <span
      aria-hidden
      className={cx(
        "grid shrink-0 select-none place-items-center rounded-full font-medium",
        small ? "size-6 text-xs" : "size-8 text-sm",
        own ? "bg-primary text-on-primary" : "bg-selected text-ink",
      )}
    >
      {[...name.replace(/[^\p{L}\p{N}]/gu, "")][0]?.toUpperCase() ?? "?"}
    </span>
  );
}
