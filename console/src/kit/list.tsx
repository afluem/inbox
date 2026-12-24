import { ChevronRight, Search } from "lucide-react";
import {
  Fragment,
  type KeyboardEvent,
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
    <div>
      <ul ref={list} aria-label={label} onKeyDown={onRowKeys} className="border-line border-t">
        {rows.map((row) => (
          <li key={row.id} className="border-line border-b">
            <A
              data-row
              href={row.href}
              className="group -mx-3 flex min-h-13 items-center gap-4 rounded-md px-3 py-2.5 transition-colors duration-100 hover:bg-hover"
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
                className="text-faint transition-transform duration-100 group-hover:translate-x-0.5 motion-reduce:transition-none"
              />
            </A>
          </li>
        ))}
      </ul>
      {footer}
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
    <ul className="border-line border-t">
      {items.map((item) => (
        <li key={item.id} className="flex min-h-12 items-center gap-3 border-line border-b py-2.5">
          {item.lead ? <span className="shrink-0 text-muted">{item.lead}</span> : null}
          <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
            <div>{item.title}</div>
            {item.detail ? <p className="text-muted text-sm">{item.detail}</p> : null}
          </div>
          {item.end}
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
          ? "h-full px-(--gutter,1rem)"
          : "h-9 rounded-md border border-line-strong bg-surface px-3 focus-within:border-focus focus-within:outline-1 focus-within:outline-focus pointer-coarse:h-11",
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

/** The foot of a list that has more rows. */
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
    <div className="flex items-center justify-between gap-3 py-3 text-muted text-sm">
      <span role="status">{`${shown.toLocaleString("en-US")} shown`}</span>
      {onLoadMore ? (
        <Button size="sm" loading={loading} onClick={onLoadMore}>
          Load more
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
  width?: number;
  align?: "end";
}

export function DataTable<Row>({
  label,
  columns,
  rows,
  rowKey,
  footer,
}: {
  label: string;
  columns: Column<Row>[];
  rows: Row[];
  rowKey: (row: Row) => string;
  footer?: ReactNode;
}) {
  return (
    <div>
      <table aria-label={label} className="w-full table-fixed text-left">
        <thead>
          <tr className="border-line border-b">
            {columns.map((column) => (
              <th
                key={column.id}
                scope="col"
                style={{ width: column.width }}
                className={cx(
                  "h-9 pr-4 font-normal text-muted text-sm last:pr-0",
                  column.align === "end" && "text-right",
                )}
              >
                {column.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={rowKey(row)} className="border-line border-b">
              {columns.map((column, i) => {
                const detail = column.detail?.(row);
                return (
                  <td
                    key={column.id}
                    className={cx(
                      "h-13 py-2.5 pr-4 [overflow-wrap:anywhere] last:pr-0",
                      i === 0 ? "font-medium" : "text-muted",
                      column.align === "end" && "text-right",
                    )}
                  >
                    {column.cell(row)}
                    {detail ? (
                      <Fragment>
                        <br />
                        <span className="font-normal text-muted text-sm">{detail}</span>
                      </Fragment>
                    ) : null}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
      {footer}
    </div>
  );
}
