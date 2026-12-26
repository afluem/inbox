import { ChevronRight, Search } from "lucide-react";
import {
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
  type RefObject,
  useEffect,
  useRef,
  useState,
} from "react";
import { Button } from "./button.tsx";
import { cx } from "./cx.ts";
import { Kbd } from "./kbd.tsx";
import { A } from "./link.tsx";
import { useShortcut } from "./shortcuts.tsx";
import { Skeleton } from "./skeleton.tsx";
import { Cut } from "./tooltip.tsx";

/** Moves the focus to the next or the previous row, which carries `data-row`. */
export function moveRow(list: HTMLElement | null, by: 1 | -1) {
  const rows = [...(list?.querySelectorAll<HTMLElement>("[data-row]") ?? [])];
  const at = rows.indexOf(document.activeElement as HTMLElement);
  const next = rows[at < 0 ? 0 : Math.min(Math.max(at + by, 0), rows.length - 1)];
  next?.focus();
  next?.scrollIntoView({ block: "nearest" });
}

/** The arrow keys on a row move through its list. */
export function onRowKeys(event: KeyboardEvent<HTMLElement>) {
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
  if (!(event.target as Element).matches("[data-row]")) return;
  event.preventDefault();
  moveRow(event.currentTarget, event.key === "ArrowDown" ? 1 : -1);
}

/** J and K move through the rows of the list a page is about. */
export function useRowKeys(list: RefObject<HTMLElement | null>, on = true) {
  useShortcut(
    on
      ? { keys: "j", description: "Next row", group: "Lists", run: () => moveRow(list.current, 1) }
      : undefined,
  );
  useShortcut(
    on
      ? {
          keys: "k",
          description: "Previous row",
          group: "Lists",
          run: () => moveRow(list.current, -1),
        }
      : undefined,
  );
}

export interface LinkRow {
  id: string;
  href: string;
  title: ReactNode;
  detail?: ReactNode;
  /** One fact at the end: a status, a count, a time. */
  end?: ReactNode;
}

/** What holds the rows of a list or a table: one line around them, and one between each two. */
const FRAME = "overflow-hidden rounded-lg border border-line";

const FOOT = "border-line px-4 has-[button]:border-t";

/** Records, each one link to its page. */
export function LinkList({
  label,
  rows,
  footer,
  navigation = false,
}: {
  label: string;
  rows: LinkRow[];
  footer?: ReactNode;
  /** J and K move through it: one list on a page. */
  navigation?: boolean;
}) {
  const list = useRef<HTMLUListElement>(null);
  useRowKeys(list, navigation);
  return (
    <div className={FRAME}>
      <ul ref={list} aria-label={label} onKeyDown={onRowKeys} className="divide-y divide-line">
        {rows.map((row) => (
          <li key={row.id}>
            <A
              data-row
              href={row.href}
              className="group flex min-h-11 items-center gap-4 px-4 py-2 transition-colors duration-100 hover:bg-hover focus-visible:bg-hover focus-visible:-outline-offset-2"
            >
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate font-medium">{row.title}</span>
                {row.detail ? (
                  <span className="truncate text-muted text-sm">{row.detail}</span>
                ) : null}
              </span>
              {row.end ? <span className="shrink-0 text-muted text-sm">{row.end}</span> : null}
              <ChevronRight
                size={15}
                aria-hidden
                className="text-faint transition-[translate,color] duration-100 group-hover:translate-x-0.5 group-hover:text-ink motion-reduce:transition-none"
              />
            </A>
          </li>
        ))}
      </ul>
      {footer ? <div className={FOOT}>{footer}</div> : null}
    </div>
  );
}

/** Things that are not links: what, one line under it, and one thing to do about it. */
export function ItemList({
  items,
}: {
  items: {
    id: string;
    lead?: ReactNode;
    title: ReactNode;
    detail?: ReactNode;
    end?: ReactNode;
  }[];
}) {
  return (
    <ul className={cx(FRAME, "divide-y divide-line")}>
      {items.map((item) => (
        <li key={item.id} className="flex items-start gap-3 px-4 py-3">
          {item.lead ? (
            <span className="flex h-5 shrink-0 items-center text-muted">{item.lead}</span>
          ) : null}
          <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-2">
            <div className="min-w-[min(12rem,100%)] flex-1 [overflow-wrap:anywhere]">
              <div>{item.title}</div>
              {item.detail ? <p className="text-muted text-sm">{item.detail}</p> : null}
            </div>
            {item.end ? <div className="-my-1 flex shrink-0 items-center">{item.end}</div> : null}
          </div>
        </li>
      ))}
    </ul>
  );
}

/** The search of a list. "/" focuses it from anywhere on the page. */
export function ListSearch({
  value,
  onSearch,
  label,
  bare,
}: {
  /** The search in the URL. */
  value: string;
  /** Called 250 ms after the last key, at once on Enter, with "" on Escape. */
  onSearch: (value: string) => void;
  label: string;
  /** Without a box, for the head of a pane. */
  bare?: boolean;
}) {
  const [text, setText] = useState(value);
  const input = useRef<HTMLInputElement>(null);
  const sent = useRef(value);
  const search = useRef(onSearch);
  search.current = onSearch;
  const commit = (next: string) => {
    sent.current = next;
    setText(next);
    search.current(next.trim());
  };
  useEffect(() => {
    if (value === sent.current.trim()) return;
    sent.current = value;
    setText(value);
  }, [value]);
  useEffect(() => {
    if (text === sent.current) return;
    const timer = setTimeout(() => {
      sent.current = text;
      search.current(text.trim());
    }, 250);
    return () => clearTimeout(timer);
  }, [text]);
  useShortcut({
    keys: "/",
    description: "Search",
    group: "Lists",
    run: () => input.current?.focus(),
  });
  return (
    <span
      className={cx(
        "flex w-full items-center gap-2.5",
        bare
          ? "h-full px-(--gutter,1rem) has-focus-visible:outline-2 has-focus-visible:-outline-offset-2 has-focus-visible:outline-focus"
          : "h-8 rounded-md border border-control bg-surface px-2.5 shadow-control transition-[border-color,box-shadow] duration-100 focus-within:border-focus focus-within:ring-3 focus-within:ring-focus-wash pointer-coarse:h-11",
      )}
    >
      <Search size={15} aria-hidden className="text-muted" />
      <input
        ref={input}
        type="search"
        aria-label={label}
        placeholder={label}
        value={text}
        className="peer h-full w-full min-w-0 bg-transparent outline-none pointer-coarse:text-[16px] [&::-webkit-search-cancel-button]:hidden"
        onChange={(event) => setText(event.currentTarget.value)}
        onKeyDown={(event) => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === "Enter") commit(text);
          if (event.key === "Escape") {
            if (text) commit("");
            else event.currentTarget.blur();
          }
        }}
      />
      <Kbd keys="/" className="peer-focus:hidden pointer-coarse:hidden" />
    </span>
  );
}

/** The foot of a list that has more rows. It tells who does not see them how many there are. */
export function LoadMore({
  shown,
  loading,
  onLoadMore,
}: {
  shown: number;
  loading: boolean;
  /** Absent when every row is on screen. */
  onLoadMore?: () => void;
}) {
  return (
    <div className="relative has-[button]:py-2">
      <span role="status" className="sr-only">{`${shown.toLocaleString("en-US")} shown`}</span>
      {onLoadMore ? (
        <Button
          size="sm"
          variant="ghost"
          className="-ml-2.5"
          loading={loading}
          onClick={onLoadMore}
        >
          Show more
        </Button>
      ) : null}
    </div>
  );
}

export interface Column<Row> {
  id: string;
  header: string;
  cell: (row: Row) => ReactNode;
  /** One quieter line under the cell. */
  detail?: (row: Row) => ReactNode;
  /** The quieter line while the table is narrow, which says what the columns that left said. */
  brief?: (row: Row) => ReactNode;
  width?: number;
  align?: "end";
  /** Leaves while the table is narrower than 600 px, whatever the width of the window. */
  wide?: boolean;
  /** Holds a button or a menu, which is never cut. */
  control?: boolean;
}

const WIDE = "@max-[599px]:hidden";

const BRIEF = "@min-[600px]:hidden";

const LINE = "font-normal text-muted text-sm";

const SKELETON = ["56%", "72%", "44%", "64%", "50%"];

/** Goes where the link of a row goes, when a click lands beside it. */
function followRow(event: MouseEvent<HTMLTableRowElement>) {
  if (event.defaultPrevented || event.button !== 0) return;
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  if ((event.target as Element).closest("a, button, input, select, label")) return;
  if (window.getSelection()?.toString()) return;
  event.currentTarget.querySelector<HTMLElement>("a[data-row]")?.click();
}

/**
 * Records in columns. A long text ends in an ellipsis and never makes a row
 * taller; pointing at it, or the Tab key, says the whole of it. A table narrower than 600 px, in a narrow window or a narrow panel,
 * keeps the columns a person acts on and says the rest in one quieter line.
 */
export function DataTable<Row>({
  label,
  columns,
  rows,
  rowKey,
  rowHref,
  navigation = false,
  loading,
  empty,
  footer,
}: {
  label: string;
  columns: Column<Row>[];
  rows: Row[];
  rowKey: (row: Row) => string;
  /** Makes each row a link: the first cell holds it, and a click anywhere on the row follows it. */
  rowHref?: (row: Row) => string;
  /** J and K move through the rows, which are then links: one table on a page. */
  navigation?: boolean;
  /** Shows rows that stand for the ones on their way. */
  loading?: boolean;
  /** What the frame says when there is no row. */
  empty?: ReactNode;
  footer?: ReactNode;
}) {
  const body = useRef<HTMLTableSectionElement>(null);
  useRowKeys(body, navigation);
  const waits = Boolean(loading) && rows.length === 0;
  const waited = useRef(waits);
  if (waits) waited.current = true;
  const motion = waits ? "late" : waited.current ? "arrive" : undefined;
  return (
    <div className="@container min-w-0">
      <div className={FRAME}>
        <table
          aria-label={label}
          aria-busy={waits || undefined}
          className="w-full table-fixed text-left"
        >
          <thead>
            <tr className="bg-sunken">
              {columns.map((column) => (
                <th
                  key={column.id}
                  scope="col"
                  style={{ width: column.width }}
                  className={cx(
                    "h-9 truncate px-3 font-medium text-muted text-xs first:pl-4 last:pr-4 @max-[599px]:h-0",
                    column.align === "end" && "text-right",
                    column.wide && WIDE,
                  )}
                >
                  <span className="@max-[599px]:sr-only">{column.header}</span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody ref={body} onKeyDown={onRowKeys} className={motion}>
            {waits
              ? SKELETON.map((width, n) => (
                  <tr key={width} className="border-line border-t @max-[599px]:first:border-t-0">
                    {columns.map((column, i) => (
                      <td
                        key={column.id}
                        className={cx("h-13 px-3 first:pl-4 last:pr-4", column.wide && WIDE)}
                      >
                        {column.control ? null : (
                          <Skeleton width={i === 0 ? width : SKELETON[(n + i) % SKELETON.length]} />
                        )}
                      </td>
                    ))}
                  </tr>
                ))
              : null}
            {rows.map((row) => {
              const href = rowHref?.(row);
              return (
                <tr
                  key={rowKey(row)}
                  onClick={href ? followRow : undefined}
                  className={cx(
                    "border-line border-t transition-colors duration-100 hover:bg-hover @max-[599px]:first:border-t-0",
                    href &&
                      "cursor-pointer outline-focus -outline-offset-2 has-[a[data-row]:focus-visible]:bg-hover has-[a[data-row]:focus-visible]:outline-2",
                  )}
                >
                  {columns.map((column, i) => {
                    const content = column.cell(row);
                    const detail = column.detail?.(row);
                    const brief = column.brief?.(row);
                    return (
                      <td
                        key={column.id}
                        className={cx(
                          "h-11 px-3 py-2 first:pl-4 last:pr-4",
                          i === 0 ? "font-medium text-ink" : "text-muted",
                          column.align === "end" && "text-right",
                          column.wide && WIDE,
                        )}
                      >
                        {column.control ? (
                          content
                        ) : (
                          <Cut>
                            {i === 0 && href ? (
                              <A data-row href={href} className="outline-none">
                                {content}
                              </A>
                            ) : (
                              content
                            )}
                          </Cut>
                        )}
                        {detail ? (
                          <div
                            className={cx(LINE, "[overflow-wrap:anywhere]", brief ? WIDE : null)}
                          >
                            {detail}
                          </div>
                        ) : null}
                        {brief ? <Cut className={cx(LINE, BRIEF)}>{brief}</Cut> : null}
                      </td>
                    );
                  })}
                </tr>
              );
            })}
            {!waits && rows.length === 0 && empty ? (
              <tr className="border-line border-t @max-[599px]:border-t-0">
                <td colSpan={columns.length} className="[--empty-pad:3rem]">
                  {empty}
                </td>
              </tr>
            ) : null}
          </tbody>
        </table>
        {footer ? <div className={FOOT}>{footer}</div> : null}
      </div>
    </div>
  );
}
