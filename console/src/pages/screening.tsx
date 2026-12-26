import { useQuery } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { ask, client, fieldError, type ScreeningAnswer, type ScreeningHook } from "../api.ts";
import { when } from "../format.ts";
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Dialog,
  EmptyState,
  Field,
  Form,
  Input,
  KeyValue,
  Menu,
  RadioGroup,
  SecretDialog,
  Section,
  Status,
  Timestamp,
  useToast,
} from "../kit/index.ts";
import { screeningQuery } from "../queries.ts";
import {
  Confirm,
  FormError,
  InboxScope,
  LoadFailed,
  Proof,
  Proved,
  RowMenu,
  Scope,
  useAction,
} from "../ui.tsx";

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
        <Proved before={save}>
          <Form onSubmit={() => save.mutate()}>
            <Dialog.Header>
              <Dialog.Title>
                {hook.url ? "Edit screening program" : "Connect screening program"}
              </Dialog.Title>
            </Dialog.Header>
            <Dialog.Body>
              <FormError title="The program was not saved." error={save.error} fields={["url"]} />
              <Field
                label="URL"
                help="It gets the text, the addresses and the names of the files of each message."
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
              <Field label="Time to answer" help="Who sends the message waits for it.">
                <Input
                  required
                  type="number"
                  min={1}
                  max={10}
                  suffix="seconds"
                  value={seconds}
                  onChange={(e) => setSeconds(e.currentTarget.value)}
                />
              </Field>
              <RadioGroup
                label="Without an answer"
                value={unanswered}
                onValueChange={setUnanswered}
                options={[
                  { value: "let", label: "Let the message in" },
                  { value: "hold", label: "Hold the message" },
                ]}
              />
              <Checkbox
                label="Only watch"
                hint="Each message says what the program would have held, and none is held for it."
                checked={shadow}
                onChange={(e) => setShadow(e.currentTarget.checked)}
              />
            </Dialog.Body>
            <Dialog.Footer>
              <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
              <Button variant="primary" type="submit" loading={save.isPending}>
                {hook.url ? "Save program" : "Connect program"}
              </Button>
            </Dialog.Footer>
          </Form>
        </Proved>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

/** The last question that got no answer, and why. */
const Unanswered = ({ answer }: { answer: ScreeningAnswer }) => (
  <span className="flex flex-col gap-0.5">
    <span className="flex flex-wrap items-center gap-x-3">
      <Status status="warn">No answer</Status>
      <span className="text-muted text-sm">
        <Timestamp value={answer.at}>{when(answer.at)}</Timestamp>
      </span>
    </span>
    {answer.problem ? <span className="text-muted text-sm">{answer.problem}</span> : null}
  </span>
);

function Actions({ onEdit, onSecret }: { onEdit: () => void; onSecret: (secret: string) => void }) {
  const [asked, setAsked] = useState<"secret" | "stop">();
  const toast = useToast();
  const test = useAction({
    run: () => ask(client.POST("/v1/screening/test")),
    done: ({ action }) => (action === "unanswered" ? "" : "The program answered"),
    failed: "The program was not asked.",
    onDone: ({ action }) => {
      if (action === "unanswered") toast.add({ kind: "fail", title: "The program did not answer" });
    },
  });
  const renew = useAction({
    run: () => ask(client.POST("/v1/screening/secret")),
    failed: "The secret did not change.",
    onDone: ({ secret }) => onSecret(secret),
  });
  const stop = useAction({
    run: () => ask(client.DELETE("/v1/screening")),
    done: () => "Revoked the screening program",
    failed: "The program was not revoked.",
  });
  const close = (open: boolean) => {
    if (!open) setAsked(undefined);
  };
  return (
    <>
      <RowMenu
        of="the screening program"
        loading={test.isPending || renew.isPending || stop.isPending}
      >
        <Menu.Item onClick={onEdit}>Edit</Menu.Item>
        <Menu.Item onClick={() => test.mutate()}>Send test question</Menu.Item>
        <Menu.Item onClick={() => setAsked("secret")}>Make new secret</Menu.Item>
        <Menu.Separator />
        <Menu.Item variant="danger" onClick={() => setAsked("stop")}>
          Revoke
        </Menu.Item>
      </RowMenu>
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
        title="Revoke the screening program?"
        action="Revoke program"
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
      <Section id="screening" title="Screening program">
        <LoadFailed what="The screening program" error={query.error} />
      </Section>
    ) : null;
  return (
    <Section
      id="screening"
      title="Screening program"
      help="A program of yours can read received mail before agents do, and hold a message."
      aside={
        hook.url ? (
          <Actions onEdit={() => setEditing(true)} onSecret={setSecret} />
        ) : (
          <Button size="sm" onClick={() => setEditing(true)}>
            Connect program
          </Button>
        )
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
              { label: "URL", value: hook.url },
              { label: "Inboxes", value: <Scope ids={hook.inboxes} /> },
              ...(hook.unanswered === "hold"
                ? [{ label: "Without an answer", value: "The message is held" }]
                : []),
              ...(hook.shadow ? [{ label: "Only watches", value: "Nothing is held for it" }] : []),
              ...(hook.last?.action === "unanswered"
                ? [{ label: "Last answer", value: <Unanswered answer={hook.last} /> }]
                : []),
            ]}
          />
        </Card>
      ) : (
        <EmptyState title="No screening program." />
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
