import { CircleAlert, CircleCheck, CircleDashed, CircleX, Clock } from "lucide-react";
import type { ReactNode } from "react";
import { cx } from "./cx.ts";

export type StatusKind = "ok" | "warn" | "fail" | "info" | "unknown" | "declined";

const ICON = {
  ok: [CircleCheck, "text-ok"],
  warn: [CircleAlert, "text-warn"],
  fail: [CircleX, "text-fail"],
  info: [Clock, "text-info"],
  unknown: [CircleDashed, "text-faint"],
  declined: [CircleX, "text-muted"],
} as const;

export function StatusIcon({
  status,
  size = 14,
  className,
}: {
  status: StatusKind;
  size?: number;
  className?: string;
}) {
  const [Icon, color] = ICON[status];
  return <Icon size={size} aria-hidden className={cx(color, className)} />;
}

/** An icon and a word, never color alone. */
export function Status({ status, children }: { status: StatusKind; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5 whitespace-nowrap align-middle text-muted text-sm">
      <StatusIcon status={status} />
      {children}
    </span>
  );
}
