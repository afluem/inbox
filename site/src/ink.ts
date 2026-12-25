import { find } from "./find.ts";

const side = 320;

async function picture(svg: SVGElement): Promise<HTMLImageElement> {
  const image = new Image(side, side);
  image.src = `data:image/svg+xml,${encodeURIComponent(new XMLSerializer().serializeToString(svg))}`;
  await image.decode();
  return image;
}

/** The stamp in two pictures, side by side: before and after the brush draws its circle. */
export async function ink(): Promise<HTMLCanvasElement> {
  const drawn = find<SVGElement>(".mark").cloneNode(true) as SVGElement;
  drawn.setAttribute("width", String(side));
  drawn.setAttribute("height", String(side));
  find("[mask]", drawn).removeAttribute("mask");
  find("mask", drawn).remove();
  const empty = drawn.cloneNode(true) as SVGElement;
  find("path", empty).remove();

  const canvas = document.createElement("canvas");
  canvas.width = side * 2;
  canvas.height = side;
  const ctx = canvas.getContext("2d");
  for (const [index, image] of (await Promise.all([empty, drawn].map(picture))).entries()) {
    ctx?.drawImage(image, index * side, 0, side, side);
  }
  return canvas;
}
