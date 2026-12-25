import { useQuery } from "@tanstack/react-query";
import { PenLine } from "lucide-react";
import { useId, useRef, useState } from "react";
import { ask, client, type Finding, type Message, type NewMessage } from "../api.ts";
import { Alert, Button, cx, Dialog, Kbd, Tooltip, useShortcut } from "../kit/index.ts";
import { threadPath } from "../paths.ts";
import { instanceQuery } from "../queries.ts";
import { FormError, submitKeys, useAction, useRole } from "../ui.tsx";
import { sendingPath } from "./sending-model.ts";

const LINE = "flex items-center gap-3 border-line border-b px-5";
const INNER = "h-11 w-full min-w-0 bg-transparent text-ink outline-none pointer-coarse:text-[16px]";

/**
 * Sends what a person writes. What cannot be taken back, such as a card
 * number, is said once first, and the next try sends the message.
 */
export function useSend({
  done,
  onDone,
}: {
  done?: (message: Message) => string;
  onDone: (message: Message) => void;
}) {
  const [findings, setFindings] = useState<Finding[]>([]);
  const send = useAction({
    run: async (body: NewMessage) => {
      if (!findings.length) {
        const found = (await ask(client.POST("/v1/messages/check", { body }))).findings;
        setFindings(found);
        if (found.length) return undefined;
      }
      return ask(client.POST("/v1/messages", { body }));
    },
    done: (message) => (message && done ? done(message) : ""),
    onDone: (message) => {
      if (!message) return;
      setFindings([]);
      onDone(message);
    },
  });
  return { send, findings, changed: () => setFindings([]) };
}

export const Findings = ({ of }: { of: Finding[] }) =>
  of.length ? (
    <Alert tone="warn" title={of.map((f) => f.detail).join(". ")}>
      Mail cannot be taken back.
    </Alert>
  ) : null;

/** A new message from an inbox. It leaves at once, unless two people approve what the inbox sends. */
export function Compose({
  from,
  onNavigate,
}: {
  from: string;
  onNavigate: (href: string) => void;
}) {
  const sendingOff = useQuery(instanceQuery()).data?.sending === "off";
  const admin = useRole("admin");
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState({ to: "", subject: "", text: "" });
  const set = (next: Partial<typeof draft>) => {
    setDraft({ ...draft, ...next });
    changed();
  };
  const first = useRef<HTMLInputElement>(null);
  const id = useId();
  const { send, findings, changed } = useSend({
    done: (m) =>
      m.status === "waiting_approval"
        ? "Another person approves it before it leaves"
        : `Sending to ${m.to.map((a) => a.address).join(", ")}`,
    onDone: (m) => {
      setOpen(false);
      setDraft({ to: "", subject: "", text: "" });
      onNavigate(threadPath(m.thread_id, m.id));
    },
  });
  useShortcut({
    keys: "c",
    description: "Compose",
    group: "Mail",
    run: () => setOpen(true),
  });
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (next) return;
        send.reset();
        changed();
      }}
    >
      <Tooltip label="Compose" keys="c">
        <Button variant="primary" onClick={() => setOpen(true)}>
          <PenLine size={15} aria-hidden />
          <span className="max-sm:sr-only">Compose</span>
        </Button>
      </Tooltip>
      <Dialog.Popup wide initialFocus={first}>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            send.mutate({
              from,
              to: draft.to.split(/[\s,;]+/).filter(Boolean),
              subject: draft.subject.trim(),
              text: draft.text,
            });
          }}
        >
          <div className={cx(LINE, "min-h-12 gap-2 [&>h2]:shrink-0")}>
            <Dialog.Title>New message</Dialog.Title>
            <span className="min-w-0 truncate text-muted">{`from ${from}`}</span>
          </div>
          {send.error || findings.length || sendingOff ? (
            <div className="flex flex-col gap-3 border-line border-b px-5 py-3">
              <FormError title="The message was not sent." error={send.error} />
              <Findings of={findings} />
              {sendingOff ? (
                <Alert
                  title="Sending is off, so only inboxes of this instance receive it."
                  action={
                    admin ? (
                      <Button size="sm" onClick={() => onNavigate(sendingPath())}>
                        Set up sending
                      </Button>
                    ) : undefined
                  }
                />
              ) : null}
            </div>
          ) : null}
          <div className={LINE}>
            <label className="w-14 shrink-0 text-muted" htmlFor={`${id}-to`}>
              To
            </label>
            <input
              id={`${id}-to`}
              ref={first}
              required
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              className={INNER}
              value={draft.to}
              onChange={(e) => set({ to: e.currentTarget.value })}
            />
          </div>
          <div className={LINE}>
            <label className="w-14 shrink-0 text-muted" htmlFor={`${id}-subject`}>
              Subject
            </label>
            <input
              id={`${id}-subject`}
              dir="auto"
              required
              autoComplete="off"
              className={INNER}
              value={draft.subject}
              onChange={(e) => set({ subject: e.currentTarget.value })}
            />
          </div>
          <textarea
            dir="auto"
            required
            aria-label="Message"
            className="field-sizing-content scroll-quiet block max-h-[50dvh] min-h-56 w-full resize-none bg-transparent px-5 py-4 text-read outline-none pointer-coarse:text-[16px]"
            value={draft.text}
            onChange={(e) => set({ text: e.currentTarget.value })}
            onKeyDown={submitKeys}
          />
          <Dialog.Footer>
            <Kbd keys="mod+enter" className="mr-1 pointer-coarse:hidden" />
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={send.isPending}>
              {findings.length ? "Send anyway" : "Send message"}
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
