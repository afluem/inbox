import { useState } from "react";
import { ask, client, type Inbox, type InboxChanges } from "../api.ts";
import { Alert, Button, Field, FORM, Input, RadioGroup, Textarea } from "../kit/index.ts";
import { FormError, useAction } from "../ui.tsx";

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

/** What an inbox may send and receive without a person. */
export function Rules({ inbox }: { inbox: Inbox }) {
  const [draft, setDraft] = useState({
    name: inbox.name,
    send_policy: inbox.send_policy,
    receive_policy: inbox.receive_policy,
    trusted: inbox.trusted.join("\n"),
    daily_limit: String(inbox.daily_limit),
  });
  const set = (next: Partial<typeof draft>) => setDraft({ ...draft, ...next });
  const save = useAction({
    run: () => {
      const body: InboxChanges = {
        ...draft,
        trusted: draft.trusted.split(/[\s,;]+/).filter(Boolean),
        daily_limit: Number(draft.daily_limit),
      };
      return ask(
        client.PATCH("/v1/inboxes/{inbox}", { params: { path: { inbox: inbox.id } }, body }),
      );
    },
    done: () => "Saved the rules",
    onDone: (saved) => set({ trusted: saved.trusted.join("\n") }),
  });
  return (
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
        <Alert tone="warn" title="A message can persuade an agent to send mail nobody asked for." />
      ) : null}
      <RadioGroup
        label="Receives"
        value={draft.receive_policy}
        onValueChange={(receive_policy) => set({ receive_policy })}
        options={RECEIVE}
      />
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
      <div>
        <Button variant="primary" type="submit" loading={save.isPending}>
          Save rules
        </Button>
      </div>
    </form>
  );
}
