import { Alert, Button, Dialog, Field, Input } from "@afluem/react";
import { useQuery } from "@tanstack/react-query";
import { PenLine } from "lucide-react";
import { useRef, useState } from "react";
import { ask, client } from "../api.ts";
import { threadPath } from "../paths.ts";
import { instanceQuery } from "../queries.ts";
import { FormError, Textarea, useAction } from "../ui.tsx";
import { sendingPath } from "./sending-model.ts";

/** A new message from an inbox. A person wrote it, so nobody approves it. */
export function WriteMessage({
  from,
  onNavigate,
}: {
  from: string;
  onNavigate: (href: string) => void;
}) {
  const sendingOff = useQuery(instanceQuery()).data?.sending === "off";
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState({ to: "", subject: "", text: "" });
  const set = (next: Partial<typeof draft>) => setDraft({ ...draft, ...next });
  const first = useRef<HTMLInputElement>(null);
  const send = useAction({
    run: () =>
      ask(
        client.POST("/v1/messages", {
          body: {
            from,
            to: draft.to.split(/[\s,;]+/).filter(Boolean),
            subject: draft.subject.trim(),
            text: draft.text,
          },
        }),
      ),
    done: (m) => `Sending to ${m.to.map((a) => a.address).join(", ")}`,
    onDone: (m) => {
      setOpen(false);
      onNavigate(threadPath(m.thread_id, m.id));
    },
  });
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) send.reset();
      }}
    >
      <Dialog.Trigger render={<Button variant="primary" />}>
        <PenLine size={16} aria-hidden />
        Write message
      </Dialog.Trigger>
      <Dialog.Popup initialFocus={first}>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            send.mutate();
          }}
        >
          <Dialog.Body className="af-form">
            <Dialog.Title>New message</Dialog.Title>
            <FormError title="The message was not sent." error={send.error} />
            {sendingOff ? (
              <Alert
                title="Sending is off, so only inboxes of this instance receive it."
                action={
                  <Button size="sm" onClick={() => onNavigate(sendingPath())}>
                    Set up sending
                  </Button>
                }
              />
            ) : null}
            <Field label="To">
              <Input
                ref={first}
                mono
                required
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                placeholder="ana@example.com"
                value={draft.to}
                onChange={(e) => set({ to: e.currentTarget.value })}
              />
            </Field>
            <Field label="Subject">
              <Input
                required
                autoComplete="off"
                value={draft.subject}
                onChange={(e) => set({ subject: e.currentTarget.value })}
              />
            </Field>
            <Field label="Message">
              <Textarea
                required
                tall
                value={draft.text}
                onChange={(e) => set({ text: e.currentTarget.value })}
              />
            </Field>
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={send.isPending}>
              Send message
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
