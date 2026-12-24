import { cx } from "./cx.ts";

/** Stands where a line of text will be while it loads. */
export function Skeleton({ width, className }: { width?: number | string; className?: string }) {
  return (
    <span
      aria-hidden
      style={{ width }}
      className={cx("skeleton inline-block h-3 max-w-full align-middle", className)}
    />
  );
}
