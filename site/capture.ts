import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { type Instance, start, stop } from "../clients/check/instance.ts";

/**
 * Takes the pictures of the page with Chrome: the console, from an instance with sample mail, into
 * public/shots, and the card that a link to the page shows. Needs bin/inbox and a server of the site:
 *
 *   node capture.ts http://localhost:5175
 */

const site = process.argv[2] ?? "http://localhost:5175";
const chrome = process.env.CHROME ?? "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const out = join(import.meta.dirname, "public");

const threads = { answer: "Two glasses arrived broken", trap: "Code of run 431" };

async function browser(): Promise<{
  send: (method: string, params?: object) => Promise<Record<string, unknown>>;
  close: () => Promise<void>;
}> {
  const profile = await mkdtemp(join(tmpdir(), "inbox-capture-"));
  const child = spawn(
    chrome,
    ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${profile}`, "about:blank"],
    { stdio: ["ignore", "ignore", "pipe"] },
  );
  let said = "";
  let port = "";
  for await (const data of child.stderr) {
    said += data;
    port = said.match(/127\.0\.0\.1:(\d+)/)?.[1] ?? "";
    if (port) break;
  }
  const pages = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()) as {
    type: string;
    webSocketDebuggerUrl: string;
  }[];
  const socket = new WebSocket(
    pages.find((page) => page.type === "page")?.webSocketDebuggerUrl ?? "",
  );
  await once(socket, "open");
  const waiting = new Map<
    number,
    (answer: { result?: never; error?: { message: string } }) => void
  >();
  socket.addEventListener("message", ({ data }) => {
    const answer = JSON.parse(data);
    waiting.get(answer.id)?.(answer);
    waiting.delete(answer.id);
  });
  let last = 0;
  return {
    send: (method, params = {}) =>
      new Promise((resolve, reject) => {
        last += 1;
        waiting.set(last, ({ result, error }) =>
          error ? reject(new Error(`${method}: ${error.message}`)) : resolve(result ?? {}),
        );
        socket.send(JSON.stringify({ id: last, method, params }));
      }),
    close: async () => {
      socket.close();
      await stop(child);
      await rm(profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
    },
  };
}

async function pages(instance: Instance): Promise<Record<string, string>> {
  const thread = async (subject: string) => {
    const answer = await instance.person(
      "GET",
      `/v1/messages?limit=1&q=${encodeURIComponent(subject)}`,
    );
    const id = JSON.stringify(answer).match(/thr_[a-z0-9]+/)?.[0];
    if (!id) throw new Error(`no sample has the subject ${subject}`);
    return `/threads/${id}`;
  };
  return {
    review: "/review",
    answer: await thread(threads.answer),
    trap: await thread(threads.trap),
    agents: "/agents",
  };
}

const instance = await start(join(import.meta.dirname, "../bin/inbox"), []);
const { send, close } = await browser();
const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

const show = async (
  url: string,
  width: number,
  height: number,
  scheme: string,
  ms: number,
  scale = 2,
) => {
  await send("Emulation.setDeviceMetricsOverride", {
    width,
    height,
    deviceScaleFactor: scale,
    mobile: width < 600,
  });
  await send("Emulation.setEmulatedMedia", {
    features: [{ name: "prefers-color-scheme", value: scheme }],
  });
  await send("Page.navigate", { url });
  await wait(ms);
};
const picture = async (file: string, format: "webp" | "jpeg", quality: number) => {
  const { data } = await send("Page.captureScreenshot", { format, quality });
  await writeFile(join(out, file), Buffer.from(String(data), "base64"));
};

try {
  await mkdir(join(out, "shots"), { recursive: true });
  await send("Page.enable");
  await show(`${instance.url}/login`, 1440, 900, "light", 1500);
  const body = JSON.stringify({ email: instance.email, password: instance.password });
  await send("Runtime.evaluate", {
    awaitPromise: true,
    expression: `fetch("/v1/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: ${JSON.stringify(body)} })`,
  });
  for (const [name, path] of Object.entries(await pages(instance))) {
    for (const scheme of ["light", "dark"]) {
      await show(instance.url + path, 1440, 900, scheme, 2500);
      await picture(`shots/${name}-${scheme}.webp`, "webp", 74);
      await show(instance.url + path, 390, 700, scheme, 2500);
      await picture(`shots/${name}-phone-${scheme}.webp`, "webp", 74);
    }
  }
  await show(`${site}/?share`, 1200, 630, "dark", 5000, 1);
  await picture("card.jpg", "jpeg", 88);
} finally {
  await close();
  await instance.stop();
}
