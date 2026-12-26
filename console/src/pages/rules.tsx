import { useBlocker } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { ask, client, fieldError, type Inbox, type InboxChanges } from "../api.ts";
import {
  Alert,
  Button,
  Checkbox,
  Choices,
  Field,
  FORM,
  Form,
  Input,
  KeyValue,
  RadioGroup,
  Reveal,
  Section,
  Textarea,
} from "../kit/index.ts";
import { Confirm, FormError, Proof, useAction } from "../ui.tsx";

const SEND: { value: Inbox["send_policy"]; label: string; hint: string }[] = [
  { value: "approval", label: "After approval", hint: "A person approves every message." },
  {
    value: "replies",
    label: "Answers and trusted recipients go out, the rest waits",
    hint: "Answers to verified senders, and mail to trusted recipients only, go out at once. A person approves the rest.",
  },
  {
    value: "anyone",
    label: "To anyone",
    hint: "Mail goes out at once, except what also waits.",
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
    label: "Codes of unverified senders",
    hint: "A code from a verified sender stays, so that an agent can sign up.",
  },
  {
    value: "unexpected_code",
    label: "Codes that no agent waits for",
    hint: "An agent that asks for the code of a site still gets it, and only that one.",
  },
];

type Data = Inbox["outgoing"]["kinds"][number];

const DATA: { value: Data; label: string; hint?: string }[] = [
  { value: "card", label: "Card numbers" },
  { value: "iban", label: "IBANs" },
  { value: "cpf", label: "CPFs", hint: "The tax number of a person in Brazil." },
  { value: "cnpj", label: "CNPJs", hint: "The tax number of a company in Brazil." },
  {
    value: "contacts",
    label: "Contacts of 10 people or more",
    hint: "Addresses or phone numbers.",
  },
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
function saysOf(inbox: Inbox, name: string, approved: boolean) {
  const plain = name.trim().replace(/\.+$/, "");
  const who = !plain || /[^\s.]\.[^\s.]{2,}/.test(plain) ? inbox.address : plain;
  return approved
    ? `This message was written by an AI agent and approved by a person at ${who}.`
    : `This message was written and sent by an AI agent on behalf of ${who}.`;
}

const PATTERNS =
  "One per line, in any case. * stands for characters that are not spaces, as in ACC-*";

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
    <KeyValue
      items={[
        { label: "Sends", value: labelOf(SEND, inbox.send_policy) },
        { label: "Approval", value: inbox.approvals > 1 ? "By two people" : "By one person" },
        ...(inbox.send_policy === "approval"
          ? []
          : [
              { label: "Also needs approval", value: waits.join(", ") || "Nothing more" },
              { label: "Links may go to", value: outgoing.links.join(", ") || "No listed site" },
            ]),
        {
          label: "Says that an AI agent wrote it",
          value: labelOf(LABEL, outgoing.label?.when ?? "off"),
        },
        { label: "Receives", value: labelOf(RECEIVE, inbox.receive_policy) },
        { label: "Always hold", value: held.join(", ") || "Nothing more" },
        { label: "Trusted addresses and domains", value: inbox.trusted.join(", ") || "Nobody" },
        { label: "Messages a day", value: inbox.daily_limit.toLocaleString("en-US") },
        { label: "Practice", value: inbox.practice ? "On" : "Off" },
        { label: "Masked for agents", value: masks.join(", ") || "Nothing" },
      ]}
    />
  );
}

/** The rules of an inbox as its form holds them. */
const draftOf = (inbox: Inbox) => ({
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

/** What an inbox may send and receive without a person. Leaving with a change that was not saved asks first. */
export function Rules({ inbox }: { inbox: Inbox }) {
  const [base, setBase] = useState(() => draftOf(inbox));
  const [draft, setDraft] = useState(base);
  const leaving = useRef(false);
  const dirty =
    JSON.stringify({ ...draft, approvals: draft.approvals ?? inbox.approvals }) !==
    JSON.stringify({ ...base, approvals: inbox.approvals });
  const blocker = useBlocker({
    shouldBlockFn: () => dirty,
    withResolver: true,
    enableBeforeUnload: dirty,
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
    onDone: (saved) => {
      const kept = draftOf(saved);
      setBase(kept);
      setDraft(kept);
    },
  });
  const site = save.error instanceof Error && save.error.message.includes("is not a site");
  const refused = {
    name: fieldError(save.error, "name"),
    trusted: fieldError(save.error, "trusted"),
    hold_senders: fieldError(save.error, "hold_senders"),
    links: site ? fieldError(save.error, "outgoing") : undefined,
    waiting_words: site ? undefined : fieldError(save.error, "outgoing"),
    words: fieldError(save.error, "redactions"),
  };
  return (
    <>
      <Form className="flex flex-col gap-10" onSubmit={() => save.mutate()}>
        <div className={FORM}>
          <FormError
            title="The rules were not saved."
            error={save.error}
            fields={["name", "trusted", "hold_senders", "outgoing", "redactions"]}
          />
          <Field label="Sender name" error={refused.name}>
            <Input
              maxLength={100}
              value={draft.name}
              onChange={(e) => set({ name: e.currentTarget.value })}
            />
          </Field>
          <Field
            label="Trusted addresses and domains"
            help="One per line. *.example.com covers subdomains."
            error={refused.trusted}
          >
            <Textarea
              mono
              spellCheck={false}
              placeholder={"ana@example.com\nexample.com"}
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
            <Reveal open={draft.send_policy !== "approval"}>
              <div className={FORM}>
                <Choices
                  label="Also needs approval"
                  help="On top of secrets, pictures that load from a site, links that can carry data, and files that arrived here when somebody who is not trusted gets them."
                  wide
                >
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
                  <Checkbox
                    label="Mail started after unverified mail"
                    hint="For an hour after an agent reads it, since what it read may be why it writes. Also when it adds somebody to a conversation."
                    checked={draft.after_reading === "unverified"}
                    onChange={(e) =>
                      set({ after_reading: e.currentTarget.checked ? "unverified" : "off" })
                    }
                  />
                </Choices>
                <div className="grid gap-5 sm:grid-cols-2">
                  <Field
                    label="Words that need approval"
                    help={`${PATTERNS}.`}
                    error={refused.waiting_words}
                  >
                    <Textarea
                      mono
                      spellCheck={false}
                      placeholder={"Project Heron\nACC-*"}
                      value={draft.waiting_words}
                      onChange={(e) => set({ waiting_words: e.currentTarget.value })}
                    />
                  </Field>
                  <Field
                    label="Sites that links may go to"
                    help="One per line. *.example.com covers the hosts under one. Links and pictures of these sites never make a message wait."
                    error={refused.links}
                  >
                    <Textarea
                      mono
                      spellCheck={false}
                      placeholder={"docs.example.com\n*.example.com"}
                      value={draft.links}
                      onChange={(e) => set({ links: e.currentTarget.value })}
                    />
                  </Field>
                </div>
                <Checkbox
                  label={
                    draft.send_policy === "anyone"
                      ? "Invitations may leave without a person"
                      : "Answers may have new links, files and invitations"
                  }
                  hint="Otherwise they wait, unless everyone who gets them is trusted."
                  checked={draft.answers_carry}
                  onChange={(e) => set({ answers_carry: e.currentTarget.checked })}
                />
              </div>
            </Reveal>
            <RadioGroup
              label="Says that an AI agent wrote it"
              value={draft.label.when}
              onValueChange={(when) => set({ label: { ...draft.label, when } })}
              options={LABEL}
            />
            <Reveal open={draft.label.when !== "off"}>
              <Field label="In your own words" help="One line without links.">
                <Input
                  maxLength={300}
                  placeholder={saysOf(inbox, draft.name, draft.send_policy === "approval")}
                  value={draft.label.text}
                  onChange={(e) => set({ label: { ...draft.label, text: e.currentTarget.value } })}
                />
              </Field>
            </Reveal>
            <Field label="Messages a day">
              <Input
                type="number"
                required
                min={0}
                max={100000}
                suffix="messages"
                value={draft.daily_limit}
                onChange={(e) => set({ daily_limit: e.currentTarget.value })}
              />
            </Field>
            <div>
              <Checkbox
                label="Two people approve each message"
                hint="Who writes a message counts as the first, so what a person writes also waits."
                checked={(draft.approvals ?? inbox.approvals) > 1}
                onChange={(e) => set({ approvals: e.currentTarget.checked ? 2 : 1 })}
              />
              <Checkbox
                label="Keep everything agents write in Practice"
                hint="Nothing leaves. Agents and API keys work as usual, and each message is kept with what would have happened to it. Turning this off sends none of them."
                checked={draft.practice}
                onChange={(e) => set({ practice: e.currentTarget.checked })}
              />
            </div>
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
            <Choices label="Always hold" wide>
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
            </Choices>
            <Field
              label="Hold mail from"
              help="Addresses and domains, one per line, also trusted ones. *.example.com covers subdomains."
              error={refused.hold_senders}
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
            <Choices label="Masked for agents" wide>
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
            </Choices>
            <Field
              label="Words to mask"
              help={`${PATTERNS}. People and API keys with manage access read the original.`}
              error={refused.words}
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
              <Checkbox
                label="Agents get files that cannot be masked"
                hint="Images, PDFs and other files that are not plain text. Otherwise an agent reads the name and the size, and only people open the file."
                checked={draft.unmasked_files}
                onChange={(e) => set({ unmasked_files: e.currentTarget.checked })}
              />
            </Reveal>
          </div>
        </Section>
        <div className="sticky bottom-0 -mx-4 border-line border-t bg-surface px-4 py-3">
          <Button variant="primary" type="submit" disabled={!dirty} loading={save.isPending}>
            Save rules
          </Button>
        </div>
      </Form>
      <Proof before={save} />
      <Confirm
        open={blocker.status === "blocked"}
        onOpenChange={(open) => {
          if (open) return;
          queueMicrotask(() => {
            if (leaving.current) blocker.proceed?.();
            else blocker.reset?.();
            leaving.current = false;
          });
        }}
        title="Leave without saving?"
        action="Leave"
        cancel="Stay"
        onConfirm={() => {
          leaving.current = true;
        }}
      >
        What you changed in the rules is lost.
      </Confirm>
    </>
  );
}
