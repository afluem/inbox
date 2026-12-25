import { type ChildProcess, spawn } from "node:child_process";
import { once } from "node:events";
import { type AddressInfo, createServer } from "node:net";
import { createInterface } from "node:readline";

/** An instance with sample mail, as the person who owns it. */
export interface Instance {
  url: string;
  email: string;
  password: string;
  /** Asks the API as the person, and answers the JSON of a response. */
  // biome-ignore lint/suspicious/noExplicitAny: each route answers something else
  person(method: string, path: string, body?: unknown): Promise<any>;
  stop(): Promise<void>;
}

/** Logs in, and answers a function that asks the API with the session. */
export async function logIn(url: string, email: string, password: string): Promise<Instance["person"]> {
  let cookie = "";
  const ask = async (method: string, path: string, body?: unknown) => {
    const response = await fetch(url + path, {
      method,
      redirect: "manual",
      headers: { Origin: url, Cookie: cookie, ...(body ? { "Content-Type": "application/json" } : {}) },
      ...(body ? { body: JSON.stringify(body) } : {}),
    });
    if (response.status >= 400) throw new Error(`${method} ${path}: ${response.status} ${await response.text()}`);
    cookie ||= response.headers
      .getSetCookie()
      .map((one) => one.split(";")[0])
      .join("; ");
    return response.headers.get("Content-Type")?.includes("json") ? response.json() : response.headers.get("Location");
  };
  await ask("POST", "/v1/login", { email, password });
  return ask;
}

/** Runs inbox demo with the use cases named, or with all when none is, on a free port. */
export async function start(program: string, cases = ["signups"]): Promise<Instance> {
  const probe = createServer().listen(0, "127.0.0.1");
  await once(probe, "listening");
  const { port } = probe.address() as AddressInfo;
  probe.close();
  const child = spawn(program, ["demo", ...cases], {
    env: { PATH: process.env.PATH, HOME: process.env.HOME, INBOX_HTTP_ADDR: `127.0.0.1:${port}` },
    stdio: ["ignore", "ignore", "pipe"],
  });
  const lines = createInterface({ input: child.stderr });
  let url = "";
  let account: string[] = [];
  for await (const line of lines) {
    url ||= line.match(/Open (http:\S+)/)?.[1] ?? "";
    account = line.match(/Log in with (\S+) and the password (\S+)/)?.slice(1) ?? account;
    const [email, password] = account;
    if (!email || !password || !/^ +Console /.test(line)) continue;
    child.stderr.resume();
    return { url, email, password, person: await logIn(url, email, password), stop: () => stop(child) };
  }
  throw new Error("inbox demo ended before it printed its address");
}

export async function stop(child: ChildProcess): Promise<void> {
  if (child.exitCode !== null || child.signalCode !== null) return;
  child.kill("SIGINT");
  await once(child, "exit");
}
