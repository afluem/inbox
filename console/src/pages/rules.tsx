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
  Legend,
  RadioGroup,
  Reveal,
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
  { value: "anyone", label: "To anyone", hint: "Every message goes out at once." },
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
];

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
  return (
    <Card flush>
      <KeyValue
        divided
        items={[
          { label: "Sends", value: labelOf(SEND, inbox.send_policy) },
          { label: "Approval", value: inbox.approvals > 1 ? "By two people" : "By one person" },
          { label: "Receives", value: labelOf(RECEIVE, inbox.receive_policy) },
          {
            label: "Mail with a warning",
            value: inbox.hold_warnings ? "Held for a person" : "Agents read it",
          },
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
    trusted: inbox.trusted.join("\n"),
    daily_limit: String(inbox.daily_limit),
    practice: inbox.practice,
    masks: inbox.redactions.kinds,
    words: inbox.redactions.patterns.join("\n"),
    unmasked_files: inbox.redactions.unmasked_files ?? false,
  });
  const set = (next: Partial<typeof draft>) => setDraft({ ...draft, ...next });
  const save = useAction({
    run: () => {
      const { masks, words, unmasked_files, approvals, ...rules } = draft;
      const body: InboxChanges = {
        ...rules,
        ...(approvals && approvals !== inbox.approvals && { approvals }),
        trusted: draft.trusted.split(/[\s,;]+/).filter(Boolean),
        daily_limit: Number(draft.daily_limit),
        redactions: {
          kinds: masks,
          patterns: words
            .split("\n")
            .map((word) => word.trim())
            .filter(Boolean),
          unmasked_files,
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
      }),
  });
  return (
    <>
      <form
        className={FORM}
        onSubmit={(event) => {
          event.preventDefault();
          save.mutate();
        }}
      >
        <FormError title="The rules were not saved." error={save.error} />
        <Field label="Name">
          <Input
            maxLength={100}
            value={draft.name}
            onChange={(e) => set({ name: e.currentTarget.value })}
          />
        </Field>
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
        <RadioGroup
          label="Receives"
          value={draft.receive_policy}
          onValueChange={(receive_policy) => set({ receive_policy })}
          options={RECEIVE}
        />
        <fieldset className="min-w-0">
          <Legend>Mail with a warning</Legend>
          <Checkbox
            label="Held for a person"
            hint="A link that names another site, a sender whose domain looks like a trusted one, or hidden text. Newsletters often have one of these."
            checked={draft.hold_warnings}
            onChange={(e) => set({ hold_warnings: e.currentTarget.checked })}
          />
        </fieldset>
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
