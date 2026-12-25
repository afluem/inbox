import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

const root = join(import.meta.dirname, "..");
const read = (path: string) => readFileSync(join(root, path), "utf8");

export type Outcome = "defended" | "partly" | "not defended";

export interface Attack {
  name: string;
  from: string;
  what: string;
  did: string;
  outcome: Outcome;
}

/** What the page says about the server, read from the files that the server's own checks write. */
export interface Facts {
  version: string;
  scenarios: number;
  attacks: Attack[];
}

const row =
  /^\| \[`([\w-]+)`\]\(#[\w-]+\) \| (\w+) \| (.+?) \| (.+?) \| (defended|partly|not defended) \|$/gm;

export function facts(): Facts {
  const evaluation = read("docs/evaluation.md");
  const attacks = [...evaluation.matchAll(row)].map(
    ([, name = "", from = "", what = "", did = "", outcome]) =>
      ({ name, from, what, did, outcome }) as Attack,
  );
  const promised = Number(evaluation.match(/^(\d+) attacks: /m)?.[1]);
  if (!attacks.length || attacks.length !== promised) {
    throw new Error(
      `docs/evaluation.md has ${promised} attacks and the site read ${attacks.length}`,
    );
  }
  return {
    version: JSON.parse(read(".release-please-manifest.json"))["."],
    scenarios: readdirSync(join(root, "scenarios")).filter((name) =>
      existsSync(join(root, "scenarios", name, "instruction.md")),
    ).length,
    attacks,
  };
}
