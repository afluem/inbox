import { ArrowLeft, Info } from "lucide-react";
import { type ComponentProps, type ReactNode, useEffect, useRef, useState } from "react";
import { cx } from "./cx.ts";
import { Hint } from "./hint.tsx";
import { A } from "./link.tsx";
import { Skeleton } from "./skeleton.tsx";
import { StatusIcon } from "./status.tsx";

/** Where the page itself starts, after what every page has around it. */
const contentOf = () =>
  document.querySelector<HTMLElement>('section[aria-label="Thread"]') ??
  document.getElementById("content") ??
  document.querySelector<HTMLElement>("main");

/** The first stop of the Tab key, seen only with the focus on it: it goes past the navigation to the page. */
export function SkipLink() {
  return (
    <button
      type="button"
      className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-70 focus:rounded-md focus:bg-raised focus:px-3 focus:py-1.5 focus:shadow-raised"
      onClick={() => {
        const content = contentOf();
        if (!content) return;
        if (!content.hasAttribute("tabindex")) content.tabIndex = -1;
        content.focus();
      }}
    >
      Skip to content
    </button>
  );
}

/** What scrolls: one centered column. */
export function Page({ children }: { children: ReactNode }) {
  return (
    <main
      id="page"
      data-scroll-restoration-id="page"
      className="scroll-quiet relative min-h-0 flex-1 scroll-pb-20 overflow-y-auto [view-transition-name:page]"
    >
      <div
        id="content"
        tabIndex={-1}
        className="mx-auto flex w-full max-w-[896px] flex-col gap-8 px-4 pt-6 pb-16 outline-none sm:px-8 sm:pt-10"
      >
        {children}
      </div>
    </main>
  );
}

/** Marks the item a person is on. Between two pages it moves from the one to the other. */
export const Current = ({
  name = "nav-current",
  className = "inset-0 rounded-md bg-selected",
}: {
  name?: "nav-current" | "view-current" | "tab-current";
  className?: string;
}) => (
  <span
    aria-hidden
    style={{ viewTransitionName: name }}
    className={cx("absolute -z-10", className)}
  />
);

/** What a button opens in place. It takes its room and gives it back at the pace of the rest. What is open when the page loads is there at once. */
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
  const first = useRef(open);
  if (open && !seen) setSeen(true);
  if (!seen) return null;
  return (
    <div
      id={id}
      inert={!open}
      className={cx(
        "grid transition-[grid-template-rows,opacity,margin] duration-200 ease-swift motion-reduce:transition-none",
        open ? "grid-rows-[1fr]" : "-mb-4 grid-rows-[0fr] opacity-0",
        open && !first.current && "starting:-mb-4 starting:grid-rows-[0fr] starting:opacity-0",
      )}
    >
      <div className="min-h-0 overflow-hidden">{children}</div>
    </div>
  );
}

/** Opens a page: its title, its state, and what can be done on it. */
export function PageHeader({
  title,
  status,
  back,
  actions,
}: {
  title: ReactNode;
  status?: ReactNode;
  back?: { label: string; href: string };
  actions?: ReactNode;
}) {
  return (
    <header className="flex flex-col gap-3">
      {back ? (
        <A
          href={back.href}
          className="-ml-1 inline-flex min-h-6 w-fit items-center gap-1.5 rounded-sm px-1 text-muted text-sm transition-colors duration-100 hover:text-ink pointer-coarse:min-h-11"
        >
          <ArrowLeft size={14} aria-hidden />
          {back.label}
        </A>
      ) : null}
      <div className="flex min-h-8 flex-wrap items-center justify-between gap-x-4 gap-y-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <h1
            tabIndex={-1}
            className="min-w-0 font-medium text-xl outline-none [overflow-wrap:anywhere] sm:text-2xl"
          >
            {title}
          </h1>
          {status}
        </div>
        {actions ? <div className="flex shrink-0 items-center gap-2">{actions}</div> : null}
      </div>
    </header>
  );
}

/** A part of a page under its own title. With an `id`, a link to the page can end in it. */
export function Section({
  id,
  title,
  help,
  aside,
  children,
}: {
  id?: string;
  title: string;
  /** What a person may want to know about the whole part, beside its title. */
  help?: ReactNode;
  aside?: ReactNode;
  children: ReactNode;
}) {
  const section = useRef<HTMLElement>(null);
  useEffect(() => {
    if (id && window.location.hash === `#${id}`) section.current?.scrollIntoView();
  }, [id]);
  return (
    <section ref={section} id={id} className="flex min-w-0 scroll-mt-6 flex-col gap-3">
      <div className="flex min-h-7 items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <h2 className="min-w-0 font-medium text-lg [overflow-wrap:anywhere]">{title}</h2>
          {help ? <Hint about={title}>{help}</Hint> : null}
        </div>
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

/** The parts of one page, each with its own URL. Where they do not all fit, the last one in sight fades, and the open one is brought into sight. */
export function Tabs({
  label,
  tabs,
  current,
}: {
  label: string;
  tabs: { id: string; label: string; href: string }[];
  current: string;
}) {
  const strip = useRef<HTMLElement>(null);
  const [more, setMore] = useState(false);
  const at = tabs.findIndex((tab) => tab.id === current);
  useEffect(() => {
    const list = strip.current;
    if (!list) return;
    const measure = () => setMore(list.scrollWidth - list.clientWidth - list.scrollLeft > 1);
    const tab = list.querySelectorAll<HTMLElement>("a")[at];
    if (tab) list.scrollLeft = tab.offsetLeft - (list.clientWidth - tab.offsetWidth) / 2;
    measure();
    list.addEventListener("scroll", measure, { passive: true });
    window.addEventListener("resize", measure);
    return () => {
      list.removeEventListener("scroll", measure);
      window.removeEventListener("resize", measure);
    };
  }, [at]);
  return (
    <nav
      ref={strip}
      aria-label={label}
      className={cx(
        "flex min-w-0 gap-5 overflow-x-auto border-line border-b [scrollbar-width:none]",
        more && "[mask-image:linear-gradient(to_right,black_calc(100%-32px),transparent)]",
      )}
    >
      {tabs.map((tab) => (
        <A
          key={tab.id}
          href={tab.href}
          aria-current={tab.id === current ? "page" : undefined}
          className={cx(
            "relative isolate flex h-10 shrink-0 items-center font-medium transition-colors duration-100 focus-visible:-outline-offset-2",
            tab.id === current ? "text-ink" : "text-muted hover:text-ink",
          )}
        >
          {tab.id === current ? (
            <Current name="tab-current" className="inset-x-0 bottom-0 h-0.5 bg-ink" />
          ) : null}
          {tab.label}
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
  live = "status",
  title,
  action,
  children,
}: {
  tone?: keyof typeof TONE;
  /** "alert" interrupts a screen reader: for what an action of the person just met, not for what stands on a page. */
  live?: "status" | "alert";
  title: ReactNode;
  action?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div
      role={live}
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

/** What a page says when it has nothing to list: that, and what would be there. */
export function EmptyState({
  title,
  description,
  action,
}: {
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="arrive flex flex-col items-center gap-4 px-6 py-(--empty-pad,5rem) text-center">
      <div className="flex max-w-[44ch] flex-col gap-1 [overflow-wrap:anywhere]">
        <p className="font-medium">{title}</p>
        {description ? <p className="text-muted">{description}</p> : null}
      </div>
      {action}
    </div>
  );
}

/** Stands where the body of a page will be while what it shows is on its way, and shows only after a moment. */
export function Loading({ label }: { label: string }) {
  return (
    <div role="status" aria-label={`Loading ${label}`} className="late flex flex-col gap-4 py-2">
      <Skeleton width="38%" />
      <Skeleton width="64%" />
      <Skeleton width="52%" />
    </div>
  );
}
