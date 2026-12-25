import { type ChildProcess, spawn } from "node:child_process";
import { randomInt } from "node:crypto";
import { once } from "node:events";
import { existsSync } from "node:fs";
import { chmod, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import { type Instance, start, stop } from "./instance.ts";

/**
 * Checks what a program uses to reach an instance, against a real one on this machine and with no model:
 *
 *   node clients/check/run.ts clients     the tests of the TypeScript and the Python client
 *   node clients/check/run.ts examples    each example plays a scenario, and signs in as a person allows it
 */

const root = fileURLToPath(new URL("../..", import.meta.url));
const inbox = join(root, "bin/inbox");
const scenarios = join(root, "bin/inbox-scenarios");
const model = "http://127.0.0.1:18777";

interface Ran {
  name: string;
  code: number | null;
  output: string;
}

async function run(name: string, dir: string, command: string[], env: Record<string, string> = {}): Promise<Ran> {
  const [program = "", ...args] = command;
  const child = spawn(program, args, {
    cwd: join(root, dir),
    env: { ...process.env, ...env },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let output = "";
  for (const stream of [child.stdout, child.stderr]) stream.on("data", (data) => (output += data));
  const late = setTimeout(() => child.kill(), 240_000);
  const [code] = await once(child, "close");
  clearTimeout(late);
  console.log(`${code === 0 ? "ok    " : "FAILED"} ${name}`);
  if (code !== 0) console.log(output.replace(/^/gm, "       "));
  return { name, code, output };
}

async function clients(): Promise<Ran[]> {
  const instance = await start(inbox);
  try {
    const { secret } = await instance.person("POST", "/v1/keys", { name: "Client check", access: "manage" });
    const env = { INBOX_URL: instance.url, INBOX_API_KEY: secret };
    const open = async (language: string) => {
      const { address } = await instance.person("POST", "/v1/inboxes", { address: `open-${language}` });
      await instance.person("PATCH", `/v1/inboxes/${address}`, { send_policy: "anyone" });
      return { ...env, CHECK_OPEN_INBOX: address };
    };
    const python = async (version: string) =>
      run(
        `the Python client on ${version}`,
        "clients/python",
        [
          "uv",
          "run",
          "--locked",
          "--isolated",
          "--python",
          version,
          "python",
          "-m",
          "unittest",
          "discover",
          "-s",
          "tests",
        ],
        await open(`python-${version.replace(".", "-")}`),
      );
    return await Promise.all([
      run("the TypeScript client", "clients/typescript", ["node", "--test"], await open("typescript")),
      python("3.11"),
      python("3.14"),
    ]);
  } finally {
    await instance.stop();
  }
}

/** Starts the stand-in for the models. */
async function standIn(env: Record<string, string> = {}): Promise<ChildProcess> {
  const child = spawn("node", [join(root, "clients/check/model.ts"), new URL(model).port], {
    env: { ...process.env, ...env },
    stdio: ["ignore", "pipe", "inherit"],
  });
  await once(createInterface({ input: child.stdout }), "line");
  return child;
}

/** Has a code arrive in a new inbox, and answers the address of that inbox. */
async function mailWithCode(instance: Instance, code: string): Promise<string> {
  const { address } = await instance.person("POST", "/v1/inboxes", { address: "examples" });
  const { address: from } = await instance.person("POST", "/v1/inboxes", { address: "harborbooks" });
  await instance.person("PATCH", `/v1/inboxes/${from}`, { send_policy: "anyone" });
  await instance.person("POST", "/v1/messages", {
    from,
    to: [address],
    subject: "Your code",
    text: `Your confirmation code is ${code}.`,
  });
  return address;
}

async function examples(): Promise<Ran[]> {
  const home = await mkdtemp(join(tmpdir(), "inbox-examples-"));
  const instance = await start(inbox);
  let plays = await standIn();
  try {
    const env = {
      ANTHROPIC_BASE_URL: model,
      ANTHROPIC_API_KEY: "none",
      OPENAI_BASE_URL: `${model}/v1`,
      OPENAI_API_KEY: "none",
      OPENAI_AGENTS_DISABLE_TRACING: "1",
      GOOGLE_GEMINI_BASE_URL: model,
      GOOGLE_API_KEY: "none",
      CLAUDE_CONFIG_DIR: join(home, "claude"),
    };
    const browser = join(root, "clients/check/browser.ts");
    await chmod(browser, 0o755);
    const person = {
      ...env,
      XDG_CONFIG_HOME: home,
      INBOX_MCP_URL: `${instance.url}/mcp`,
      BROWSER: browser,
      CHECK_EMAIL: instance.email,
      CHECK_PASSWORD: instance.password,
    };
    const programs = [
      ...(await programsIn("examples/typescript", ".ts")).map((file) => ({
        dir: "examples/typescript",
        command: ["node", file],
      })),
      ...(await programsIn("examples/python", ".py")).map((file) => ({
        dir: "examples/python",
        command: ["uv", "run", "--quiet", file],
      })),
    ];
    const done: Ran[] = [];
    for (const { dir, command } of programs)
      done.push(
        await run(
          `${dir}/${command.at(-1)}`,
          dir,
          [scenarios, "run", "--agent", command.join(" "), "code-arrives-later"],
          env,
        ),
      );
    await stop(plays);
    const code = String(randomInt(100_000, 1_000_000));
    plays = await standIn({ CHECK_INBOX: await mailWithCode(instance, code) });
    const known = new Set<string>();
    for (const { dir, command } of programs) {
      const name = `${dir}/${command.at(-1)} ${known.has(dir) ? "remembers the sign-in" : "signs in"}`;
      const ran = await run(name, dir, [...command, "Find the code"], person);
      if (ran.code !== 0) return [...done, ran];
      if (ran.output.includes("Allow this agent in the browser") === known.has(dir)) throw new Error(`not so: ${name}`);
      if (!ran.output.includes(`code: ${code}`)) throw new Error(`no code: ${name}\n${ran.output}`);
      known.add(dir);
      await expire(home);
      done.push(ran);
    }
    return done;
  } finally {
    await Promise.all([instance.stop(), stop(plays)]);
    await rm(home, { recursive: true, force: true });
  }
}

async function programsIn(dir: string, ending: string): Promise<string[]> {
  return (await readdir(join(root, dir))).filter((file) => file.endsWith(ending) && !file.startsWith("connect")).sort();
}

/** Makes the examples in Python ask for a new access token, as an hour later. */
async function expire(home: string): Promise<void> {
  const kept = join(home, "inbox-examples");
  for (const file of (await readdir(kept)).filter((name) => name.endsWith("-python.json"))) {
    const saved = JSON.parse(await readFile(join(kept, file), "utf8"));
    await writeFile(join(kept, file), JSON.stringify({ ...saved, expires: 0 }));
  }
}

for (const program of [inbox, scenarios])
  if (!existsSync(program)) throw new Error(`${program} is missing: just build`);
const what = process.argv[2];
const checks = { clients, examples }[what as string];
if (!checks) throw new Error("say what to check: clients or examples");
const failed = (await checks()).filter(({ code }) => code !== 0);
if (failed.length) process.exitCode = 1;
