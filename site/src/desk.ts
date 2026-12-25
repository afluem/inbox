const vertex = `#version 300 es
layout(location = 0) in vec2 at;
uniform vec4 uPlace;
uniform vec4 uTurn;
uniform vec4 uView;
uniform vec2 uSize;
out vec2 vUv;
out vec2 vAt;
out vec3 vNormal;

vec3 turn(vec3 p) {
  float s = sin(uTurn.z), c = cos(uTurn.z);
  p.xy = vec2(c * p.x - s * p.y, s * p.x + c * p.y);
  s = sin(uTurn.x); c = cos(uTurn.x);
  p.yz = vec2(c * p.y - s * p.z, s * p.y + c * p.z);
  s = sin(uTurn.y); c = cos(uTurn.y);
  p.xz = vec2(c * p.x + s * p.z, c * p.z - s * p.x);
  return p;
}

void main() {
  vUv = vec2(at.x + 0.5, 0.5 - at.y);
  vAt = at * vec2(0.75, 1.0);
  vec3 p = vec3(vAt, 0.0);
  vec3 n = vec3(0.0, 0.0, 1.0);
  float bend = uTurn.w;
  if (abs(bend) > 0.001) {
    float a = bend * (p.y + 0.5);
    p = vec3(p.x, sin(a) / bend - 0.5, (1.0 - cos(a)) / bend);
    n = vec3(0.0, -sin(a), cos(a));
  }
  p = turn(p) + uPlace.xyz;
  vNormal = turn(n);
  float w = 1.0 - p.z / uView.w;
  vec2 pixel = uView.xy * w + p.xy * uView.z;
  gl_Position = vec4(pixel / uSize * 2.0 - w, 0.0, w);
}`;

const sheet = `#version 300 es
precision highp float;
in vec2 vUv;
in vec2 vAt;
in vec3 vNormal;
uniform sampler2D uText;
uniform sampler2D uInk;
uniform vec4 uCorner;
uniform vec3 uStamp;
uniform vec4 uLight;
uniform vec4 uShadow;
uniform vec4 uView;
uniform float uFade;
out vec4 color;

float box(vec2 p, vec2 size) {
  vec2 d = abs(p) - size;
  return length(max(d, 0.0)) + min(max(d.x, d.y), 0.0);
}

void main() {
  float edge = box(vAt, vec2(0.365, 0.49)) - 0.01;
  float soft = fwidth(edge);
  float cover = 1.0 - smoothstep(-soft, soft, edge);
  vec3 text = texture(uText, vUv, uLight.z).rgb;
  vec2 ink = (vUv - uCorner.xy) / (uCorner.zw * uStamp.x);
  vec2 left = vec2(clamp(ink.x + 0.5, 0.0, 1.0) * 0.5, ink.y + 0.5);
  float along = fract((atan(ink.y, ink.x) + 2.2166) / 6.2832);
  vec4 stamp = mix(texture(uInk, left), texture(uInk, left + vec2(0.5, 0.0)), smoothstep(0.0, 0.05, uStamp.z - along));
  stamp *= uStamp.y * step(abs(ink.x), 0.5) * step(abs(ink.y), 0.5);
  text = text * (1.0 - stamp.a) + stamp.rgb;
  float key = clamp(dot(normalize(vNormal), normalize(vec3(-0.45, 0.5, 0.95))), 0.0, 1.0);
  float above = max(gl_FragCoord.y - uLight.w, 0.0) / uView.z;
  float lamp = min(exp(-above * 3.6) * uLight.y, 1.0);
  float shade = 1.0 - uShadow.w * (1.0 - smoothstep(-0.12, 0.17, box(vAt - uShadow.xy, vec2(0.36, 0.48))));
  vec3 day = vec3(0.99, 0.975, 0.945) * min(pow(key, 1.2) * 1.12, 1.0) * uLight.x;
  vec3 glow = mix(vec3(0.95, 0.52, 0.08), vec3(1.0, 0.84, 0.52), uLight.x);
  vec3 light = mix(day, glow, lamp);
  float grain = fract(sin(dot(gl_FragCoord.xy, vec2(12.9898, 78.233))) * 43758.5453);
  vec3 lit = text * light * shade + (grain - 0.5) * 0.012;
  color = vec4(lit, 1.0) * cover * uFade;
}`;

const full = `#version 300 es
layout(location = 0) in vec2 at;
void main() { gl_Position = vec4(at * 2.0, 0.0, 1.0); }`;

const slit = `#version 300 es
precision highp float;
uniform vec4 uSlot;
uniform vec2 uGlow;
out vec4 color;
void main() {
  vec2 d = (gl_FragCoord.xy - uSlot.xy) / uSlot.z;
  float side = exp(-d.x * d.x * 1.5);
  float far = exp(-d.x * d.x * 0.35);
  float up = max(d.y, 0.0);
  float line = exp(-up * uSlot.z / (2.4 * uSlot.w)) * side;
  float halo = exp(-up * 5.0) * side * 0.42 + exp(-up * 1.7) * far * 0.12;
  float grain = fract(sin(dot(gl_FragCoord.xy, vec2(39.346, 11.135))) * 43758.5453);
  vec3 amber = vec3(1.0, 0.62, 0.13);
  vec3 lit = mix(amber, vec3(1.0, 0.93, 0.78), line * 0.8) * (line * 1.2 + halo) * uGlow.x;
  lit += amber * exp(-up * 9.0) * side * uGlow.y;
  color = vec4(max(lit + (grain - 0.5) * 0.014 * uGlow.x, 0.0), 0.0);
}`;

/** The seconds a letter takes to leave: the stamp lands, the brush draws, and the letter drops. */
const SEND = 1.3;
const REJECT = 0.8;

type Way = "queue" | "sent" | "rejected" | "gone";

interface Sheet {
  texture: WebGLTexture | null;
  way: Way;
  /** The place in the queue, which follows the real one a moment later. */
  place: number;
  speed: number;
  /** Seconds since it left the queue. */
  since: number;
  lean: number;
}

const clamp = (x: number) => Math.min(1, Math.max(0, x));
const smooth = (x: number) => x * x * (3 - 2 * x);
const mix = (a: number, b: number, t: number) => a + (b - a) * t;

/** The stamp before and after its circle is drawn, and its place on a sheet. */
export interface Stamp {
  ink: HTMLCanvasElement;
  x: number;
  y: number;
  size: number;
}

/** Where the front letter stands, in CSS pixels from the bottom left of the canvas. */
export interface Spot {
  x: number;
  y: number;
  height: number;
}

/** The letters that wait, in a queue over the slot through which they leave. */
export class Desk {
  slot = 0;
  still = false;
  private readonly gl: WebGL2RenderingContext;
  private readonly sheets: Sheet[] = [];
  private readonly programs: { sheet: WebGLProgram; slit: WebGLProgram };
  private readonly places = new Map<WebGLProgram, Map<string, WebGLUniformLocation | null>>();
  private readonly points: number;
  private spot: Spot = { x: 0, y: 0, height: 1 };
  private ratio = 1;
  private pointer = { x: 0, y: 0 };
  private look = { x: 0, y: 0 };
  private flash = 0;
  private last = 0;
  private frame = 0;
  private opened = 0;

  constructor(
    private readonly canvas: HTMLCanvasElement,
    pages: HTMLCanvasElement[],
    stamp: Stamp,
  ) {
    const gl = canvas.getContext("webgl2", {
      alpha: true,
      premultipliedAlpha: true,
      antialias: true,
    });
    if (!gl) throw new Error("no WebGL2");
    this.gl = gl;
    this.programs = { sheet: this.program(vertex, sheet), slit: this.program(full, slit) };
    this.points = this.grid();
    const sharp = gl.getExtension("EXT_texture_filter_anisotropic");
    const load = (picture: HTMLCanvasElement) => {
      const texture = gl.createTexture();
      gl.bindTexture(gl.TEXTURE_2D, texture);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, picture);
      gl.generateMipmap(gl.TEXTURE_2D);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
      if (sharp) gl.texParameterf(gl.TEXTURE_2D, sharp.TEXTURE_MAX_ANISOTROPY_EXT, 8);
      return texture;
    };
    gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, true);
    gl.activeTexture(gl.TEXTURE1);
    load(stamp.ink);
    gl.activeTexture(gl.TEXTURE0);
    gl.useProgram(this.programs.sheet);
    gl.uniform1i(this.at(this.programs.sheet, "uInk"), 1);
    const size = (stamp.size * 32) / 28;
    gl.uniform4f(this.at(this.programs.sheet, "uCorner"), stamp.x, stamp.y, size, size * 0.75);
    for (const [index, page] of pages.entries()) {
      this.sheets.push({
        texture: load(page),
        way: "queue",
        place: index + 5,
        speed: 0,
        since: 0,
        lean: Math.sin(index * 12.9) * 0.022,
      });
    }
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
  }

  /** The number of the letter at the front, or -1 when none waits. */
  get front(): number {
    return this.sheets.findIndex((s) => s.way === "queue");
  }

  send(): void {
    this.leave("sent");
  }

  reject(): void {
    this.leave("rejected");
  }

  restore(): void {
    for (const [index, s] of this.sheets.entries()) {
      Object.assign(s, { way: "queue", place: index + 5, speed: 0 });
    }
    this.draw();
  }

  point(x: number, y: number): void {
    this.pointer = { x, y };
  }

  place(spot: Spot): void {
    this.spot = spot;
    this.ratio = Math.min(devicePixelRatio, 2);
    const width = Math.round(this.canvas.clientWidth * this.ratio);
    const height = Math.round(this.canvas.clientHeight * this.ratio);
    if (this.canvas.width !== width || this.canvas.height !== height) {
      this.canvas.width = width;
      this.canvas.height = height;
    }
    this.draw();
  }

  start(): void {
    if (this.frame) return;
    this.last = performance.now();
    const next = (now: number) => {
      this.frame = requestAnimationFrame(next);
      this.step(Math.min((now - this.last) / 1000, 0.04), now / 1000);
      this.last = now;
    };
    this.frame = requestAnimationFrame(next);
  }

  stop(): void {
    cancelAnimationFrame(this.frame);
    this.frame = 0;
  }

  draw(): void {
    if (this.frame) return;
    if (this.still) {
      for (const [index, s] of this.queue().entries()) s.place = index;
      this.opened = 1;
    }
    this.paint(0);
  }

  private queue(): Sheet[] {
    return this.sheets.filter((s) => s.way === "queue");
  }

  private leave(way: "sent" | "rejected"): void {
    const s = this.sheets[this.front];
    if (!s) return;
    s.way = this.still ? "gone" : way;
    s.since = 0;
    this.draw();
  }

  private step(dt: number, now: number): void {
    this.opened = Math.min(1, this.opened + dt / 1.6);
    this.flash *= Math.exp(-dt * 3.2);
    this.look.x += (this.pointer.x - this.look.x) * (1 - Math.exp(-dt * 5));
    this.look.y += (this.pointer.y - this.look.y) * (1 - Math.exp(-dt * 5));
    const held = this.sheets.some((s) => s.way === "sent" && s.since < 0.4) ? 1 : 0;
    for (const [index, s] of this.queue().entries()) {
      const pull = 46 - Math.min(index, 4) * 5;
      s.speed += ((index + held - s.place) * pull - s.speed * 11.5) * dt;
      s.place += s.speed * dt;
    }
    for (const s of this.sheets) {
      if (s.way !== "sent" && s.way !== "rejected") continue;
      const before = s.since;
      s.since += dt;
      if (s.way === "sent" && before < 0.82 && s.since >= 0.82) this.flash = 1;
      if (s.since >= (s.way === "sent" ? SEND : REJECT)) s.way = "gone";
    }
    this.paint(now);
  }

  private pose(s: Sheet, now: number) {
    const q = Math.max(s.place, -0.4);
    const sway = Math.sin(now * 0.7 + s.lean * 90) * 0.006;
    const pose = {
      x: q * 0.115,
      y: q * 0.093 + sway * 0.6,
      z: -q * 0.36,
      pitch: -0.05 + this.look.y * 0.05,
      yaw: -0.3 + this.look.x * 0.09 + sway,
      roll: s.lean + 0.012,
      bend: 0.1 + Math.sin(now * 0.5 + s.lean * 50) * 0.02,
      light: mix(1, 0.44, clamp(q)) * Math.exp(-Math.max(q - 1, 0) * 0.42),
      fade: clamp((6.2 - q) * 0.7) * clamp(this.opened * 2),
      stamp: { size: 1, ink: 0, drawn: 0 },
    };
    if (s.way === "sent") {
      const land = clamp(s.since / 0.13);
      pose.stamp = {
        size: mix(1.7, 1, land * land),
        ink: clamp(land * 2),
        drawn: smooth(clamp((s.since - 0.12) / 0.42)),
      };
      const press = Math.sin(Math.PI * clamp((s.since - 0.1) / 0.24));
      pose.z -= press * 0.035;
      pose.pitch += press * 0.025;
      const lift = smooth(clamp((s.since - 0.34) / 0.34));
      const drop = clamp((s.since - 0.62) / (SEND - 0.62));
      pose.y += lift * 0.05 - drop * drop * 1.5;
      pose.z += lift * 0.06;
      pose.yaw = mix(pose.yaw, 0, lift);
      pose.pitch = mix(pose.pitch, 0, lift);
      pose.roll = mix(pose.roll, 0, lift);
      pose.bend = mix(pose.bend, 0, lift) - drop * (1 - drop) * 0.5;
    }
    if (s.way === "rejected") {
      const gone = clamp(s.since / REJECT);
      const t = smooth(gone);
      pose.y += t * 0.62;
      pose.x += t * 0.5;
      pose.z -= t * 2.1;
      pose.pitch -= t * 0.7;
      pose.roll -= t * 0.35;
      pose.bend += t * 0.9;
      pose.light *= 1 - t * 0.8;
      pose.fade *= 1 - clamp((gone - 0.45) / 0.55);
    }
    return pose;
  }

  private paint(now: number): void {
    const { gl, ratio, spot } = this;
    const width = this.canvas.width;
    const height = this.canvas.height;
    if (!width || !height) return;
    gl.viewport(0, 0, width, height);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    const scale = spot.height * ratio;
    const view = [spot.x * ratio, spot.y * ratio, scale, 4.2] as const;
    const slot = this.slot * ratio;
    const warm = smooth(clamp(this.opened * 1.6 - 0.6));
    const waits = this.front >= 0 ? 1 : 0.35;

    const slit = this.programs.slit;
    gl.useProgram(slit);
    gl.uniform4f(this.at(slit, "uSlot"), view[0], slot, scale * 0.62, ratio);
    gl.uniform2f(this.at(slit, "uGlow"), warm * waits, this.flash * 0.9);
    gl.drawArrays(gl.TRIANGLE_STRIP, this.points, 4);

    const program = this.programs.sheet;
    gl.useProgram(program);
    gl.uniform4f(this.at(program, "uView"), ...view);
    gl.uniform2f(this.at(program, "uSize"), width, height);
    const seen = this.sheets
      .filter((s) => s.way !== "gone")
      .map((s) => ({ s, pose: this.pose(s, now) }))
      .sort((a, b) => a.pose.z - b.pose.z);
    for (const [index, { s, pose }] of seen.entries()) {
      const over = seen[index + 1]?.pose;
      gl.bindTexture(gl.TEXTURE_2D, s.texture);
      gl.uniform4f(this.at(program, "uPlace"), pose.x, pose.y, pose.z, 0);
      gl.uniform4f(this.at(program, "uTurn"), pose.pitch, pose.yaw, pose.roll, pose.bend);
      gl.uniform4f(
        this.at(program, "uLight"),
        pose.light * mix(0.25, 1, warm),
        warm * (0.85 + this.flash * 0.8) * waits,
        clamp((s.place - 0.25) / 1.5) * 1.6 + Math.max(s.place - 1.5, 0) * 0.35,
        slot,
      );
      gl.uniform4f(
        this.at(program, "uShadow"),
        over ? over.x - pose.x - 0.02 : 0,
        over ? over.y - pose.y - 0.03 : 0,
        0,
        over ? 0.78 * over.fade : 0,
      );
      gl.uniform1f(this.at(program, "uFade"), pose.fade);
      gl.uniform3f(this.at(program, "uStamp"), pose.stamp.size, pose.stamp.ink, pose.stamp.drawn);
      gl.drawArrays(gl.TRIANGLES, 0, this.points);
    }
  }

  private at(program: WebGLProgram, name: string): WebGLUniformLocation | null {
    let names = this.places.get(program);
    if (!names) {
      names = new Map();
      this.places.set(program, names);
    }
    let place = names.get(name);
    if (place === undefined) {
      place = this.gl.getUniformLocation(program, name);
      names.set(name, place);
    }
    return place;
  }

  private program(vertexSource: string, fragmentSource: string): WebGLProgram {
    const { gl } = this;
    const program = gl.createProgram();
    for (const [kind, source] of [
      [gl.VERTEX_SHADER, vertexSource],
      [gl.FRAGMENT_SHADER, fragmentSource],
    ] as const) {
      const shader = gl.createShader(kind);
      if (!shader) throw new Error("no shader");
      gl.shaderSource(shader, source);
      gl.compileShader(shader);
      if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
        throw new Error(gl.getShaderInfoLog(shader) ?? "a shader does not compile");
      }
      gl.attachShader(program, shader);
    }
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
      throw new Error(gl.getProgramInfoLog(program) ?? "a program does not link");
    }
    return program;
  }

  /** A sheet in strips, so that it can bend, and four corners for the whole canvas. */
  private grid(): number {
    const { gl } = this;
    const rows = 28;
    const at: number[] = [];
    for (let row = 0; row < rows; row++) {
      const low = row / rows - 0.5;
      const high = (row + 1) / rows - 0.5;
      at.push(-0.5, low, 0.5, low, -0.5, high, -0.5, high, 0.5, low, 0.5, high);
    }
    const count = at.length / 2;
    at.push(-0.5, -0.5, 0.5, -0.5, -0.5, 0.5, 0.5, 0.5);
    gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(at), gl.STATIC_DRAW);
    gl.enableVertexAttribArray(0);
    gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
    return count;
  }
}
