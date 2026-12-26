import { useState } from "react";
import type { Limits, Usage } from "../api.ts";
import { plural } from "../format.ts";
import {
  Button,
  Checkbox,
  Dialog,
  Field,
  Input,
  RadioGroup,
  type RadioOption,
  Reveal,
  Textarea,
} from "../kit/index.ts";
import { FormError, useAction } from "../ui.tsx";

type Reads = NonNullable<Limits["reads"]>;

/** The limits of an agent or a key as a form holds them: an empty field is no limit. */
export interface LimitDraft {
  messages: string;
  recipients: string;
  domains: string;
  reads: Reads;
}

const UNLIMITED = { messages: "", recipients: "", domains: "" };

export const NO_LIMITS: LimitDraft = { ...UNLIMITED, reads: "everything" };

const LESS: RadioOption<Reads>[] = [
  { value: "text", label: "Text only", hint: "No links and no files." },
  {
    value: "facts",
    label: "Facts only",
    hint: "Who wrote, what could be verified, and when. No word of the sender, except a code it waits for.",
  },
];

const READS: RadioOption<Reads>[] = [
  { value: "everything", label: "Everything", hint: "Text, links and files." },
  ...LESS,
];

export const draftOf = (limits: Limits | undefined): LimitDraft => ({
  messages: limits?.daily_messages === undefined ? "" : String(limits.daily_messages),
  recipients: limits?.daily_new_recipients === undefined ? "" : String(limits.daily_new_recipients),
  domains: (limits?.recipient_domains ?? []).join("\n"),
  reads: limits?.reads ?? "everything",
});

/** The limits the API takes: what a field leaves empty is left out, and so are those on writing for who does not write. */
export function limitsOf(all: LimitDraft, writes = true): Limits {
  const draft = writes ? all : { ...UNLIMITED, reads: all.reads };
  const domains = draft.domains.split(/[\s,;]+/).filter(Boolean);
  return {
    ...(draft.reads === "everything" ? {} : { reads: draft.reads }),
    ...(draft.messages.trim() ? { daily_messages: Number(draft.messages) } : {}),
    ...(draft.recipients.trim() ? { daily_new_recipients: Number(draft.recipients) } : {}),
    ...(domains.length ? { recipient_domains: domains } : {}),
  };
}

/** The limits of an agent or a key to create, as a part of the call that does; nothing without one. */
export function withLimits(draft: LimitDraft, writes: boolean): { limits?: Limits } {
  const limits = limitsOf(draft, writes);
  return Object.keys(limits).length ? { limits } : {};
}

/** The limits of an agent or a key and what it used of them in 24 hours, in one line; "" without any. */
export function limitsText(limits: Limits | undefined, usage: Usage | undefined): string {
  const domains = limits?.recipient_domains ?? [];
  const words = [
    limits?.daily_messages === undefined
      ? ""
      : `${(usage?.messages ?? 0).toLocaleString("en-US")} of ${plural(limits.daily_messages, "message")} in 24 hours`,
    limits?.daily_new_recipients === undefined
      ? ""
      : `${usage?.new_recipients ?? 0} of ${plural(limits.daily_new_recipients, "new recipient")}`,
    domains.length === 1 ? `only to ${domains[0]}` : "",
    domains.length > 1 ? `only to ${plural(domains.length, "domain")}` : "",
    limits?.reads === "text" ? "reads only text" : "",
    limits?.reads === "facts" ? "reads only facts" : "",
  ].filter(Boolean);
  const line = words.join(", ");
  return line.charAt(0).toUpperCase() + line.slice(1);
}

/** The limits on what one agent or key writes. */
function LimitInputs({
  value,
  onValueChange,
}: {
  value: LimitDraft;
  onValueChange: (value: LimitDraft) => void;
}) {
  const set = (next: Partial<LimitDraft>) => onValueChange({ ...value, ...next });
  return (
    <>
      <Field label="Messages a day">
        <Input
          type="number"
          min={0}
          max={100000}
          placeholder="No limit"
          value={value.messages}
          onChange={(e) => set({ messages: e.currentTarget.value })}
        />
      </Field>
      <Field label="New recipients a day" help="Addresses that never wrote to the inbox.">
        <Input
          type="number"
          min={0}
          max={100000}
          placeholder="No limit"
          value={value.recipients}
          onChange={(e) => set({ recipients: e.currentTarget.value })}
        />
      </Field>
      <Field
        label="Recipient domains"
        help="The only domains it writes to, one per line. *.example.com covers subdomains."
      >
        <Textarea
          mono
          spellCheck={false}
          placeholder={"example.com\n*.example.com"}
          value={value.domains}
          onChange={(e) => set({ domains: e.currentTarget.value })}
        />
      </Field>
    </>
  );
}

/** Limits where an agent or a key is created: off until a person asks for them. */
export function LimitChoice({
  writes,
  value,
  onValueChange,
}: {
  writes: boolean;
  value: LimitDraft;
  onValueChange: (value: LimitDraft) => void;
}) {
  const [limited, setLimited] = useState(false);
  const less = value.reads !== "everything";
  return (
    <div className="flex min-w-0 flex-col">
      {writes ? (
        <div className="flex min-w-0 flex-col gap-3">
          <Checkbox
            label="Limit what it writes"
            hint="Past a limit, messages wait for you."
            checked={limited}
            onChange={(e) => {
              setLimited(e.currentTarget.checked);
              if (!e.currentTarget.checked) onValueChange({ ...value, ...UNLIMITED });
            }}
          />
          <Reveal open={limited}>
            <div className="flex flex-col gap-5 pb-4">
              <LimitInputs value={value} onValueChange={onValueChange} />
            </div>
          </Reveal>
        </div>
      ) : null}
      <div className="flex min-w-0 flex-col gap-3">
        <Checkbox
          label="Limit what it reads"
          hint="Less of what a stranger writes reaches it."
          checked={less}
          onChange={(e) =>
            onValueChange({ ...value, reads: e.currentTarget.checked ? "text" : "everything" })
          }
        />
        <Reveal open={less}>
          <RadioGroup
            label="It reads of received mail"
            value={less ? value.reads : "text"}
            onValueChange={(reads) => onValueChange({ ...value, reads })}
            options={LESS}
          />
        </Reveal>
      </div>
    </div>
  );
}

interface Limited {
  name: string;
  writes: boolean;
  limits: Limits;
  save: (limits: Limits) => Promise<unknown>;
}

function LimitsForm({ name, writes, limits, save, onDone }: Limited & { onDone: () => void }) {
  const [draft, setDraft] = useState(draftOf(limits));
  const change = useAction({
    run: () => save(limitsOf(draft, writes)),
    done: () => `Saved the limits of ${name}`,
    onDone,
  });
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        change.mutate();
      }}
    >
      <Dialog.Header>
        <Dialog.Title>{`Limits of ${name}`}</Dialog.Title>
        {writes ? (
          <Dialog.Description>Past a limit, messages wait for you.</Dialog.Description>
        ) : null}
      </Dialog.Header>
      <Dialog.Body>
        <FormError title="The limits were not saved." error={change.error} />
        {writes ? <LimitInputs value={draft} onValueChange={setDraft} /> : null}
        <RadioGroup
          label="It reads of received mail"
          value={draft.reads}
          onValueChange={(reads) => setDraft({ ...draft, reads })}
          options={READS}
        />
      </Dialog.Body>
      <Dialog.Footer>
        <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
        <Button variant="primary" type="submit" loading={change.isPending}>
          Save limits
        </Button>
      </Dialog.Footer>
    </form>
  );
}

/** Changes the limits of an agent or a key that exists. Its form starts from them each time it opens. */
export function EditLimits({
  open,
  onOpenChange,
  ...limited
}: Limited & { open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Popup>
        <LimitsForm {...limited} onDone={() => onOpenChange(false)} />
      </Dialog.Popup>
    </Dialog.Root>
  );
}
