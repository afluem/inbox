import { useState } from "react";
import type { Limits, Usage } from "../api.ts";
import { plural } from "../format.ts";
import { Button, Checkbox, Dialog, Field, Input, Reveal, Textarea } from "../kit/index.ts";
import { FormError, useAction } from "../ui.tsx";

/** The limits of an agent or a key as a form holds them: an empty field is no limit. */
export interface LimitDraft {
  messages: string;
  recipients: string;
  domains: string;
}

export const NO_LIMITS: LimitDraft = { messages: "", recipients: "", domains: "" };

export const draftOf = (limits: Limits | undefined): LimitDraft => ({
  messages: limits?.daily_messages === undefined ? "" : String(limits.daily_messages),
  recipients: limits?.daily_new_recipients === undefined ? "" : String(limits.daily_new_recipients),
  domains: (limits?.recipient_domains ?? []).join("\n"),
});

/** The limits the API takes: what a field leaves empty is left out. */
export function limitsOf(draft: LimitDraft): Limits {
  const domains = draft.domains.split(/[\s,;]+/).filter(Boolean);
  return {
    ...(draft.messages.trim() ? { daily_messages: Number(draft.messages) } : {}),
    ...(draft.recipients.trim() ? { daily_new_recipients: Number(draft.recipients) } : {}),
    ...(domains.length ? { recipient_domains: domains } : {}),
  };
}

export const hasLimits = (limits: Limits | undefined) =>
  limits !== undefined &&
  (limits.daily_messages !== undefined ||
    limits.daily_new_recipients !== undefined ||
    (limits.recipient_domains ?? []).length > 0);

/** What an agent or a key wrote in the last 24 hours, against its limit where it has one. */
export function usageOf(limits: Limits | undefined, usage: Usage | undefined): string {
  const used = usage?.messages ?? 0;
  if (limits?.daily_messages === undefined) return used ? plural(used, "message") : "None";
  return `${used.toLocaleString("en-US")} of ${plural(limits.daily_messages, "message")}`;
}

/** The limits beside the one on messages, in one quiet line; "" when there are none. */
export function otherLimits(limits: Limits | undefined, usage: Usage | undefined): string {
  const domains = limits?.recipient_domains ?? [];
  return [
    limits?.daily_new_recipients === undefined
      ? ""
      : `${usage?.new_recipients ?? 0} of ${plural(limits.daily_new_recipients, "new recipient")}`,
    domains.length === 1 ? `Only to ${domains[0]}` : "",
    domains.length > 1 ? `Only to ${plural(domains.length, "domain")}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

/** The three limits of one agent or key. */
export function LimitInputs({
  value,
  onValueChange,
}: {
  value: LimitDraft;
  onValueChange: (value: LimitDraft) => void;
}) {
  const set = (next: Partial<LimitDraft>) => onValueChange({ ...value, ...next });
  return (
    <>
      <Field label="Messages a day" optional>
        <Input
          type="number"
          min={0}
          max={100000}
          suffix="messages"
          value={value.messages}
          onChange={(e) => set({ messages: e.currentTarget.value })}
        />
      </Field>
      <Field label="New recipients a day" help="Addresses that never wrote to the inbox" optional>
        <Input
          type="number"
          min={0}
          max={100000}
          suffix="addresses"
          value={value.recipients}
          onChange={(e) => set({ recipients: e.currentTarget.value })}
        />
      </Field>
      <Field
        label="Recipient domains"
        help="The only domains it writes to, one per line. *.example.com covers subdomains"
        optional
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
  value,
  onValueChange,
}: {
  /** Undefined while there are no limits. */
  value: LimitDraft | undefined;
  onValueChange: (value: LimitDraft | undefined) => void;
}) {
  return (
    <div className="flex min-w-0 flex-col">
      <Checkbox
        label="Limit what it writes"
        hint="Past a limit a message waits for you. It is never dropped."
        checked={value !== undefined}
        onChange={(e) => onValueChange(e.currentTarget.checked ? NO_LIMITS : undefined)}
      />
      <Reveal open={value !== undefined}>
        <div className="flex flex-col gap-5 pt-3 pb-1">
          <LimitInputs value={value ?? NO_LIMITS} onValueChange={onValueChange} />
        </div>
      </Reveal>
    </div>
  );
}

/** Changes the limits of an agent or a key that exists. */
export function EditLimits({
  name,
  limits,
  save,
}: {
  name: string;
  limits: Limits;
  save: (limits: Limits) => Promise<unknown>;
}) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(draftOf(limits));
  const change = useAction({
    run: () => save(limitsOf(draft)),
    done: () => `Saved the limits of ${name}`,
    onDone: () => setOpen(false),
  });
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (next) setDraft(draftOf(limits));
        else change.reset();
      }}
    >
      <Dialog.Trigger render={<Button size="sm" variant="ghost" />}>Limits</Dialog.Trigger>
      <Dialog.Popup>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            change.mutate();
          }}
        >
          <Dialog.Header>
            <Dialog.Title>{`Limits of ${name}`}</Dialog.Title>
            <Dialog.Description>
              Past a limit a message waits for you. It is never dropped.
            </Dialog.Description>
          </Dialog.Header>
          <Dialog.Body>
            <FormError title="The limits were not saved." error={change.error} />
            <LimitInputs value={draft} onValueChange={setDraft} />
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={change.isPending}>
              Save limits
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
