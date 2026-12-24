import { ArrowLeft, Info } from "lucide-react";
import { type ComponentProps, type ReactNode, useState } from "react";
import { cx } from "./cx.ts";
import { A } from "./link.tsx";
import { StatusIcon } from "./status.tsx";

/** What scrolls: one centered column. */
export function Page({ children }: { children: ReactNode }) {
  return (
    <main
      id="page"
      data-scroll-restoration-id="page"
      className="scroll-quiet relative min-h-0 flex-1 overflow-y-auto [view-transition-name:page]"
    >
      <div className="mx-auto flex w-full max-w-[896px] flex-col gap-8 px-4 pt-6 pb-16 sm:px-8 sm:pt-10">
        {children}
      </div>
    </main>
  );
}

/** Marks the item a person is on. Between two pages it moves from the one to the other. */
export const Current = ({
  name = "nav-current",
  className,
}: {
  name?: "nav-current" | "view-current" | "tab-current";
  className?: string;
}) => (
  <span
    aria-hidden
    style={{ viewTransitionName: name }}
    className={cx("absolute inset-0 -z-10 rounded-md bg-selected", className)}
  />
);

/** What a button opens in place. It takes its room and gives it back at the pace of the rest. */
export function Reveal({
  id,
  open,
  children,
}: {
  id?: string;
  open: boolean;
  children: ReactNode;
}) {
  const [seen, setSeen] = useState(open);
  if (open && !seen) setSeen(true);
  if (!seen) return null;
  return (
    <div
      id={id}
      inert={!open}
      className={cx(
        "grid transition-[grid-template-rows,opacity,margin] duration-200 ease-swift motion-reduce:transition-none",
        open
          ? "grid-rows-[1fr] starting:-mb-4 starting:grid-rows-[0fr] starting:opacity-0"
          : "-mb-4 grid-rows-[0fr] opacity-0",
      )}
    >
      <div className="min-h-0 overflow-hidden">{children}</div>
    </div>
  );
}

/** Opens a page: its title, its state, and what can be done on it. */
export function PageHeader({
  title,
  count,
  status,
  back,
  actions,
}: {
  title: ReactNode;
  count?: number;
  status?: ReactNode;
  back?: { label: string; href: string };
  actions?: ReactNode;
}) {
  return (
    <header className="flex flex-col gap-3">
      {back ? (
        <A
          href={back.href}
          className="-ml-1 inline-flex min-h-6 w-fit items-center gap-1.5 rounded-sm px-1 text-muted text-sm transition-colors duration-100 hover:text-ink"
        >
          <ArrowLeft size={14} aria-hidden />
          {back.label}
        </A>
      ) : null}
      <div className="flex min-h-8 flex-wrap items-center justify-between gap-x-4 gap-y-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <div className="flex min-w-0 items-baseline gap-2.5">
            <h1 className="min-w-0 font-medium text-xl [overflow-wrap:anywhere] sm:text-2xl">
              {title}
            </h1>
            {count ? <span className="text-faint text-lg tabular-nums">{count}</span> : null}
          </div>
          {status}
        </div>
        {actions ? <div className="flex shrink-0 items-center gap-2">{actions}</div> : null}
      </div>
    </header>
  );
}

export function Section({
  title,
  aside,
  children,
}: {
  title: string;
  aside?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="flex min-w-0 flex-col gap-3">
      <div className="flex min-h-7 items-center justify-between gap-3">
        <h2 className="min-w-0 font-medium text-lg [overflow-wrap:anywhere]">{title}</h2>
        {aside}
      </div>
      {children}
    </section>
  );
}

/** A frame around what belongs together. `flush` leaves the padding to what is inside, such as rows with lines between them. */
export function Card({
  flush,
  className,
  ...rest
}: ComponentProps<"section"> & { flush?: boolean }) {
  return (
    <section
      className={cx(
        "min-w-0 overflow-hidden rounded-lg border border-line",
        !flush && "p-4 sm:p-5",
        className,
      )}
      {...rest}
    />
  );
}

/** The first line of a card that is `flush`: what it is about, and one thing beside it. */
export function CardHeader({
  title,
  detail,
  aside,
}: {
  title: ReactNode;
  detail?: ReactNode;
  aside?: ReactNode;
}) {
  return (
    <div className="flex min-h-12 flex-wrap items-center justify-between gap-x-4 gap-y-2 border-line border-b bg-sunken px-4 py-2.5">
      <div className="min-w-0 [overflow-wrap:anywhere]">
        <h2 className="font-medium">{title}</h2>
        {detail ? <p className="text-muted text-sm">{detail}</p> : null}
      </div>
      {aside}
    </div>
  );
}

/** The parts of one page, each with its own URL. */
export function Tabs({
  label,
  tabs,
  current,
}: {
  label: string;
  tabs: { id: string; label: string; href: string; count?: number }[];
  current: string;
}) {
  return (
    <nav
      aria-label={label}
      className="flex min-w-0 gap-5 overflow-x-auto border-line border-b [scrollbar-width:none]"
    >
      {tabs.map((tab) => (
        <A
          key={tab.id}
          href={tab.href}
          aria-current={tab.id === current ? "page" : undefined}
          className={cx(
            "relative isolate flex h-10 shrink-0 items-center gap-1.5 font-medium transition-colors duration-100 focus-visible:-outline-offset-2",
            tab.id === current ? "text-ink" : "text-muted hover:text-ink",
          )}
        >
          {tab.id === current ? (
            <Current name="tab-current" className="top-auto h-0.5 rounded-none bg-ink" />
          ) : null}
          {tab.label}
          {tab.count ? <Count>{tab.count}</Count> : null}
        </A>
      ))}
    </nav>
  );
}

export const Count = ({ children }: { children: ReactNode }) => (
  <span className="inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-selected px-1.5 font-medium text-ink text-xs tabular-nums">
    {children}
  </span>
);

const TONE = {
  info: "border-line bg-sunken",
  warn: "border-warn-line bg-warn-wash",
  fail: "border-fail-line bg-fail-wash",
};

/** One fact a person needs before going on, and the button that deals with it. */
export function Alert({
  tone = "info",
  title,
  action,
  children,
}: {
  tone?: keyof typeof TONE;
  title: ReactNode;
  action?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div
      role={tone === "fail" ? "alert" : "status"}
      className={cx(
        "arrive flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2.5 rounded-lg border py-3 pr-3 pl-3.5",
        TONE[tone],
      )}
    >
      <div className="flex min-w-0 flex-1 basis-60 items-start gap-2.5">
        {tone === "info" ? (
          <Info size={16} aria-hidden className="mt-0.5 text-muted" />
        ) : (
          <StatusIcon status={tone} size={16} className="mt-0.5" />
        )}
        <div className="min-w-0 [overflow-wrap:anywhere]">
          <p className="font-medium">{title}</p>
          {children ? <div className="text-muted text-sm">{children}</div> : null}
        </div>
      </div>
      {action ? (
        <div className="flex shrink-0 items-center gap-2 pl-[26px] sm:pl-0">{action}</div>
      ) : null}
    </div>
  );
}

/** What a page says when it has nothing to list. */
export function EmptyState({
  icon,
  title,
  description,
  action,
}: {
  icon: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="arrive flex flex-col items-center gap-4 px-6 py-(--empty-pad,5rem) text-center">
      <span
        aria-hidden
        className="grid size-10 place-items-center rounded-lg border border-line-strong bg-surface text-muted shadow-control"
      >
        {icon}
      </span>
      <div className="flex max-w-[44ch] flex-col gap-1 [overflow-wrap:anywhere]">
        <p className="font-medium">{title}</p>
        {description ? <p className="text-muted">{description}</p> : null}
      </div>
      {action}
    </div>
  );
}
