import { readFileSync } from "node:fs";
import { join } from "node:path";

const read = (path: string) => readFileSync(join(import.meta.dirname, path), "utf8").trim();

/** Draws a path of the page that is already in it once more, for the size of the page. */
const again = (drawing: string, id: string, first: boolean) =>
  first
    ? drawing.replace("<path ", `<path id="${id}" `)
    : drawing.replace(/<path [^>]*\/>/, `<use href="#${id}"/>`);

/** The Afluem mark, with a brush that can draw its circle again. */
export function mark(index: number): string {
  const brush = `<mask id="brush-${index}" maskUnits="userSpaceOnUse" x="0" y="0" width="32" height="32"><circle cx="16" cy="16" r="7" pathLength="1" transform="rotate(-115 16 16)"/></mask>`;
  return again(read("public/icon.svg"), "afluem-stroke", index === 0)
    .replace("<svg ", '<svg class="mark" aria-hidden="true" ')
    .replace(/<(path|use) /, (tag) => `${brush}<g mask="url(#brush-${index})">${tag}`)
    .replace(/<\/svg>$/, "</g></svg>");
}

/** The name in the letters of the brand, as outlines, so that the page needs no font for it. */
export const name = (index: number) =>
  again(read("src/afluem.svg"), "afluem-name", index === 0).replace(
    "<svg ",
    '<svg class="name" aria-hidden="true" ',
  );
