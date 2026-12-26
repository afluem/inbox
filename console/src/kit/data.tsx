import { Check, Copy } from "lucide-react";
import { Fragment, type ReactNode, useEffect, useState } from "react";
import { CopyButton } from "./button.tsx";
import { cx } from "./cx.ts";
import { Hint } from "./hint.tsx";
import { Tooltip } from "./tooltip.tsx";

/** A value that copies itself on a click. */
export function CopyValue({
  children,
  value,
  mono,
  clamp,
}: {
  children: ReactNode;
  /** What is copied, when it is not what is shown. */
  value?: string;
  mono?: boolean;
  /** Shows two lines of a long value. It copies the whole. */
  clamp?: boolean;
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
        "group -mx-1.5 -my-[3px] inline-flex min-w-0 max-w-[calc(100%+12px)] items-baseline gap-2 rounded-sm px-1.5 py-[3px] text-left transition-colors duration-100 hover:bg-hover pointer-coarse:-my-2.5 pointer-coarse:py-2.5",
        mono && "font-mono text-sm",
      )}
      onClick={() => void navigator.clipboard.writeText(text).then(() => setCopied(true))}
    >
      <span
        className={cx("min-w-0 [overflow-wrap:anywhere]", clamp && "line-clamp-2")}
        translate="no"
      >
        {children}
      </span>
      {copied ? (
        <Check size={13} aria-hidden className="translate-y-0.5 text-ok" />
      ) : (
        <Copy
          size={13}
          aria-hidden
          className="translate-y-0.5 text-faint transition-colors duration-100 group-hover:text-ink"
        />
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
  /** What a person may want to know about the value, such as where it is set. */
  help?: ReactNode;
}

const Term = ({ item }: { item: KeyValueItem }) =>
  item.help ? (
    <span className="inline-flex items-center gap-1.5 align-top">
      {item.label}
      <Hint about={item.label}>{item.help}</Hint>
    </span>
  ) : (
    item.label
  );

const shown = (item: KeyValueItem) =>
  item.copy ? <CopyValue mono={item.mono}>{item.value}</CopyValue> : item.value;

/**
 * The facts of one record: a label and its value on each line. `divided` draws
 * a line between them, for a card that is `flush`. Where there is no room for
 * both, the label goes above its value.
 */
export function KeyValue({ items, divided }: { items: KeyValueItem[]; divided?: boolean }) {
  if (divided)
    return (
      <div className="@container min-w-0">
        <dl className="divide-y divide-line">
          {items.map((item) => (
            <div
              key={item.label}
              className="grid min-h-11 @min-[440px]:grid-cols-[160px_minmax(0,1fr)] items-baseline gap-x-6 gap-y-0.5 px-4 py-2.5"
            >
              <dt className="@max-[439px]:text-sm text-muted">
                <Term item={item} />
              </dt>
              <dd
                className={cx(
                  "min-w-0 [overflow-wrap:anywhere]",
                  item.mono && "font-mono text-sm leading-5",
                )}
              >
                {shown(item)}
              </dd>
            </div>
          ))}
        </dl>
      </div>
    );
  return (
    <div className="@container min-w-0">
      <dl className="grid @min-[400px]:grid-cols-[minmax(88px,auto)_minmax(0,1fr)] gap-x-6 @min-[400px]:gap-y-2.5">
        {items.map((item) => (
          <Fragment key={item.label}>
            <dt className="@max-[399px]:mt-2.5 @max-[399px]:text-sm @max-[399px]:first:mt-0 text-muted">
              <Term item={item} />
            </dt>
            <dd
              className={cx(
                "min-w-0 [overflow-wrap:anywhere]",
                item.mono && "font-mono text-sm leading-5",
              )}
            >
              {shown(item)}
            </dd>
          </Fragment>
        ))}
      </dl>
    </div>
  );
}

/** Code to copy, and the name of the file it goes to when it goes to one. */
export function CodeBlock({ file, code }: { file?: string; code: string }) {
  return (
    <figure className="flex w-full min-w-0 max-w-full items-start gap-1 rounded-lg bg-sunken p-1 pl-4">
      <div className="min-w-0 flex-1 py-1.5">
        {file ? (
          <figcaption className="pb-1.5 font-mono text-muted text-sm [overflow-wrap:anywhere]">
            {file}
          </figcaption>
        ) : null}
        {/* biome-ignore lint/a11y/noNoninteractiveTabindex: a long line scrolls with the arrow keys */}
        <pre className="scroll-quiet overflow-x-auto font-mono text-sm leading-5" tabIndex={0}>
          <code translate="no">{code}</code>
        </pre>
      </div>
      <CopyButton value={code} label="Copy" />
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

/** A moment as a page shows it. Pointing at it says how long ago it was and the time in UTC. */
export function Timestamp({ value, children }: { value: string; children: string }) {
  return (
    <Tooltip label={`${ago(value)}, ${value.replace("T", " ").slice(0, 19)} UTC`}>
      <time dateTime={value} className="whitespace-nowrap tabular-nums">
        {children}
      </time>
    </Tooltip>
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
