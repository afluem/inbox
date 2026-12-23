import { useId } from "react";
import { cx } from "./cx.ts";
import { BOX, DRAWINGS, type Drawing, MASK } from "./drawings.ts";

export type PageIconName = keyof typeof DRAWINGS;

/** The icon of a page, one brush stroke. In a link or an option the brush draws it again while it is pointed at or has the focus. */
export function PageIcon({
  name,
  size = 18,
  className,
}: {
  name: PageIconName;
  size?: number;
  className?: string;
}) {
  const mask = useId();
  const drawing: Drawing = DRAWINGS[name];
  return (
    <svg
      viewBox={BOX}
      width={size}
      height={size}
      fill="currentColor"
      aria-hidden="true"
      data-icon={name}
      className={cx("page-icon", className)}
    >
      <mask id={mask} maskUnits="userSpaceOnUse" x="0" y="0" width="24" height="24">
        <path data-brush d={drawing.trace} pathLength={1} strokeWidth={MASK} />
      </mask>
      <path d={drawing.d} mask={`url(#${mask})`} />
      {drawing.dot ? (
        <circle data-dot cx={drawing.dot[0]} cy={drawing.dot[1]} r={drawing.dot[2]} />
      ) : null}
    </svg>
  );
}
