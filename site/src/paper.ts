import type { Letter } from "./letters.ts";

const width = 1024;
const height = 1366;
const margin = 92;
const ink = "#1b1a17";
const quiet = "#77736b";
const sheet = "#fbf9f4";

/** Where the stamp goes, in the corner of a sheet. */
export const corner = { x: (width - margin - 75) / width, y: 121 / height, size: 150 / width };

function lines(ctx: CanvasRenderingContext2D, text: string, room: number): string[] {
  const out: string[] = [];
  let line = "";
  for (const word of text.split(" ")) {
    const longer = line ? `${line} ${word}` : word;
    if (line && ctx.measureText(longer).width > room) {
      out.push(line);
      line = word;
    } else {
      line = longer;
    }
  }
  return [...out, line];
}

const spot = (size: number) =>
  [corner.x * width - size / 2, corner.y * height - size / 2, size, size] as const;

/** Leaves the place of the stamp empty: nobody has approved the letter. */
export function clear(page: HTMLCanvasElement): void {
  const ctx = page.getContext("2d");
  if (!ctx) return;
  ctx.fillStyle = sheet;
  ctx.fillRect(...spot(172));
  ctx.strokeStyle = "#c9c3b4";
  ctx.lineWidth = 2.5;
  ctx.setLineDash([10, 8]);
  ctx.beginPath();
  ctx.roundRect(...spot(146), 18);
  ctx.stroke();
}

/** Puts the stamp on a letter that a person sent. */
export function stamp(page: HTMLCanvasElement, ink: HTMLCanvasElement): void {
  const side = ink.height;
  page.getContext("2d")?.drawImage(ink, side, 0, side, side, ...spot((150 * 32) / 28));
}

/** Draws a letter on a sheet of paper, for the desk. */
export function paper(letter: Letter): HTMLCanvasElement {
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext("2d");
  if (!ctx) return canvas;
  ctx.fillStyle = sheet;
  ctx.fillRect(0, 0, width, height);
  clear(canvas);
  ctx.textBaseline = "alphabetic";
  const room = width - margin * 2;

  const field = (label: string, value: string, y: number) => {
    ctx.font = '400 25px "Geist Variable"';
    ctx.fillStyle = quiet;
    ctx.fillText(label, margin, y);
    ctx.fillStyle = ink;
    let shown = value;
    while (ctx.measureText(shown).width > room - 320) shown = `${shown.slice(0, -2).trimEnd()}…`;
    ctx.fillText(shown, margin + 120, y);
  };
  field("From", letter.from, 114);
  field("To", letter.dir ? letter.to : `${letter.name}  ${letter.to}`, 160);
  ctx.fillStyle = "#e4e0d6";
  ctx.fillRect(margin, 222, room, 2);

  const start = letter.dir === "rtl" ? width - margin : margin;
  ctx.direction = letter.dir ?? "ltr";
  ctx.textAlign = "start";
  ctx.fillStyle = ink;
  ctx.font = '560 41px "Geist Variable"';
  let y = 294;
  for (const line of lines(ctx, letter.subject, room)) {
    ctx.fillText(line, start, y);
    y += 50;
  }
  y += 34;
  ctx.font = letter.dir
    ? '400 37px "Newsreader Variable", "Geeza Pro", serif'
    : '400 36px "Newsreader Variable"';
  for (const paragraph of letter.text.split("\n\n")) {
    for (const line of lines(ctx, paragraph, room)) {
      ctx.fillText(line, start, y);
      y += 51;
    }
    y += 28;
  }
  return canvas;
}
