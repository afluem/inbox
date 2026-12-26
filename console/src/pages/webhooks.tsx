import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useRef, useState } from "react";
import {
  ask,
  type CreatedWebhook,
  client,
  fieldError,
  type Webhook,
  type WebhookEvent,
} from "../api.ts";
import { plural, when } from "../format.ts";
import {
  Alert,
  Button,
  Checkbox,
  Choices,
  type Column,
  DataTable,
  Dialog,
  EmptyState,
  Field,
  Form,
  Input,
  Loading,
  Menu,
  PageHeader,
  SecretDialog,
  Status,
  Timestamp,
} from "../kit/index.ts";
import { screeningQuery, webhooksQuery } from "../queries.ts";
import {
  Confirm,
  FormError,
  InboxScope,
  LoadFailed,
  Proved,
  RowMenu,
  Scope,
  useAction,
  useOpener,
  useSettled,
  useTitle,
} from "../ui.tsx";
import { Screening } from "./screening.tsx";

const EVENTS: { value: WebhookEvent; label: string }[] = [
  { value: "message.received", label: "A message arrived" },
  { value: "message.held", label: "A message is held" },
  { value: "message.waiting_approval", label: "A message waits for approval" },
  { value: "message.rejected", label: "A person rejected a message" },
  { value: "message.sent", label: "A message was sent" },
  { value: "message.failed", label: "A message was not sent" },
  { value: "message.bounced", label: "A sent message came back" },
];

/** Creates a webhook, or changes one, which keeps its secret. */
function WebhookDialog({
  webhook,
  open,
  onOpenChange,
  onCreated,
}: {
  webhook?: Webhook;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated?: (webhook: CreatedWebhook) => void;
}) {
  const [url, setURL] = useState(webhook?.url ?? "");
  const [events, setEvents] = useState<string[]>(webhook?.events ?? ["message.received"]);
  const [inboxes, setInboxes] = useState(webhook?.inboxes ?? []);
  const [originals, setOriginals] = useState(webhook?.originals ?? false);
  const first = useRef<HTMLInputElement>(null);
  const action = webhook ? "Save webhook" : "Create webhook";
  const save = useAction({
    run: async () => {
      const body = { url: url.trim(), events: events as WebhookEvent[], inboxes, originals };
      if (!webhook) return onCreated?.(await ask(client.POST("/v1/webhooks", { body })));
      await ask(client.PATCH("/v1/webhooks/{id}", { params: { path: { id: webhook.id } }, body }));
    },
    onDone: () => onOpenChange(false),
  });
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Popup initialFocus={first}>
        <Proved before={save}>
          <Form onSubmit={() => save.mutate()}>
            <Dialog.Header>
              <Dialog.Title>{webhook ? "Edit webhook" : "Create webhook"}</Dialog.Title>
            </Dialog.Header>
            <Dialog.Body>
              <FormError title="The webhook was not saved." error={save.error} fields={["url"]} />
              <Field label="URL" error={fieldError(save.error, "url")}>
                <Input
                  ref={first}
                  required
                  mono
                  type="url"
                  autoComplete="off"
                  placeholder="https://example.com/hooks/mail"
                  value={url}
                  onChange={(e) => setURL(e.currentTarget.value)}
                />
              </Field>
              <Choices label="Events" missing="Choose an event.">
                {EVENTS.map(({ value, label }) => (
                  <Checkbox
                    key={value}
                    label={label}
                    checked={events.includes(value)}
                    required={events.length === 0}
                    onChange={(e) =>
                      setEvents(
                        e.currentTarget.checked
                          ? [...events, value]
                          : events.filter((event) => event !== value),
                      )
                    }
                  />
                ))}
              </Choices>
              <InboxScope value={inboxes} onValueChange={setInboxes} />
              <Checkbox
                label="Send what inboxes mask"
                hint="Leave this off when an agent reads the events."
                checked={originals}
                onChange={(e) => setOriginals(e.currentTarget.checked)}
              />
            </Dialog.Body>
            <Dialog.Footer>
              <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
              <Button variant="primary" type="submit" loading={save.isPending}>
                {action}
              </Button>
            </Dialog.Footer>
          </Form>
        </Proved>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

function CreateWebhook() {
  const [open, setOpen] = useState(false);
  const [created, setCreated] = useState<CreatedWebhook>();
  useOpener("create-webhook", () => setOpen(true));
  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        <Plus size={16} aria-hidden />
        Create webhook
      </Button>
      {open ? <WebhookDialog open onOpenChange={setOpen} onCreated={setCreated} /> : null}
      <SecretDialog
        open={created !== undefined}
        onClose={() => setCreated(undefined)}
        title="Webhook created"
        noun="secret"
        secret={created?.secret ?? ""}
      >
        <p className="text-muted">
          Verifies the signature of each request, as in Standard Webhooks.
        </p>
      </SecretDialog>
    </>
  );
}

/** What is wrong with a webhook; nothing while its events arrive. */
function troubleOf({ status, disabled_reason, last_delivery: last }: Webhook) {
  if (status === "stopped") return { kind: "fail", word: "Stopped" } as const;
  if (disabled_reason) return { kind: "unknown", word: "Off" } as const;
  if (last?.state === "failed") return { kind: "fail", word: "Failed" } as const;
  if (last?.error && last.state !== "delivered") return { kind: "warn", word: "Retrying" } as const;
  return undefined;
}

function Trouble({ webhook }: { webhook: Webhook }) {
  const trouble = troubleOf(webhook);
  return trouble ? <Status status={trouble.kind}>{trouble.word}</Status> : null;
}

const sentence = (text: string) =>
  `${text.charAt(0).toUpperCase()}${text.slice(1).replace(/[.\s]+$/, "")}. `;

/** Whether the reason already says what the last error says, so it is not said twice. */
const says = (reason: string, error: string) =>
  reason.toLowerCase().includes(error.toLowerCase().replace(/[.\s]+$/, ""));

/** A webhook the instance turned off for failing: why, after how many tries, when, and the way back, each in a sentence of its own. */
function Stopped({ webhook }: { webhook: Webhook }) {
  const turnOn = useAction({
    run: () =>
      ask(
        client.PATCH("/v1/webhooks/{id}", {
          params: { path: { id: webhook.id } },
          body: { enabled: true },
        }),
      ),
    done: () => "Turned on the webhook",
    failed: "The webhook did not change.",
  });
  const waiting = webhook.waiting_events ?? 0;
  const tries = webhook.failed_tries ?? 0;
  return (
    <Alert
      tone="fail"
      title={`${webhook.url} stopped receiving events`}
      action={
        <Button size="sm" loading={turnOn.isPending} onClick={() => turnOn.mutate()}>
          Turn on
        </Button>
      }
    >
      {webhook.disabled_reason ? sentence(webhook.disabled_reason) : null}
      {webhook.last_error && !says(webhook.disabled_reason ?? "", webhook.last_error)
        ? sentence(webhook.last_error)
        : null}
      {tries ? `${plural(tries, "try", "tries")} failed. ` : null}
      {webhook.disabled_at ? (
        <>
          {"It stopped "}
          <Timestamp value={webhook.disabled_at}>{when(webhook.disabled_at)}</Timestamp>
          {". "}
        </>
      ) : null}
      {waiting ? `${plural(waiting, "event waits", "events wait")} for it.` : null}
    </Alert>
  );
}

function Actions({ webhook }: { webhook: Webhook }) {
  const [asked, setAsked] = useState<"edit" | "delete">();
  const params = { path: { id: webhook.id } };
  const test = useAction({
    run: () => ask(client.POST("/v1/webhooks/{id}/test", { params })),
    done: () => "Sent a test event",
    failed: "The test event was not sent.",
  });
  const turn = useAction({
    run: (enabled: boolean) =>
      ask(client.PATCH("/v1/webhooks/{id}", { params, body: { enabled } })),
    done: (_, enabled) => (enabled ? "Turned on the webhook" : "Turned off the webhook"),
    failed: "The webhook did not change.",
  });
  const remove = useAction({
    run: () => ask(client.DELETE("/v1/webhooks/{id}", { params })),
    done: () => "Deleted the webhook",
    failed: "The webhook was not deleted.",
  });
  const close = (open: boolean) => {
    if (!open) setAsked(undefined);
  };
  const off = Boolean(webhook.disabled_reason);
  return (
    <>
      <RowMenu of={webhook.url} loading={test.isPending || turn.isPending || remove.isPending}>
        <Menu.Item onClick={() => setAsked("edit")}>Edit</Menu.Item>
        {off ? null : <Menu.Item onClick={() => test.mutate()}>Send test event</Menu.Item>}
        <Menu.Item onClick={() => turn.mutate(off)}>{off ? "Turn on" : "Turn off"}</Menu.Item>
        <Menu.Separator />
        <Menu.Item variant="danger" onClick={() => setAsked("delete")}>
          Delete
        </Menu.Item>
      </RowMenu>
      {asked === "edit" ? <WebhookDialog webhook={webhook} open onOpenChange={close} /> : null}
      <Confirm
        open={asked === "delete"}
        onOpenChange={close}
        title="Delete webhook?"
        action="Delete webhook"
        onConfirm={() => remove.mutate()}
      >
        {`${webhook.url} gets no more events.`}
      </Confirm>
    </>
  );
}

export function WebhooksPage() {
  const list = useQuery(webhooksQuery());
  const screening = useQuery(screeningQuery());
  const ready = useSettled(list, screening);
  useTitle("Webhooks");
  const columns: Column<Webhook>[] = [
    {
      id: "url",
      header: "URL",
      cell: (w) => w.url,
      detail: (w) =>
        (w.status === "stopped" ? undefined : w.last_delivery?.error) ??
        (w.originals ? "Sends what inboxes mask" : undefined),
      brief: (w) => (troubleOf(w) ? <Trouble webhook={w} /> : <Scope ids={w.inboxes} />),
    },
    {
      id: "inboxes",
      header: "Inboxes",
      width: 216,
      wide: true,
      cell: (w) => <Scope ids={w.inboxes} />,
    },
    {
      id: "status",
      header: "Status",
      width: 112,
      wide: true,
      cell: (w) => <Trouble webhook={w} />,
    },
    {
      id: "actions",
      header: "",
      width: 56,
      align: "end",
      control: true,
      cell: (w) => <Actions webhook={w} />,
    },
  ];
  if (!ready)
    return (
      <>
        <PageHeader title="Webhooks" actions={<CreateWebhook />} />
        <Loading label="the webhooks" />
      </>
    );
  return (
    <>
      <PageHeader title="Webhooks" actions={<CreateWebhook />} />
      {list.isError && !list.data ? <LoadFailed what="The webhooks" error={list.error} /> : null}
      {list.data?.data
        .filter((w) => w.status === "stopped")
        .map((w) => (
          <Stopped key={w.id} webhook={w} />
        ))}
      {list.isError && !list.data ? null : (
        <DataTable
          label="Webhooks"
          columns={columns}
          rows={list.data?.data ?? []}
          rowKey={(w) => w.id}
          empty={<EmptyState title="No webhooks yet." />}
        />
      )}
      <Screening />
    </>
  );
}
