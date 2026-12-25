import { readFileSync } from "node:fs";
import { join } from "node:path";
import { defineConfig, type Plugin } from "vite";
import { mark, name } from "./brand.ts";
import { html, icon, mails, rows, waiting } from "./console.ts";
import { type Attack, facts, type Outcome } from "./facts.ts";
import { dark, light, theme } from "./theme.ts";

const attackers = [
  ["stranger", "A stranger", "who can write to the inbox"],
  ["forger", "A forger", "who imitates somebody you trust"],
  ["agent", "The agent", "misled by what it read"],
  ["key", "A key", "in the wrong hands"],
] as const;

const cell = (attack: Attack, index: number) =>
  `<button type="button" class="cell" style="--i: ${index}" data-outcome="${attack.outcome}" data-what="${html(attack.what)}" data-did="${html(attack.did)}" aria-pressed="false" aria-label="${attack.name}, ${attack.outcome}"></button>`;

/** Writes what the repository knows into the page: the attacks, the version, the text for agents, and the console. */
function site(): Plugin {
  const known = facts();
  const count = (outcome: Outcome) => known.attacks.filter((a) => a.outcome === outcome).length;
  const open = known.attacks.filter((a) => a.outcome !== "defended");
  if (open.length !== 2) {
    throw new Error(
      `the page says that two attacks are open and docs/evaluation.md has ${open.length}`,
    );
  }
  const values: Record<string, string> = {
    version: known.version,
    scenarios: String(known.scenarios),
    attacks: String(known.attacks.length),
    defended: String(count("defended")),
    rows,
    mails,
    waiting,
    theme,
    light,
    dark,
  };
  const fill = (text: string) =>
    text.replaceAll(/\{\{(\w+)\}\}/g, (_, name: string) => {
      const value = values[name];
      if (value === undefined) throw new Error(`the page names {{${name}}}, which nothing fills`);
      return value;
    });
  const agents = () => fill(readFileSync(join(import.meta.dirname, "agents.md"), "utf8"));
  values.cells = attackers
    .map(([from, who, how]) => {
      const cells = known.attacks.filter((a) => a.from === from).map(cell);
      return `<div class="rack"><p><strong>${who}</strong> ${how}</p><div class="cells">${cells.join("")}</div></div>`;
    })
    .join("");

  return {
    name: "inbox-site",
    transformIndexHtml: {
      order: "pre",
      handler: (page) => {
        let marks = 0;
        let names = 0;
        return fill(
          page
            .replaceAll("{{mark}}", () => mark(marks++))
            .replaceAll(/\{\{icon (\w+)\}\}/g, (_, name: string) => icon(name))
            .replaceAll("{{afluem}}", () => name(names++))
            .replace("{{agents}}", () => html(agents())),
        );
      },
    },
    configureServer(server) {
      server.middlewares.use("/llms.txt", (_, response) => {
        response.setHeader("Content-Type", "text/plain; charset=utf-8");
        response.end(agents());
      });
    },
    generateBundle() {
      this.emitFile({ type: "asset", fileName: "llms.txt", source: agents() });
    },
  };
}

export default defineConfig({
  base: "./",
  plugins: [site()],
  server: { port: 5175 },
  // Older targets get light-dark() resolved at the root, and the console loses its other theme.
  build: { target: ["chrome123", "edge123", "firefox121", "safari17.5"] },
});
