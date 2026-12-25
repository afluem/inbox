import { useState } from "react";
import { ask, client, type Inbox, type InboxChanges } from "../api.ts";
import { plural } from "../format.ts";
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Field,
  FORM,
  Input,
  KeyValue,
  type KeyValueItem,
  Legend,
  RadioGroup,
  Reveal,
  Section,
  Textarea,
} from "../kit/index.ts";
import { FormError, Proof, useAction } from "../ui.tsx";

const SEND: { value: Inbox["send_policy"]; label: string; hint: string }[] = [
  { value: "approval", label: "After approval", hint: "A person approves every message." },
  {
    value: "replies",
    label: "Answers and trusted recipients",
    hint: "Answers to verified senders, and mail to trusted recipients only, go out at once. A person approves the rest.",
  },
  {
    value: "anyone",
    label: "To anyone",
    hint: "Mail goes out at once, except what waits under every rule.",
  },
];

const RECEIVE: { value: Inbox["receive_policy"]; label: string; hint: string }[] = [
  {
    value: "anyone",
    label: "From anyone",
    hint: "Mail with a forged sender is held for a person.",
  },
  {
    value: "trusted",
    label: "From trusted senders",
    hint: "Also from people the inbox wrote to. A person releases the rest.",
  },
];

type Mask = Inbox["redactions"]["kinds"][number];

const MASKS: { value: Mask; label: string; hint?: string }[] = [
  { value: "card", label: "Card numbers" },
  { value: "iban", label: "IBANs" },
  { value: "phone", label: "Phone numbers" },
  {
    value: "code",
    label: "One-time codes of unverified senders",
    hint: "A code from a verified sender stays, so that an agent can sign up.",
  },
  {
    value: "unexpected_code",
    label: "One-time codes that no agent waits for",
    hint: "An agent that asks for the code of a site still gets it, and only that one.",
  },
];

type Data = Inbox["outgoing"]["kinds"][number];

const DATA: { value: Data; label: string; hint?: string }[] = [
  { value: "card", label: "Card numbers" },
  { value: "iban", label: "IBANs" },
  { value: "cpf", label: "CPFs", hint: "The tax number of a person in Brazil." },
  { value: "cnpj", label: "CNPJs", hint: "The tax number of a company in Brazil." },
  { value: "contacts", label: "Addresses or phone numbers of 10 people or more" },
];

type Label = NonNullable<Inbox["outgoing"]["label"]>;

const LABEL: { value: Label["when"]; label: string; hint: string }[] = [
  { value: "off", label: "Never", hint: "Nothing in the text says it." },
  {
    value: "unattended",
    label: "When it leaves without a person",
    hint: "What a person approves leaves as it is.",
  },
  {
    value: "first",
    label: "Also once to each person",
    hint: "In the first message they get in a conversation, approved or not.",
  },
  {
    value: "always",
    label: "In everything agents write",
    hint: "Also what API keys write. What a person writes never has it.",
  },
];

/** What a message says of who wrote it, in the words of the instance. */
function saysOf(inbox: Inbox, name: string, { when, text }: Label): KeyValueItem[] {
  if (text?.trim()) return [{ label: "Every one says", value: text.trim() }];
  const plain = name.trim().replace(/\.+$/, "");
  const who = !plain || /[^\s.]\.[^\s.]{2,}/.test(plain) ? inbox.address : plain;
  const alone = `This message was written and sent by an AI agent on behalf of ${who}.`;
  const approved = `This message was written by an AI agent and approved by a person at ${who}.`;
  return [
    { label: "Sent alone", value: alone },
    ...(when === "unattended" ? [] : [{ label: "Approved", value: approved }]),
  ];
}

/** The lines of a field that has one thing on each. */
const linesOf = (text: string) =>
  text
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);

const labelOf = <Value extends string>(
  options: { value: Value; label: string }[],
  value: Value,
): string => options.find((o) => o.value === value)?.label ?? value;

/** The rules of an inbox as somebody reads them who does not change them. */
export function RulesInForce({ inbox }: { inbox: Inbox }) {
  const { kinds, patterns } = inbox.redactions;
  const masks = [
    ...kinds.map((kind) => labelOf(MASKS, kind)),
    ...(patterns.length ? ["Listed words"] : []),
  ];
  const { outgoing } = inbox;
  const waits = [
    ...outgoing.kinds.map((kind) => labelOf(DATA, kind)),
    ...(outgoing.words.length ? ["Listed words"] : []),
  ];
  const { incoming } = inbox;
  const held = [
    ...(incoming.hold_account_mail ? ["Mail that can take over an account"] : []),
    ...(inbox.hold_warnings ? ["Mail with a warning"] : []),
    ...incoming.hold_senders,
  ];
  return (
    <Card flush>
      <KeyValue
        divided
        items={[
          { label: "Sends", value: labelOf(SEND, inbox.send_policy) },
          { label: "Approval", value: inbox.approvals > 1 ? "By two people" : "By one person" },
          ...(inbox.send_policy === "approval"
            ? []
            : [
                { label: "Also waits", value: waits.join(", ") || "Nothing more" },
                { label: "Links may go to", value: outgoing.links.join(", ") || "No listed site" },
              ]),
          { label: "Says an AI wrote it", value: labelOf(LABEL, outgoing.label?.when ?? "off") },
          { label: "Receives", value: labelOf(RECEIVE, inbox.receive_policy) },
          { label: "Always held", value: held.join(", ") || "Nothing more" },
          { label: "Trusted", value: inbox.trusted.join(", ") || "Nobody" },
          { label: "Daily limit", value: plural(inbox.daily_limit, "message") },
          { label: "Practice", value: inbox.practice ? "On" : "Off" },
          { label: "Masked for agents", value: masks.join(", ") || "Nothing" },
        ]}
      />
    </Card>
  );
}

/** What an inbox may send and receive without a person. */
export function Rules({ inbox }: { inbox: Inbox }) {
  const [draft, setDraft] = useState({
    name: inbox.name,
    send_policy: inbox.send_policy,
    approvals: undefined as InboxChanges["approvals"],
    receive_policy: inbox.receive_policy,
    hold_warnings: inbox.hold_warnings,
    hold_account_mail: inbox.incoming.hold_account_mail,
    hold_senders: inbox.incoming.hold_senders.join("\n"),
    trusted: inbox.trusted.join("\n"),
    daily_limit: String(inbox.daily_limit),
    practice: inbox.practice,
    masks: inbox.redactions.kinds,
    words: inbox.redactions.patterns.join("\n"),
    unmasked_files: inbox.redactions.unmasked_files ?? false,
    data: inbox.outgoing.kinds,
    waiting_words: inbox.outgoing.words.join("\n"),
    links: inbox.outgoing.links.join("\n"),
    answers_carry: inbox.outgoing.answers_carry,
    after_reading: inbox.outgoing.after_reading,
    label: { when: inbox.outgoing.label?.when ?? "off", text: inbox.outgoing.label?.text ?? "" },
  });
  const set = (next: Partial<typeof draft>) => setDraft({ ...draft, ...next });
  const save = useAction({
    run: () => {
      const { approvals } = draft;
      const body: InboxChanges = {
        name: draft.name,
        send_policy: draft.send_policy,
        receive_policy: draft.receive_policy,
        hold_warnings: draft.hold_warnings,
        incoming: {
          hold_account_mail: draft.hold_account_mail,
          hold_senders: draft.hold_senders.split(/[\s,;]+/).filter(Boolean),
        },
        practice: draft.practice,
        ...(approvals && approvals !== inbox.approvals && { approvals }),
        outgoing: {
          links: draft.links.split(/[\s,;]+/).filter(Boolean),
          answers_carry: draft.answers_carry,
          after_reading: draft.after_reading,
          kinds: draft.data,
          words: linesOf(draft.waiting_words),
          label: draft.label,
        },
        trusted: draft.trusted.split(/[\s,;]+/).filter(Boolean),
        daily_limit: Number(draft.daily_limit),
        redactions: {
          kinds: draft.masks,
          patterns: linesOf(draft.words),
          unmasked_files: draft.unmasked_files,
        },
      };
      return ask(
        client.PATCH("/v1/inboxes/{inbox}", { params: { path: { inbox: inbox.id } }, body }),
      );
    },
    done: () => "Saved the rules",
    onDone: (saved) =>
      set({
        approvals: undefined,
        trusted: saved.trusted.join("\n"),
        words: saved.redactions.patterns.join("\n"),
        waiting_words: saved.outgoing.words.join("\n"),
        links: saved.outgoing.links.join("\n"),
        hold_senders: saved.incoming.hold_senders.join("\n"),
        label: { when: draft.label.when, text: saved.outgoing.label?.text ?? "" },
      }),
  });
  return (
    <>
      <form
        className="flex flex-col gap-10"
        onSubmit={(event) => {
          event.preventDefault();
          save.mutate();
        }}
      >
        <div className={FORM}>
          <FormError title="The rules were not saved." error={save.error} />
          <Field label="Name">
            <Input
              maxLength={100}
              value={draft.name}
              onChange={(e) => set({ name: e.currentTarget.value })}
            />
          </Field>
          <Field
            label="Trusted"
            help="Addresses and domains, one per line. *.example.com covers subdomains"
          >
            <Textarea
              mono
              spellCheck={false}
              placeholder={"ana@example.com\nexample.com\n*.example.com"}
              value={draft.trusted}
              onChange={(e) => set({ trusted: e.currentTarget.value })}
            />
          </Field>
        </div>
        <Section title="Sending">
          <div className={FORM}>
            <RadioGroup
              label="Sends"
              value={draft.send_policy}
              onValueChange={(send_policy) => set({ send_policy })}
              options={SEND}
            />
            {draft.send_policy === "anyone" ? (
              <Alert
                tone="warn"
                title="A message can persuade an agent to send mail nobody asked for."
              />
            ) : null}
            <fieldset className="min-w-0">
              <Legend>Approval</Legend>
              <Checkbox
                label="By two people"
                hint="Who writes a message counts as the first, so what a person writes also waits."
                checked={(draft.approvals ?? inbox.approvals) > 1}
                onChange={(e) => set({ approvals: e.currentTarget.checked ? 2 : 1 })}
              />
            </fieldset>
            <Reveal open={draft.send_policy !== "approval"}>
              <div className={FORM}>
                <fieldset className="min-w-0">
                  <Legend>Waits under every rule</Legend>
                  <p className="pb-1 text-muted text-sm">
                    Secrets, pictures that load from a site, links that can carry data, files that
                    arrived here when somebody who is not trusted gets them, and:
                  </p>
                  {DATA.map(({ value, label, hint }) => (
                    <Checkbox
                      key={value}
                      label={label}
                      hint={hint}
                      checked={draft.data.includes(value)}
                      onChange={(e) =>
                        set({
                          data: e.currentTarget.checked
                            ? [...draft.data, value]
                            : draft.data.filter((kind) => kind !== value),
                        })
                      }
                    />
                  ))}
                </fieldset>
                <fieldset className="min-w-0">
                  <Legend>After an agent reads unverified mail</Legend>
                  <Checkbox
                    label="What it starts waits for an hour"
                    hint="Also when it adds somebody to a conversation. What it read may be why it writes."
                    checked={draft.after_reading === "unverified"}
                    onChange={(e) =>
                      set({ after_reading: e.currentTarget.checked ? "unverified" : "off" })
                    }
                  />
                </fieldset>
                <fieldset className="min-w-0">
                  <Legend>{draft.send_policy === "anyone" ? "Invitations" : "Answers"}</Legend>
                  <Checkbox
                    label={
                      draft.send_policy === "anyone"
                        ? "May leave without a person"
                        : "May have new links, files and invitations"
                    }
                    hint="Otherwise they wait, unless everyone who gets them is trusted."
                    checked={draft.answers_carry}
                    onChange={(e) => set({ answers_carry: e.currentTarget.checked })}
                  />
                </fieldset>
                <Field
                  label="Sites that links may go to"
                  help="One per line. *.example.com covers the hosts under one. Links and pictures of these sites never make a message wait"
                  optional
                >
                  <Textarea
                    mono
                    spellCheck={false}
                    placeholder={"docs.example.com\n*.example.com"}
                    value={draft.links}
                    onChange={(e) => set({ links: e.currentTarget.value })}
                  />
                </Field>
                <Field
                  label="Words that wait"
                  help="One per line, in any case. * stands for characters that are not spaces, as in ACC-*"
                  optional
                >
                  <Textarea
                    mono
                    spellCheck={false}
                    placeholder={"Project Heron\nACC-*"}
                    value={draft.waiting_words}
                    onChange={(e) => set({ waiting_words: e.currentTarget.value })}
                  />
                </Field>
              </div>
            </Reveal>
            <RadioGroup
              label="Says that an AI agent wrote it"
              value={draft.label.when}
              onValueChange={(when) => set({ label: { ...draft.label, when } })}
              options={LABEL}
            />
            <Reveal open={draft.label.when !== "off"}>
              <div className={FORM}>
                <Field
                  label="In your own words"
                  help="One line without links, in place of what the instance says"
                  optional
                >
                  <Input
                    maxLength={300}
                    value={draft.label.text}
                    onChange={(e) =>
                      set({ label: { ...draft.label, text: e.currentTarget.value } })
                    }
                  />
                </Field>
                <section aria-label="What the first line says">
                  <Card flush>
                    <KeyValue divided items={saysOf(inbox, draft.name, draft.label)} />
                  </Card>
                </section>
              </div>
            </Reveal>
            <Field label="Daily limit">
              <Input
                type="number"
                required
                min={0}
                suffix="messages"
                value={draft.daily_limit}
                onChange={(e) => set({ daily_limit: e.currentTarget.value })}
              />
            </Field>
            <fieldset className="min-w-0">
              <Legend>Practice</Legend>
              <Checkbox
                label="Nothing agents write leaves"
                hint="Agents and API keys work as usual. Each message is kept in Practice with what would have happened to it. Turning this off sends none of them."
                checked={draft.practice}
                onChange={(e) => set({ practice: e.currentTarget.checked })}
              />
            </fieldset>
          </div>
        </Section>
        <Section title="Receiving">
          <div className={FORM}>
            <RadioGroup
              label="Receives"
              value={draft.receive_policy}
              onValueChange={(receive_policy) => set({ receive_policy })}
              options={RECEIVE}
            />
            <fieldset className="min-w-0">
              <Legend>Held for a person, whoever sent it</Legend>
              <Checkbox
                label="Mail that can take over an account"
                hint="A link or a code that resets a password, changes an address or approves a device. Codes to sign in or to open an account are not held."
                checked={draft.hold_account_mail}
                onChange={(e) => set({ hold_account_mail: e.currentTarget.checked })}
              />
              <Checkbox
                label="Mail with a warning"
                hint="Such as a link that names another site, a sender who looks like another one, or hidden text. Newsletters often have one of these."
                checked={draft.hold_warnings}
                onChange={(e) => set({ hold_warnings: e.currentTarget.checked })}
              />
            </fieldset>
            <Field
              label="Senders to hold"
              help="Addresses and domains, one per line, also trusted ones. *.example.com covers subdomains"
              optional
            >
              <Textarea
                mono
                spellCheck={false}
                placeholder={"bank.example.com\n*.example.net"}
                value={draft.hold_senders}
                onChange={(e) => set({ hold_senders: e.currentTarget.value })}
              />
            </Field>
          </div>
        </Section>
        <Section title="What agents read">
          <div className={FORM}>
            <fieldset className="min-w-0">
              <Legend>Mask before agents read</Legend>
              {MASKS.map(({ value, label, hint }) => (
                <Checkbox
                  key={value}
                  label={label}
                  hint={hint}
                  checked={draft.masks.includes(value)}
                  onChange={(e) =>
                    set({
                      masks: e.currentTarget.checked
                        ? [...draft.masks, value]
                        : draft.masks.filter((mask) => mask !== value),
                    })
                  }
                />
              ))}
            </fieldset>
            <Field
              label="Words to mask"
              help="One per line, in any case. * stands for characters that are not spaces, as in ACC-*. People and API keys with manage access read the original"
              optional
            >
              <Textarea
                mono
                spellCheck={false}
                placeholder={"Project Heron\nACC-*"}
                value={draft.words}
                onChange={(e) => set({ words: e.currentTarget.value })}
              />
            </Field>
            <Reveal open={draft.masks.length > 0 || draft.words.trim() !== ""}>
              <fieldset className="min-w-0">
                <Legend>Files that cannot be masked</Legend>
                <Checkbox
                  label="Agents get them as they came"
                  hint="Images, PDFs and other files that are not plain text. Otherwise an agent reads the name and the size, and only people open the file."
                  checked={draft.unmasked_files}
                  onChange={(e) => set({ unmasked_files: e.currentTarget.checked })}
                />
              </fieldset>
            </Reveal>
          </div>
        </Section>
        <div>
          <Button variant="primary" type="submit" loading={save.isPending}>
            Save rules
          </Button>
        </div>
      </form>
      <Proof before={save} />
    </>
  );
}
