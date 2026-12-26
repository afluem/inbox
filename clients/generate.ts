import { readFile, writeFile } from "node:fs/promises";

/**
 * Writes the types of both clients from openapi.json: what a program with an API key sends and receives,
 * and the events of webhooks. just gen runs it.
 */

interface Schema {
  $ref?: string;
  type?: string | string[];
  description?: string;
  enum?: string[];
  items?: Schema;
  properties?: Record<string, Schema>;
  additionalProperties?: Schema | boolean;
  required?: string[];
}

const ROOTS = [
  "CodeWaited",
  "CreatedWebhook",
  "HeldEvent",
  "InboxList",
  "Me",
  "MessageEvent",
  "MessageHistory",
  "MessageList",
  "NewInbox",
  "NewMessage",
  "NewWebhook",
  "Problem",
  "ThreadList",
  "Waited",
  "Webhook",
  "WebhookChanges",
  "WebhookList",
  "WholeThread",
];
const LINE = 110;

const root = new URL("..", import.meta.url);
const { components, info } = JSON.parse(await readFile(new URL("openapi.json", root), "utf8"));
const schemas: Record<string, Schema> = components.schemas;
const nameOf = (ref: string) => ref.slice(ref.lastIndexOf("/") + 1);

function uses(s: Schema): string[] {
  const inner = [
    s.items,
    ...Object.values(s.properties ?? {}),
    typeof s.additionalProperties === "object" ? s.additionalProperties : undefined,
  ];
  return [...(s.$ref ? [nameOf(s.$ref)] : []), ...inner.flatMap((one) => (one ? uses(one) : []))];
}

/** The schemas that the roots reach, each after the ones it uses. */
function reached(names: string[], found: string[] = []): string[] {
  for (const name of names) {
    if (found.includes(name)) continue;
    const schema = schemas[name];
    if (!schema) throw new Error(`openapi.json has no schema ${name}`);
    reached(uses(schema), found);
    found.push(name);
  }
  return found;
}

function wrap(text: string, width: number): string[] {
  const lines = [""];
  for (const word of text.split(/\s+/)) {
    const last = lines.at(-1) ?? "";
    if (last && last.length + word.length + 1 > width) lines.push(word);
    else lines[lines.length - 1] = last ? `${last} ${word}` : word;
  }
  return lines;
}

function typeOf(
  s: Schema,
  words: {
    any: string;
    text: string;
    whole: string;
    number: string;
    flag: string;
    list: (of: string) => string;
    map: (of: string) => string;
    choice: (of: string[]) => string;
  },
): string {
  if (s.$ref) return nameOf(s.$ref);
  if (s.enum) return words.choice(s.enum);
  if (!s.type) return words.any;
  const kind = Array.isArray(s.type) ? s.type.find((t) => t !== "null") : s.type;
  switch (kind) {
    case "string":
      return words.text;
    case "integer":
      return words.whole;
    case "number":
      return words.number;
    case "boolean":
      return words.flag;
    case "array":
      return words.list(typeOf(s.items ?? {}, words));
    case "object":
      return words.map(
        typeOf(typeof s.additionalProperties === "object" ? s.additionalProperties : { type: "string" }, words),
      );
  }
  throw new Error(`no type for ${JSON.stringify(s)}`);
}

const typescript = {
  any: "unknown",
  text: "string",
  whole: "number",
  number: "number",
  flag: "boolean",
  list: (of: string) => (of.includes(" ") ? `(${of})[]` : `${of}[]`),
  map: (of: string) => `Record<string, ${of}>`,
  choice: (of: string[]) => of.map((one) => JSON.stringify(one)).join(" | "),
};
const python = {
  any: "object",
  text: "str",
  whole: "int",
  number: "float",
  flag: "bool",
  list: (of: string) => `list[${of}]`,
  map: (of: string) => `dict[str, ${of}]`,
  choice: (of: string[]) => `Literal[${of.map((one) => JSON.stringify(one)).join(", ")}]`,
};

function inTypeScript(names: string[]): string {
  const doc = (text: string | undefined, indent: string) => {
    if (!text) return "";
    const lines = wrap(text, LINE - indent.length - 7);
    return lines.length === 1
      ? `${indent}/** ${lines[0]} */\n`
      : `${indent}/**\n${lines.map((l) => `${indent} * ${l}\n`).join("")}${indent} */\n`;
  };
  const one = (name: string) => {
    const s = schemas[name] as Schema;
    const fields = Object.entries(s.properties ?? {}).map(
      ([field, of]) =>
        `${doc(of.description, "  ")}  ${field}${s.required?.includes(field) ? "" : "?"}: ${typeOf(of, typescript)};\n`,
    );
    return `${doc(s.description, "")}export interface ${name} {\n${fields.join("")}}\n`;
  };
  return `// Generated from openapi.json by clients/generate.ts. Do not edit it.\n\n${names.map(one).join("\n")}`;
}

function inPython(names: string[]): string {
  const doc = (text: string | undefined, indent: string) =>
    text
      ? wrap(text, LINE - indent.length - 2)
          .map((l) => `${indent}# ${l}\n`)
          .join("")
      : "";
  const one = (name: string) => {
    const s = schemas[name] as Schema;
    const fields = Object.entries(s.properties ?? {}).map(([field, of]) => {
      const kind = typeOf(of, python);
      return { field, about: of.description, kind: s.required?.includes(field) ? kind : `NotRequired[${kind}]` };
    });
    if (fields.some(({ field }) => field === "from")) {
      const lines = fields.map(({ field, about, kind }) => `${doc(about, "        ")}        "${field}": ${kind},\n`);
      return `${name} = TypedDict(\n    "${name}",\n    {\n${lines.join("")}    },\n)\n`;
    }
    const lines = fields.map(({ field, about, kind }) => `${doc(about, "    ")}    ${field}: ${kind}\n`);
    return `class ${name}(TypedDict):\n${lines.join("") || "    pass\n"}`;
  };
  return `"""Generated from openapi.json by clients/generate.ts. Do not edit it."""\n\nfrom typing import Literal, NotRequired, TypedDict\n\n\n${names.map(one).join("\n\n")}`;
}

if (!info) throw new Error("openapi.json is no OpenAPI document");
const names = reached(ROOTS);
await writeFile(new URL("clients/typescript/src/types.ts", root), inTypeScript(names));
await writeFile(new URL("clients/python/src/afluem_inbox/types.py", root), inPython(names));
