import { Link } from "@tanstack/react-router";
import type { ComponentProps } from "react";
import { splitHref } from "../paths.ts";

/** A link to a page of the console, which opens without loading the console again. */
export function A({ href, ...rest }: Omit<ComponentProps<"a">, "href"> & { href: string }) {
  return (
    <Link {...splitHref(href)} activeOptions={{ exact: true, includeSearch: true }} {...rest} />
  );
}

/** The look of a link inside a text. */
export const LINK =
  "text-ink underline decoration-line-strong underline-offset-3 hover:decoration-ink";
