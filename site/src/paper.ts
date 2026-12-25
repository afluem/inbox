import type { Letter } from "./letters.ts";

const width = 1024;
const height = 1366;
const margin = 92;
const ink = "#1b1a17";
const quiet = "#77736b";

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

/** Draws a letter on a sheet of paper, for the desk. */
export function paper(letter: Letter): HTMLCanvasElement {
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext("2d");
  if (!ctx) return canvas;
  ctx.fillStyle = "#fbf9f4";
  ctx.fillRect(0, 0, width, height);
  ctx.textBaseline = "alphabetic";
  const room = width - margin * 2;

  const field = (label: string, value: string, y: number) => {
    ctx.font = '400 25px "Geist Variable"';
    ctx.fillStyle = quiet;
    ctx.fillText(label, margin, y);
    ctx.fillStyle = ink;
    let shown = value;
    while (ctx.measureText(shown).width > room - 120) shown = `${shown.slice(0, -2).trimEnd()}…`;
    ctx.fillText(shown, margin + 120, y);
  };
  field("From", letter.from, 118);
  field("To", letter.dir ? letter.to : `${letter.name}  ${letter.to}`, 164);
  ctx.fillStyle = "#e4e0d6";
  ctx.fillRect(margin, 204, room, 2);

  const start = letter.dir === "rtl" ? width - margin : margin;
  ctx.direction = letter.dir ?? "ltr";
  ctx.textAlign = "start";
  ctx.fillStyle = ink;
  ctx.font = '560 41px "Geist Variable"';
  let y = 276;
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
