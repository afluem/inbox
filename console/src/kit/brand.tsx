import { useId } from "react";
import { cx } from "./cx.ts";
import { MARK, MASK } from "./drawings.ts";

/** The mark of Afluem. It is printed ink, with the same colors in every theme. In a link the brush draws its circle again while it is pointed at or has the focus. */
export function Mark({ size = 26, draws }: { size?: number; draws?: boolean }) {
  const mask = useId();
  return (
    <svg
      viewBox="0 0 32 32"
      width={size}
      height={size}
      aria-hidden="true"
      data-draws={draws || undefined}
      className="page-icon"
    >
      <rect
        x="2"
        y="2"
        width="28"
        height="28"
        rx="3.5"
        strokeWidth="0.6"
        className="fill-stamp-paper stroke-stamp-edge"
      />
      <rect x="5" y="5" width="22" height="22" rx="1.8" className="fill-stamp-face" />
      <mask id={mask} maskUnits="userSpaceOnUse" x="0" y="0" width="32" height="32">
        <circle
          data-brush
          cx="16"
          cy="16"
          r="7"
          pathLength={1}
          strokeWidth={MASK}
          transform="rotate(-115 16 16)"
        />
      </mask>
      <path d={MARK.circle} mask={`url(#${mask})`} className="fill-stamp-paper" />
    </svg>
  );
}

/** The mark with the name of Afluem and the name of the product, for a page outside the console. */
export function Logo({ className }: { className?: string }) {
  return (
    <div className={cx("-ml-0.5 flex items-center", className)}>
      <Mark size={32} draws />
      <svg
        viewBox="0 -83 298 100"
        role="img"
        aria-label="Afluem"
        className="ml-1.5 h-[25px] fill-current"
      >
        <path d={MARK.name} />
      </svg>
      <span className="ml-3 border-line-strong border-l pl-3 font-medium text-lg">Inbox</span>
    </div>
  );
}
