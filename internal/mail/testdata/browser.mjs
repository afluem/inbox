// Writes browser.json: random pages whose style sheets hide some of their
// words, each with the words that a person sees in Chrome.
// TestPagesAsABrowserShowsThem reads it. Run `just browser-pages`, with the path of Chrome in CHROME when
// it is not where macOS keeps it.
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const chrome = process.env.CHROME ?? "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const wanted = Number(process.argv[2] ?? 720);
let seed = Number(process.argv[3] ?? 1);

function random() {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
}

const pick = (list) => list[Math.floor(random() * list.length)];
const often = (odds) => random() < odds;
const times = (most, make) => Array.from({ length: 1 + Math.floor(random() * most) }, make);

const kinds = ["whole", "ragged", "jumbled", "odd", "strange"];
let words = 0;
const word = () => `w${words++}q `;
const classes = () => (often(0.45) ? ` class="${pick(["x", "y", "z", "x y"])}"` : "");
const open = (tag) => `<${tag}${classes()}>`;

function inline(depth, end) {
  const one = () => {
    if (depth === 0 || !often(0.4)) return word();
    const tag = pick(["span", "b", "i", "a", "em"]);
    return open(tag) + inline(tag === "a" ? 0 : depth - 1, end) + end(tag);
  };
  return times(2, one).join("") + (often(0.1) ? "<br>" : "");
}

function blocks(depth, end) {
  const inside = () => (depth > 0 && often(0.3) ? blocks(depth - 1, end) : inline(1, end));
  const one = () => {
    const tag = pick(["div", "p", "ul", "table", "h2", "section", "blockquote"]);
    if (tag === "ul") return `${open(tag)}${times(3, () => open("li") + inside() + (often(0.5) ? "</li>" : "")).join("")}</ul>`;
    if (tag === "table") {
      const row = () => `${open("tr")}${times(2, () => `${open("td")}${inside()}</td>`).join("")}</tr>`;
      return `${open(tag)}${times(3, row).join("")}</table>`;
    }
    if (tag === "p" || tag === "h2") return open(tag) + inline(2, end) + end(tag);
    return `${open(tag)}${depth > 0 ? blocks(depth - 1, end) : inline(1, end)}</${tag}>`;
  };
  return times(3, one).join("");
}

const common = "div p ul li h2 h3 section blockquote table tr td span b i a em center dl dt dd".split(" ");
// The odd tags keep an end tag inside them from ending what is around them.
const odd = "div p div p ul li h2 table tr td span b a dd button button marquee applet object select template form hgroup nobr".split(" ");

function jumble(steps, all) {
  const opened = [];
  let out = "";
  for (let i = 0; i < steps; i++) {
    const turn = random();
    if (turn < 0.5) {
      opened.push(pick(all));
      out += open(opened.at(-1));
    } else if (turn < 0.8 && opened.length > 0) {
      out += `</${often(0.75) ? opened.pop() : pick(all)}>`;
    } else out += word();
    if (often(0.35)) out += word();
  }
  return out + word();
}

const place = () => pick(["1", "2", "odd", "even", "n", "2n", "2n+1", "-n+2", "n+2", "3n-1", " 2n + 1 ", "-2n+3", "0n+1", "+3", "-n + 1"]);

function pseudo(depth) {
  const turn = random();
  if (depth > 0 && turn < 0.3) return `:has(${times(1.4, () => pick(["", "> ", "+ ", "~ "]) + selector(0, 2)).join(", ")})`;
  if (depth > 0 && turn < 0.42) return `${pick([":not(", ":is(", ":where("])}${selector(depth - 1, 1.5)})`;
  if (turn < 0.7) return `:${pick(["nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type"])}(${place()})`;
  return `:${pick(["first-child", "last-child", "only-child", "first-of-type", "last-of-type", "only-of-type"])}`;
}

function part(depth) {
  const tag = often(0.6) ? pick(["p", "div", "span", "li", "td", "tr", "b", "ul", "h2", "*", "i", "a"]) : "";
  return tag + (tag === "" || often(0.45) ? `.${pick(["x", "y", "z"])}` : "") + (often(0.6) ? pseudo(depth) : "");
}

const selector = (depth, most) => times(most, () => part(depth)).reduce((all, one) => all + pick([" ", " > ", " + ", " ~ "]) + one);
const declaration = () => `display:${often(0.35) ? "block" : "none"}${often(0.2) ? " !important" : ""}`;
const yes = ["@media screen", "@supports (display:grid)", "@supports (--a:b) and (display:block)"];
const no = ["@media print", "@supports not (display:flex)"];

function nested(depth) {
  const deeper = (odds) => (depth < 2 && often(odds) ? `;${nested(depth + 1)}${declaration()}` : "");
  if (often(0.2)) return `${pick([...yes, ...no])}{${declaration()}${deeper(0.5)}}`;
  const start = pick(["", "& ", "> ", "+ ", "~ ", "&", ".x &", "& > ", ":not(&) ", "&.y ", ":is(&, .z) > "]);
  return `${start}${selector(0, 1.4)}${often(0.15) ? ", &" : ""}{${declaration()}${deeper(0.3)}}`;
}

const rule = () => `${selector(1, 2.2)}{${times(3, () => (often(0.35) ? nested(1) : `${declaration()};`)).join("")}}`;

function statement() {
  const turn = random();
  if (turn < 0.2) return `@layer ${pick(["a", "b", "c", ""])}{${rule()}}`;
  if (turn < 0.3) return `@layer ${pick(["a, b", "c", "b, a", " c , a ", "b, , a", "a b, c"])};`;
  if (turn < 0.4) return `${pick([...yes, ...no])}{${rule()}}`;
  return rule();
}

// The strange pages have one text that a rule hides and another rule may
// show, or that a strange rule hides: rules, conditions and values that a
// browser may not take, or takes in a way of its own.
const split = (list) => list.split(" | ");
const soup = (list, most) => times(most, () => pick(list)).join(pick(["", " ", " "]));
const names = split(
  ":only-foo | :nth-foo(1) | :first-child() | :first-child | :lang | :lang(en) | :dir(ltr) | ::before() | ::slotted(p) | ::part(a) | :is() | :where() | :not() | :is(:zzz,p) | :is(::before,p) | :not(:zzz) | :not(::before) | :has(:zzz) | :has(::before) | :not(:has(i)) | :root | :link | :any-link | :checked | :empty | :host | :scope | :state(a) | :-webkit-any(p) | :-moz-any(p) | ::-webkit-foo | ::-moz-foo | :-webkit-foo | :matches(p) | :first-line | ::first-letter | :before | ::before:hover | ::before::after | :hover::before | :nth-child(1 of p) | :nth-child(1 of) | :enabled | :read-only | :read-write | :valid | :defined | :modal | :open | :popover-open | :autofill | :fullscreen | :muted | :user-valid | :current | :past | :blank | :target | :focus | :not(p,:zzz) | :not(p) | :not(.y) | :is(p,) | :is(,p) | :only-child | :nth-last-child(1) | ::highlight(a) | ::view-transition | ::cue | ::cue(p) | :: first-line | : first-child | :not | :is | :has | :NOT(.y) | :First-Child | :nth-child (1) | ::selection | ::backdrop | :root p",
);
const marks = split(
  "[class] | [class=x] | [class='x'] | [class~=x] | [class~ =x] | [class ~= x] | [class=1] | [class=x i] | [class=X i] | [class=X] | [class=x s] | [class=x t] | [class='X'i] | [ class ] | [class=] | [=x] | [*|class] | [|class] | [a|class] | [class|=x] | [class^=''] | [class*=x][class$=x] | [title=A] | [title='a' i i] | [lang=EN] | [lang=en] | [class == x] | [class!=x] | [class x] | [class=x,p] | [CLASS=x] | [title=a b]",
);
const wholes = split(
  "div > p | div > > p | > p | p > | div >> p | div || p | *|p | |p | a|p | .x.x | .x .x | #i | #I | .X | P | p.\\78 | .\\78  | p\\.x | p, | ,p | p,,p | p; | p! | &p | p& | & p | & | p/**/.x | p /**/ .x | :root p | html>body p | ..x | #1 | p#i.x[title] | p% | p::before,p | p:zzz,p | p~p | p+p | p + + p | body p | :root>p | @p | p$ | p.1x | p.-x | p.--x | p:: | p: | html:not(.a) p | * | ** | *p | p* | .x* | 'p' | (p) | p{} p | <!-- p | --> p",
);
const strange = () => {
  const turn = random();
  if (turn < 0.35) return `p:nth-child(${soup(["n", "1", "2", "+", "-", "+1", "-1", "2n", "n+1", "-n", "n-", "n-1", " ", "/**/", "odd", "even", "2.0", "1e0", "N", "+n", "0", "of p", "o", "dd", "+ 2", "-0"], 3)})`;
  if (turn < 0.65) return `p${pick(names)}`;
  return turn < 0.8 ? `p${pick(marks)}` : pick(wholes);
};
const queries = split(
  "(min-width:1px) | (max-width:1px) | (min-width:1px) | and | or | not | and | screen | all | only | , | (new:1) | (new) | ((min-width:1px)) | (not (max-width:1px)) | print | (width>1px) | (1px<width<9000px) | (1px<width>1px) | (width=1px) | (color) | (monochrome) | (min-width) | (min-width:) | (min-width:1) | (min-width:-1px) | (min-width:calc(1px)) | () | (-webkit-foo) | (min-width:1px and) | layer | tv | (orientation:foo)",
);
const abilities = split(
  "(display:grid) | (display:grid) | (display:foo) | not | and | or | and | not (display:foo) | selector(p) | selector(:zzz) | selector(p:zzz) | (--a:b) | (foo) | (foo:bar) | ((display:grid)) | (not (display:foo)) | () | foo(p) | (display:) | (color:red) and (color:blue) | (display:grid !important) | , | display:grid",
);
const condition = () => {
  const turn = random();
  if (turn < 0.45) return `@media ${soup(queries, 4)}`;
  if (turn < 0.75) return `@supports ${soup(abilities, 3)}`;
  return pick(split("@layer a | @layer | @layer a.b | @layer 1 | @layer a, b | @scope (div) | @scope | @scope (div) to (p) | @container (min-width:1px) | @container | @starting-style | @foo | @media | @supports | @document url() | @-moz-document url-prefix() | @when media(all) | @else | @page | @layer initial | @view-transition | @position-try --a"));
};
const settings = [
  ["display:none", "display:", split("block | BLOCK | none | block flow | flow block | block block | inline none | block ! important | block !importan | block!important foo | var(--a) | var(--a,block) | var(--a,none) | var(--b) | var(--b,none) | var(--c) | var( --b ) | var(b) | var(--b | env(a,block) | attr(title) | revert | revert-layer | initial | unset | inherit | flow-root list-item | grid-lanes | ruby | math | -webkit-box | -moz-box | table-foo | run-in | block; | block/**/ | /**/ | 'block' | bl\\6fck | block{} | inline-block | inline flow-root | contents | list-item | if(else:block) | toggle(block)")],
  ["color:#fff", "color:", split("#222 | #2222 | #22 | #22222 | 222 | #ggg | black | blak | rgb(0,0,0) | rgb(0 0 0) | rgb(0,0) | rgb(0 0,0) | rgb(0,0,0,0) | rgb(0 0 0/0) | rgb(0 0 0 0) | rgba(0,0,0,.01) | rgb(0%,0,0) | rgb(0%,0%,0%) | rgb(none 0 0) | rgb(none,0,0) | hsl(0,0%,0%) | hsl(0,0,0) | hsl(0 0 0) | hsl(0deg 0% 0%) | hsl(0%,0%,0%) | hsl(0px,0%,0%) | color(srgb 0 0 0) | color(srgb 1 1 1) | color(foo 0 0 0) | lab(0 0 0) | lab(100% 0 0) | oklch(1 0 0) | color-mix(in srgb,#000,#000) | color-mix(#000,#000) | light-dark(#000,#fff) | light-dark(#fff,#000) | light-dark(#000) | currentcolor | transparent | inherit | initial | unset | revert | var(--a) | var(--b) | var(--a,#000) | canvastext | canvas | white | #fffffe | rgb(from #000 r g b) | device-cmyk(0 0 0 1) | black black | #000 !important | activetext | rgb(calc(0),0,0) | rgb(0,0,0,) | RGB(0,0,0) | rgb (0,0,0)")],
  ["font-size:0", "font-size:", split("14px | 14 | 14 px | 0 | -1px | 1px | 1e1px | 1e-1px | .1px | 14.px | medium | larger | smaller | larg | 100% | 1em | 0% | calc(14px) | calc(14px - 14px) | calc(14px-14px) | calc(14px -14px) | calc(1) | calc(14px*0) | calc(14px * 1px) | calc(1px + 1) | min(14px,0px) | max(14px,0px) | max(14px 0px) | clamp(0px,14px,0px) | clamp(14px,0px,20px) | calc(1vw - 100vw) | max() | inherit | initial | unset | revert | math | 14foo | 1cqw | sqrt(4) | calc(sqrt(196) * 1px) | round(14px,1px) | abs(-14px) | calc(14px + ) | calc() | calc((14px)) | -webkit-calc(14px) | 14px 14px | var(--b)")],
  ["font-size:0", "font:", split("14px Arial | 14px | zzz 14px Arial | bold 14px Arial | 14px/1 Arial | 14px/ Arial | 14px / 1 Arial | 14px/1px/1px Arial | Arial 14px | bold bold bold 14px Arial | 14px Arial, | 14px ,Arial | 14px 'Arial' | 14px 'Arial' b | 14px 1a | menu | menu Arial | 100 14px Arial | 0 14px Arial | 1001 14px Arial | normal normal normal normal 14px a | normal normal normal normal normal 14px a | italic bold small-caps 14px a | italic oblique 14px a | italic 0px a | 14px serif bold | larger a | large a | 14px inherit | inherit 14px a | 14px a !important | 100% a | 0 a | 1px a | calc(14px) a | var(--b) a | oblique 10deg 14px a | 14 a")],
  ["opacity:0", "opacity:", split("1 | 1% | 100% | 0.05 | 5% | 5 | -1 | 1px | none | calc(1) | calc(1 - 1) | calc(100% - 99%) | calc(1px) | initial | inherit | unset | min(1,0) | max(1,0) | +1 | 1 1 | 1.0 | 1e0 | 1e-9 | auto | revert | var(--b)")],
  ["visibility:hidden", "visibility:", split("visible | hidden | collapse | show | initial | inherit | unset | revert | visible visible | VISIBLE | none | auto | var(--b,visible) | var(--b)")],
  ["max-height:0;overflow:hidden", "max-height:", split("none | auto | 100px | 100 | -1px | 0 | 0px | 0% | 100% | 1px | calc(1px - 1px) | calc(100px) | calc(1px - 100px) | calc(1px + 1) | initial | inherit | unset | min(0px,9px) | max-content | min-content | fit-content | fit-content(9px) | stretch | 1e-9px | 99foo | revert | 1em 1em | var(--b,none)")],
  ["height:0;overflow:hidden", "height:", split("auto | none | 100px | 100 | -1px | 0 | 0px | 0% | 100% | calc(1px - 1px) | calc(100px) | calc(0px) | calc(1px - 100px) | initial | unset | max-content | fit-content | stretch | 1e-9px | 99foo | revert | calc-size(auto,0px) | anchor-size(height)")],
  ["text-indent:-9999px", "text-indent:", split("0 | 1 | 0px | -9999 | -9999px | -9999PX | -99em | -999% | auto | none | calc(1px - 9999px) | 0 hanging | hanging 0 | 0 foo | initial | inherit | unset | revert | -9999px hanging | 9999px")],
  ["color:#fff;background:#000;background:#fff", "background:", split("#000 | #000 none | none #000 | none | #000 #000 | #000,#000 | none,#000 | #000,none | url(data:,) | url(data:,) #000 | url(data:,) url(data:,) #000 | left #000 | left left #000 | left top right #000 | #000 left/cover | #000 /cover | #000 cover | #000 left / cover | #000 0 0 | #000 1 1 | #000 foo | foo #000 | #00 | black | linear-gradient(#000,#000) | linear-gradient(#000) | linear-gradient(#000 #000) | linear-gradient(#fff,#fff) | linear-gradient() | repeat #000 | repeat repeat repeat #000 | repeat-x repeat-y #000 | fixed #000 | fixed scroll #000 | border-box #000 | border-box border-box #000 | border-box border-box border-box #000 | text #000 | inherit #000 | initial | unset | inherit | transparent | rgb(0 0 0) | rgb(0 0) | #000 !important | var(--b) | var(--b,#000) | url(data:,),#000 | #000 url(data:,), | image-set('a' 1x) #000 | calc(1px) #000 | calc(1) #000 | 1px 1px 1px #000")],
  ["color:#fff;background:#fff", "background-color:", split("#000 | #000 none | none | #0000 | #00 | black | transparent | inherit | initial | rgb(0,0,0) | rgb(0,0) | url(data:,) | color(srgb 0 0 0) | light-dark(#000,#000) | currentcolor | #000 #000 | var(--b,#000)")],
];

function strangePage() {
  const [hide, name, values] = pick(settings);
  const show = name + { "color:": "#222", "font-size:": "14px", "font:": "14px Arial", "opacity:": "1", "visibility:": "visible", "max-height:": "none", "height:": "auto", "text-indent:": "0", "background:": "#000", "background-color:": "#000", "display:": "block" }[name];
  const set = `:root{--a:${pick(values)};--c:initial}`;
  const between = () => (often(0.5) ? strange() : ".x");
  const loud = often(0.15) ? "!important" : "";
  const [sheet, style] = pick([
    () => [`.x{${hide}} ${strange()}{${show}!important}`],
    () => [`${strange()}{${hide}}`],
    () => [`.x{${hide}} ${condition()}{.x{${show}}}`],
    () => [`${condition()}{.x{${hide}}}`],
    () => [`.x{${hide}} ${condition()}{${between()}{${show}!important}}`],
    () => [`${set}.x{${hide}} .x{${name}${pick(values)}${loud}}`],
    () => [`${set}.x{${name}${pick(values)}}`],
    () => [`${set}.x{${hide}}`, name + pick(values)],
    () => [`${set}.x{${name}${pick(values)}!important}`, hide],
    () => [`.x{${hide}} body{${strange()}{${show}}}`],
    () => [`.x{${hide}} div{${show};${strange()}{${show}}}`],
    () => [`${pick(["", "@layer b,a;", "@layer a;", "@layer a,,b;", "@layer c{@layer a{}}", "@starting-style{@layer b{}}", "@media (new:1){@layer b{}}", "@layer b.a,a;"])}@layer a{.x{${hide}${loud}}} @layer b{.x{${show}${loud}}}`],
    () => [`@layer a{.x{${hide}}} @layer b{.x{${show}}} ${between()}{${name}${pick(["revert-layer", "revert", "unset", "inherit"])}}`],
    () => [`${condition()}{${condition()}{.x{${hide}}}}`],
  ])();
  return `<style>${sheet}</style><body><div class="y">${word()}<p class="x" id="i" title="a" lang="en"${style ? ` style="${style}"` : ""}>${word()}</p></div><p>${word()}</p>`;
}

function page(i) {
  words = 0;
  const kind = kinds[i % kinds.length];
  if (kind === "strange") return { kind, html: `<!DOCTYPE html>${strangePage()}` };
  const whole = (tag) => `</${tag}>`;
  const ragged = (tag) => (often(0.12) ? "" : `</${tag}>`);
  const tags = { jumbled: common, odd }[kind];
  const body = tags ? jumble(6 + Math.floor(random() * 14), tags) : blocks(0, kind === "whole" ? whole : ragged);
  return { kind, html: `<!DOCTYPE html><style>${times(3, statement).join("")}</style><body>${body}` };
}

function look(pages) {
  const light = (color) => {
    const [r, g, b] = color.map((c) => (c / 255 <= 0.04045 ? c / 255 / 12.92 : ((c / 255 + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const pen = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  const paint = (...colors) => {
    for (const color of ["#fff", ...colors]) {
      pen.fillStyle = color;
      pen.fillRect(0, 0, 1, 1);
    }
    return light([...pen.getImageData(0, 0, 1, 1).data].slice(0, 3));
  };
  const seen = (text, style) => {
    const own = style(text.parentElement);
    const under = [];
    let clear = 1;
    for (let at = text.parentElement; at; at = at.parentElement) {
      const one = style(at);
      if (one.overflow === "hidden" && at.getBoundingClientRect().height < 2) return false;
      clear *= Number(one.opacity);
      if (one.backgroundImage.includes("url(") || one.backgroundImage.includes("image-set")) return true;
      if (one.backgroundImage.includes("gradient")) under.unshift(one.backgroundImage.match(/rgba?\([^)]*\)/)?.[0] ?? "#fff");
      under.unshift(one.backgroundColor);
    }
    if (own.visibility !== "visible" || clear < 0.1 || Number.parseFloat(own.fontSize) < 2 || Number.parseFloat(own.textIndent) <= -100) return false;
    const [ink, ground] = [paint(...under, own.color), paint(...under)];
    return (Math.max(ink, ground) + 0.05) / (Math.min(ink, ground) + 0.05) >= 1.2;
  };
  const shown = pages.map(({ kind, html }) => {
    const frame = document.body.appendChild(document.createElement("iframe"));
    frame.style.cssText = "width:1280px;height:800px";
    const style = (at) => frame.contentWindow.getComputedStyle(at);
    const inside = frame.contentDocument;
    inside.open();
    inside.write(html);
    inside.close();
    const words = [];
    const texts = inside.createTreeWalker(inside.body, NodeFilter.SHOW_TEXT);
    while (texts.nextNode()) {
      let at = texts.currentNode.parentElement;
      while (at && style(at).display !== "none") at = at.parentElement;
      if (!at && (kind !== "strange" || seen(texts.currentNode, style))) words.push(...(texts.currentNode.data.match(/w\d+q/g) ?? []));
    }
    frame.remove();
    return words;
  });
  document.body.innerHTML = `<pre>${JSON.stringify(shown)}</pre>`;
}

const pages = Array.from({ length: wanted * 12 }, (_, i) => page(i));
const dir = mkdtempSync(join(tmpdir(), "browser-pages-"));
try {
  const file = join(dir, "pages.html");
  const data = encodeURIComponent(JSON.stringify(pages)).replaceAll("'", "%27");
  writeFileSync(file, `<!DOCTYPE html><body><script>(${look})(JSON.parse(decodeURIComponent('${data}')))</script>`);
  const flags = ["--headless=new", "--disable-gpu", `--user-data-dir=${join(dir, "profile")}`, "--virtual-time-budget=60000", "--dump-dom"];
  const dom = execFileSync(chrome, [...flags, pathToFileURL(file).href], { encoding: "utf8", maxBuffer: 1 << 28, stdio: ["ignore", "pipe", "ignore"] });
  const list = JSON.parse(dom.slice(dom.indexOf("<pre>") + 5, dom.indexOf("</pre>")));
  const left = {};
  const kept = pages
    .map((one, i) => ({ ...one, shown: list[i].join(" ") }))
    .filter(({ kind, html, shown }) => kind === "strange" || (shown !== "" && shown.split(" ").length < html.match(/w\d+q/g).length))
    .filter(({ kind }) => (left[kind] = (left[kind] ?? wanted / kinds.length) - 1) >= 0);
  writeFileSync(process.argv[4] ?? new URL("browser.json", import.meta.url), `[\n${kept.map((one) => JSON.stringify(one)).join(",\n")}\n]\n`);
  console.log(`${kept.length} pages`);
} finally {
  rmSync(dir, { recursive: true, force: true });
}
