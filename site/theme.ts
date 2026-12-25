import { readFileSync } from "node:fs";
import { join } from "node:path";

const css = readFileSync(join(import.meta.dirname, "../console/src/kit/theme.css"), "utf8");
const tokens = css.match(/^@theme \{\n([\s\S]*?)\n\}/m)?.[1];
const ground = tokens?.match(/--color-ground: light-dark\((#\w+), (#\w+)\)/);
if (!tokens || !ground) throw new Error("console/src/kit/theme.css has no theme for the page");

/** The colors, fonts and corners of the console, so that the page has no others. */
export const theme = `<style>:root {\n${tokens.replaceAll(/^.*: initial;\n/gm, "")}\n}</style>`;
export const [, light = "", dark = ""] = ground;
