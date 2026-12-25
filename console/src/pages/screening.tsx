import { useQuery } from "@tanstack/react-query";
import { Ellipsis } from "lucide-react";
import { useRef, useState } from "react";
import { ask, client, fieldError, type ScreeningAnswer, type ScreeningHook } from "../api.ts";
import { plural, when } from "../format.ts";
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Dialog,
  Field,
  Input,
  KeyValue,
  Legend,
  Menu,
  RadioGroup,
  SecretDialog,
  Section,
  Status,
  Timestamp,
} from "../kit/index.ts";
import { screeningQuery } from "../queries.ts";
import { Confirm, FormError, InboxScope, LoadFailed, Proof, Scope, useAction } from "../ui.tsx";

/** Connects the program that is asked about received mail, or changes how it is asked. */
function ScreeningDialog({
  hook,
  onClose,
  onSecret,
}: {
  hook: ScreeningHook;
  onClose: () => void;
  onSecret: (secret: string) => void;
}) {
  const [url, setURL] = useState(hook.url);
  const [inboxes, setInboxes] = useState(hook.inboxes);
  const [seconds, setSeconds] = useState(String(hook.timeout));
  const [unanswered, setUnanswered] = useState(hook.unanswered);
  const [shadow, setShadow] = useState(hook.shadow);
  const first = useRef<HTMLInputElement>(null);
  const save = useAction({
    run: () =>
      ask(
        client.PUT("/v1/screening", {
          body: { url: url.trim(), inboxes, timeout: Number(seconds), unanswered, shadow },
        }),
      ),
    onDone: (saved) => {
      onClose();
      if (saved.secret) onSecret(saved.secret);
    },
  });
  return (
    <Dialog.Root open onOpenChange={(open) => (open ? undefined : onClose())}>
      <Dialog.Popup initialFocus={first}>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            save.mutate();
          }}
        >
          <Dialog.Header>
            <Dialog.Title>
              {hook.url ? "Edit screening program" : "Connect screening program"}
            </Dialog.Title>
          </Dialog.Header>
          <Dialog.Body>
            <FormError title="The program was not saved." error={save.error} fields={["url"]} />
            <Field
              label="URL"
              help="Gets the text, the addresses and the names of the files of each message"
              error={fieldError(save.error, "url")}
            >
              <Input
                ref={first}
                required
                mono
                type="url"
                autoComplete="off"
                placeholder="https://example.com/screening"
                value={url}
                onChange={(e) => setURL(e.currentTarget.value)}
              />
            </Field>
            <InboxScope value={inboxes} onValueChange={setInboxes} />
            <Field
              label="Time to answer"
              help="1 to 10 seconds. Who sends the message waits for it"
            >
              <Input
                required
                type="number"
                min={1}
                max={10}
                suffix="seconds"
                className="max-w-40"
                value={seconds}
                onChange={(e) => setSeconds(e.currentTarget.value)}
              />
            </Field>
            <RadioGroup
              label="Without an answer"
              value={unanswered}
              onValueChange={setUnanswered}
              options={[
                { value: "let", label: "Go on", hint: "As if there were no program." },
                { value: "hold", label: "Hold the message", hint: "Until a person releases it." },
              ]}
            />
            <fieldset>
              <Legend>Trial</Legend>
              <Checkbox
                label="Only watch"
                hint="Each message says what the program would have held, and none is held for it."
                checked={shadow}
                onChange={(e) => setShadow(e.currentTarget.checked)}
              />
            </fieldset>
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={save.isPending}>
              {hook.url ? "Save program" : "Connect program"}
            </Button>
          </Dialog.Footer>
        </form>
        <Proof before={save} />
      </Dialog.Popup>
    </Dialog.Root>
  );
}

const SAID = {
  none: { status: "ok", word: "Nothing to hold" },
  hold: { status: "ok", word: "Asked to hold" },
  unanswered: { status: "warn", word: "No answer" },
} as const;

function Last({ answer }: { answer?: ScreeningAnswer }) {
  if (!answer) return <span className="text-muted">Not asked since the instance started</span>;
  const { status, word } = SAID[answer.action];
  return (
    <span className="flex flex-col gap-0.5">
      <span className="flex flex-wrap items-center gap-x-3">
        <Status status={status}>{word}</Status>
        <span className="text-muted text-sm">
          <Timestamp value={answer.at}>{when(answer.at)}</Timestamp>
          {`, after ${answer.seconds.toFixed(1)} s`}
        </span>
      </span>
      {answer.problem ? <span className="text-muted text-sm">{answer.problem}</span> : null}
    </span>
  );
}

function Actions({ onEdit, onSecret }: { onEdit: () => void; onSecret: (secret: string) => void }) {
  const [asked, setAsked] = useState<"secret" | "stop">();
  const test = useAction({
    run: () => ask(client.POST("/v1/screening/test")),
    done: ({ action }) => (action === "unanswered" ? "" : "The program answered"),
    failed: "The program was not asked.",
  });
  const renew = useAction({
    run: () => ask(client.POST("/v1/screening/secret")),
    failed: "The secret did not change.",
    onDone: ({ secret }) => onSecret(secret),
  });
  const stop = useAction({
    run: () => ask(client.DELETE("/v1/screening")),
    done: () => "Disconnected the screening program",
    failed: "The program was not disconnected.",
  });
  const close = (open: boolean) => {
    if (!open) setAsked(undefined);
  };
  return (
    <>
      <Menu.Root>
        <Menu.Trigger
          render={
            <Button
              size="sm"
              variant="ghost"
              iconOnly
              aria-label="Actions for the screening program"
              loading={test.isPending || renew.isPending || stop.isPending}
            />
          }
        >
          <Ellipsis size={16} aria-hidden />
        </Menu.Trigger>
        <Menu.Popup align="end">
          <Menu.Item onClick={onEdit}>Edit</Menu.Item>
          <Menu.Item onClick={() => test.mutate()}>Send test question</Menu.Item>
          <Menu.Item onClick={() => setAsked("secret")}>Make new secret</Menu.Item>
          <Menu.Separator />
          <Menu.Item variant="danger" onClick={() => setAsked("stop")}>
            Disconnect program
          </Menu.Item>
        </Menu.Popup>
      </Menu.Root>
      <Confirm
        open={asked === "secret"}
        onOpenChange={close}
        title="Make a new secret?"
        action="Make new secret"
        onConfirm={() => renew.mutate()}
      >
        The old one stops at once. Until the program has the new one, it cannot verify a question.
      </Confirm>
      <Confirm
        open={asked === "stop"}
        onOpenChange={close}
        title="Disconnect screening program?"
        action="Disconnect program"
        onConfirm={() => stop.mutate()}
      >
        It is asked about no more mail. What it held stays held until a person releases it.
      </Confirm>
      <Proof before={renew} />
    </>
  );
}

/** The program outside of the instance that is asked about received mail before an agent reads it. */
export function Screening() {
  const query = useQuery(screeningQuery());
  const [editing, setEditing] = useState(false);
  const [secret, setSecret] = useState("");
  const hook = query.data;
  if (!hook)
    return query.isError ? (
      <Section title="Screening program">
        <LoadFailed what="The screening program" error={query.error} />
      </Section>
    ) : null;
  return (
    <Section
      title="Screening program"
      aside={
        hook.url ? <Actions onEdit={() => setEditing(true)} onSecret={setSecret} /> : undefined
      }
    >
      {hook.problem ? (
        <Alert tone="warn" title="The program is not asked">
          {hook.problem}
        </Alert>
      ) : null}
      {hook.url ? (
        <Card flush>
          <KeyValue
            divided
            items={[
              { label: "URL", value: hook.url, mono: true },
              { label: "Inboxes", value: <Scope ids={hook.inboxes} /> },
              { label: "Time to answer", value: plural(hook.timeout, "second") },
              {
                label: "Without an answer",
                value: hook.unanswered === "hold" ? "The message is held" : "The message goes on",
              },
              {
                label: "What it does",
                value: hook.shadow
                  ? "Only watches. Nothing is held for it."
                  : "Can hold a message and write a note",
              },
              { label: "Last answer", value: <Last answer={hook.last} /> },
            ]}
          />
        </Card>
      ) : (
        <Card className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
          <p className="min-w-0 flex-1 basis-60 text-muted">
            Ask a program of yours about received mail before an agent can read it. It can hold a
            message and write a note, and nothing else.
          </p>
          <Button onClick={() => setEditing(true)}>Connect program</Button>
        </Card>
      )}
      {editing ? (
        <ScreeningDialog hook={hook} onClose={() => setEditing(false)} onSecret={setSecret} />
      ) : null}
      <SecretDialog
        open={secret !== ""}
        onClose={() => setSecret("")}
        title="Secret of the screening program"
        noun="secret"
        secret={secret}
      >
        <p className="text-muted">
          Verifies the signature of each question, as in Standard Webhooks.
        </p>
      </SecretDialog>
    </Section>
  );
}
