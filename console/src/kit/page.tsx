import { ArrowLeft } from "lucide-react";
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
      <div className="mx-auto flex w-full max-w-[880px] flex-col gap-8 px-4 pt-6 pb-16 sm:px-8 sm:pt-10">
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
          className="-ml-1 inline-flex w-fit items-center gap-1.5 rounded-sm px-1 text-muted text-sm hover:text-ink"
        >
          <ArrowLeft size={14} aria-hidden />
          {back.label}
        </A>
      ) : null}
      <div className="flex min-h-9 flex-wrap items-center gap-x-4 gap-y-3">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">
          <h1 className="font-medium text-2xl [overflow-wrap:anywhere]">{title}</h1>
          {count ? <span className="pt-1 text-faint text-lg tabular-nums">{count}</span> : null}
          {status}
        </div>
        {actions ? <div className="flex items-center gap-2">{actions}</div> : null}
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
    <section className="flex min-w-0 flex-col gap-2">
      <div className="flex min-h-7 items-center justify-between gap-3">
        <h2 className="font-medium text-lg">{title}</h2>
        {aside}
      </div>
      {children}
    </section>
  );
}

export function Card({ className, ...rest }: ComponentProps<"section">) {
  return (
    <section
      className={cx("min-w-0 rounded-lg border border-line p-5 sm:p-6", className)}
      {...rest}
    />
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
  info: ["border-line bg-sunken", "info"],
  warn: ["border-warn-line bg-warn-wash", "warn"],
  fail: ["border-fail-line bg-fail-wash", "fail"],
} as const;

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
  const [look, icon] = TONE[tone];
  return (
    <div
      role={tone === "fail" ? "alert" : "status"}
      className={cx(
        "flex min-w-0 flex-wrap items-center gap-x-4 gap-y-3 rounded-lg border px-3.5 py-3",
        look,
      )}
    >
      <div className="flex min-w-0 flex-1 basis-60 items-start gap-2.5">
        <StatusIcon status={icon} size={16} className="mt-0.5" />
        <div className="min-w-0 [overflow-wrap:anywhere]">
          <p className="font-medium">{title}</p>
          {children ? <div className="text-muted">{children}</div> : null}
        </div>
      </div>
      {action}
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
    <div className="flex flex-col items-center gap-4 px-6 py-20 text-center">
      <span
        aria-hidden
        className="grid size-10 place-items-center rounded-lg border border-line-strong text-muted shadow-control"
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
