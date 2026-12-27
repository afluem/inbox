import { useQuery } from "@tanstack/react-query";
import { PenLine } from "lucide-react";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import {
  ApiError,
  ask,
  client,
  type Finding,
  fieldError,
  type Message,
  type NewMessage,
} from "../api.ts";
import {
  Alert,
  Button,
  cx,
  Dialog,
  Fault,
  Form,
  Kbd,
  Tooltip,
  useFault,
  useShortcut,
} from "../kit/index.ts";
import { threadPath } from "../paths.ts";
import { instanceQuery } from "../queries.ts";
import { FormError, submitKeys, useAction, useRole } from "../ui.tsx";
import { sendingPath } from "./sending-model.ts";

const LINE = "flex items-center gap-3 border-line border-b px-5";
const INNER =
  "h-11 min-w-24 flex-1 bg-transparent text-ink outline-none pointer-coarse:text-[16px]";

/** How long a warning is on screen before the next try sends the message, so that a key pressed twice does not send through it. */
const READ_MS = 600;

/**
 * Sends what a person writes. What cannot be taken back, such as a card
 * number, is said once first, and the next try sends the message.
 * `reading` is true while a warning has just come, and a try then does nothing.
 */
export function useSend({
  done,
  onDone,
}: {
  done?: (message: Message) => string;
  onDone: (message: Message) => void;
}) {
  const [findings, setFindings] = useState<Finding[]>([]);
  const [reading, setReading] = useState(false);
  const since = useRef(0);
  useEffect(() => {
    if (!reading) return;
    const timer = setTimeout(() => setReading(false), READ_MS);
    return () => clearTimeout(timer);
  }, [reading]);
  const send = useAction({
    run: async (body: NewMessage) => {
      if (Date.now() - since.current < READ_MS) return undefined;
      if (!findings.length) {
        const found = (await ask(client.POST("/v1/messages/check", { body }))).findings;
        setFindings(found);
        if (found.length) {
          since.current = Date.now();
          setReading(true);
          return undefined;
        }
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
  const changed = () => {
    since.current = 0;
    setReading(false);
    setFindings([]);
  };
  return { send, findings, reading, changed };
}

export const Findings = ({ of }: { of: Finding[] }) =>
  of.length ? (
    <Alert tone="warn" title={of.map((f) => f.detail).join(". ")}>
      Mail cannot be taken back.
    </Alert>
  ) : null;

/** The addresses a person wrote on one line, apart by commas, semicolons or lines. */
export const addressesOf = (line: string) =>
  line
    .split(/[,;\n]+/)
    .map((address) => address.trim())
    .filter(Boolean);

/** What is wrong with the addresses of a message, in one sentence. It names the wrong ones only when others of what was typed are right. */
export function wrongAddresses(error: unknown, typed: string[] = []): string | undefined {
  const said = fieldError(error, "to");
  if (!said || !(error instanceof ApiError)) return said;
  const wrong = [...error.message.matchAll(/"([^"]*)" is not an email address/g)].map((m) => m[1]);
  if (!wrong.length) return said;
  if (wrong.length === typed.length) {
    return wrong.length === 1 ? "Not an email address" : "Not email addresses";
  }
  return `Not an email address: ${wrong.join(", ")}`;
}

/**
 * What is wrong with one field of a new message. It stands at the end of the
 * line of its field, which keeps its height, so nothing under it moves.
 */
const Wrong = ({
  id,
  className,
  children,
}: {
  id: string;
  className?: string;
  children: ReactNode;
}) => (
  <div className={cx("arrive max-w-[60%] shrink-0 max-sm:max-w-[45%]", className)}>
    <Fault id={id}>{children}</Fault>
  </div>
);

/** A new message from an inbox. It leaves at once, unless two people approve what the inbox sends. */
export function Compose({
  from,
  quiet,
  onNavigate,
}: {
  from: string;
  /** Whether another button of the page is the filled one. */
  quiet?: boolean;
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
  const { send, findings, reading, changed } = useSend({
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
  const refused = wrongAddresses(send.error, addressesOf(draft.to));
  useEffect(() => {
    if (refused) first.current?.focus();
  }, [refused]);
  const [toLine, toFault] = useFault<HTMLDivElement>();
  const [subjectLine, subjectFault] = useFault<HTMLDivElement>();
  const [textBox, textFault] = useFault<HTMLDivElement>();
  const wrong = refused ?? toFault;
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
        <Button variant={quiet ? "secondary" : "primary"} onClick={() => setOpen(true)}>
          <PenLine size={15} aria-hidden />
          <span className="max-sm:sr-only">Compose</span>
        </Button>
      </Tooltip>
      <Dialog.Popup wide initialFocus={first}>
        <Form
          onSubmit={() => {
            if (reading) return;
            send.mutate({
              from,
              to: addressesOf(draft.to),
              subject: draft.subject.trim(),
              text: draft.text,
            });
          }}
        >
          <div className={cx(LINE, "min-h-12 gap-2 [&>h2]:shrink-0 [&>h2]:whitespace-nowrap")}>
            <Dialog.Title>New message</Dialog.Title>
            <span className="min-w-0 truncate text-muted">{`from ${from}`}</span>
          </div>
          <div ref={toLine} className={LINE}>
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
              aria-invalid={wrong ? true : undefined}
              aria-describedby={wrong ? `${id}-wrong` : undefined}
              className={INNER}
              value={draft.to}
              onChange={(e) => set({ to: e.currentTarget.value })}
            />
            {wrong ? <Wrong id={`${id}-wrong`}>{wrong}</Wrong> : null}
          </div>
          <div ref={subjectLine} className={LINE}>
            <label className="w-14 shrink-0 text-muted" htmlFor={`${id}-subject`}>
              Subject
            </label>
            <input
              id={`${id}-subject`}
              dir="auto"
              required
              autoComplete="off"
              aria-invalid={subjectFault ? true : undefined}
              aria-describedby={subjectFault ? `${id}-subject-wrong` : undefined}
              className={INNER}
              value={draft.subject}
              onChange={(e) => set({ subject: e.currentTarget.value })}
            />
            {subjectFault ? <Wrong id={`${id}-subject-wrong`}>{subjectFault}</Wrong> : null}
          </div>
          <div ref={textBox} className="relative">
            <textarea
              dir="auto"
              required
              aria-label="Message"
              aria-invalid={textFault ? true : undefined}
              aria-describedby={textFault ? `${id}-text-wrong` : undefined}
              placeholder="Message"
              className="field-sizing-content scroll-quiet block max-h-[50dvh] min-h-56 w-full resize-none bg-transparent px-5 py-4 text-read outline-none pointer-coarse:text-[16px]"
              value={draft.text}
              onChange={(e) => set({ text: e.currentTarget.value })}
              onKeyDown={submitKeys}
            />
            {textFault ? (
              <Wrong
                id={`${id}-text-wrong`}
                className="pointer-events-none absolute top-[19px] right-5"
              >
                {textFault}
              </Wrong>
            ) : null}
          </div>
          {(send.error && !refused) || findings.length || sendingOff ? (
            <div className="flex flex-col gap-3 px-5 pb-4">
              <FormError title="The message was not sent." error={send.error} fields={["to"]} />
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
          <Dialog.Footer>
            <Kbd keys="mod+enter" className="mr-1 pointer-coarse:hidden" />
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button
              variant="primary"
              type="submit"
              loading={send.isPending}
              aria-disabled={reading || undefined}
            >
              {findings.length ? "Send anyway" : "Send message"}
            </Button>
          </Dialog.Footer>
        </Form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
