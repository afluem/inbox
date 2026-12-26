import { Fragment, type ReactNode } from "react";
import { LINK, Tooltip } from "../kit/index.ts";

const HEADING = "font-medium text-ink [&:not(:first-child)]:mt-2";
const LIST = "flex flex-col gap-1.5 ps-6 marker:text-muted";
const CELL =
  "border-line border-b py-2 pe-6 text-start align-top last:pe-0 data-[side=center]:text-center data-[side=right]:text-end";

/** The elements that a message written in Markdown is made of, and how each looks here. */
const LOOK = {
  div: "flex flex-col gap-3.5",
  p: "",
  span: "",
  br: "",
  strong: "font-semibold",
  em: "italic",
  h1: `text-lg ${HEADING}`,
  h2: `text-read ${HEADING}`,
  h3: `text-base ${HEADING}`,
  ul: `list-disc ${LIST}`,
  ol: `list-decimal ${LIST}`,
  li: "[&>:not(:first-child)]:mt-1.5",
  blockquote: "flex flex-col gap-2 border-line-strong border-s-2 ps-3.5 text-muted",
  pre: "overflow-x-auto whitespace-pre-wrap rounded-md bg-sunken px-3.5 py-2.5 font-mono text-sm",
  code: "font-mono text-sm",
  hr: "border-line",
  table: "w-fit max-w-full border-collapse text-base",
  tbody: "",
  tr: "",
  th: `font-medium ${CELL}`,
  td: CELL,
} as const;

const OPENS = /^(https?:\/\/|mailto:|tel:)/i;

class Unknown extends Error {}

function drawn(node: Node, key: number): ReactNode {
  if (node.nodeType === Node.TEXT_NODE) return node.nodeValue;
  if (!(node instanceof Element)) throw new Unknown();
  const children = Array.from(node.childNodes, drawn);
  const Tag = node.localName as keyof typeof LOOK | "a";
  if (Tag === "a") {
    const href = node.getAttribute("href") ?? "";
    if (!OPENS.test(href)) throw new Unknown();
    return (
      <Tooltip key={key} label={href}>
        <a href={href} target="_blank" rel="noopener noreferrer nofollow" className={LINK}>
          {children}
        </a>
      </Tooltip>
    );
  }
  if (!Object.hasOwn(LOOK, Tag)) throw new Unknown();
  if (Tag === "br" || Tag === "hr") return <Tag key={key} className={LOOK[Tag] || undefined} />;
  if (Tag === "table" || Tag === "tbody" || Tag === "tr")
    return (
      <Tag key={key} className={LOOK[Tag] || undefined}>
        {children.filter((c) => typeof c !== "string" || c.trim())}
      </Tag>
    );
  const start = Tag === "ol" ? Number(node.getAttribute("start") ?? 1) : undefined;
  const side = (node as HTMLElement).style.textAlign || undefined;
  return (
    <Tag
      key={key}
      className={LOOK[Tag] || undefined}
      dir={node.getAttribute("dir") ?? undefined}
      {...(start ? { start } : {})}
      {...(side ? { "data-side": side } : {})}
    >
      {children}
    </Tag>
  );
}

/** The HTML of a message that the instance formatted, in the look of the console. It is undefined for a page with anything that Markdown does not write. */
export function formattedOf(page: string): ReactNode | undefined {
  const { body } = new DOMParser().parseFromString(page, "text/html");
  try {
    return <Fragment>{Array.from(body.childNodes, drawn)}</Fragment>;
  } catch (error) {
    if (error instanceof Unknown) return;
    throw error;
  }
}
