import { useQuery } from "@tanstack/react-query";
import { Ellipsis, Plus } from "lucide-react";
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
  type Column,
  DataTable,
  Dialog,
  EmptyState,
  Field,
  Input,
  Legend,
  Menu,
  PageHeader,
  PageIcon,
  SecretDialog,
  Status,
  Timestamp,
} from "../kit/index.ts";
import { webhooksQuery } from "../queries.ts";
import {
  Confirm,
  FormError,
  InboxScope,
  LoadFailed,
  Proof,
  Scope,
  useAction,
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
        <form
          onSubmit={(event) => {
            event.preventDefault();
            save.mutate();
          }}
        >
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
            <fieldset>
              <Legend>Events</Legend>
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
            </fieldset>
            <InboxScope value={inboxes} onValueChange={setInboxes} />
            <fieldset>
              <Legend>Masked mail</Legend>
              <Checkbox
                label="Send originals"
                hint="The events carry what the rules of an inbox mask. Leave this off when an agent reads them."
                checked={originals}
                onChange={(e) => setOriginals(e.currentTarget.checked)}
              />
            </fieldset>
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={save.isPending}>
              {action}
            </Button>
          </Dialog.Footer>
        </form>
        <Proof before={save} />
      </Dialog.Popup>
    </Dialog.Root>
  );
}

function CreateWebhook() {
  const [open, setOpen] = useState(false);
  const [created, setCreated] = useState<CreatedWebhook>();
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

function LastDelivery({ webhook }: { webhook: Webhook }) {
  const last = webhook.last_delivery;
  if (webhook.status === "stopped") return <Status status="fail">Stopped</Status>;
  if (webhook.disabled_reason) return <Status status="unknown">Off</Status>;
  if (!last) return <span className="text-muted">None yet</span>;
  if (last.state === "delivered") return <Status status="ok">Delivered</Status>;
  if (last.state === "failed") return <Status status="fail">Failed</Status>;
  return (
    <Status status={last.error ? "warn" : "info"}>{last.error ? "Retrying" : "Sending"}</Status>
  );
}

/** Whether its events carry what an inbox masks for agents. */
const Mail = ({ webhook }: { webhook: Webhook }) =>
  webhook.originals ? <span className="text-ink">Originals</span> : "Stays masked";

/** A webhook the instance turned off for failing: why, when, and the way back. */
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
      {[webhook.disabled_reason, webhook.last_error].filter(Boolean).join(": ")}
      {webhook.disabled_at ? (
        <>
          {". Stopped "}
          <Timestamp value={webhook.disabled_at}>{when(webhook.disabled_at)}</Timestamp>
        </>
      ) : null}
      {waiting ? `. ${plural(waiting, "event waits", "events wait")} for it` : null}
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
      <Menu.Root>
        <Menu.Trigger
          render={
            <Button
              size="sm"
              variant="ghost"
              iconOnly
              aria-label={`Actions for ${webhook.url}`}
              loading={test.isPending || turn.isPending || remove.isPending}
            />
          }
        >
          <Ellipsis size={16} aria-hidden />
        </Menu.Trigger>
        <Menu.Popup align="end">
          <Menu.Item onClick={() => setAsked("edit")}>Edit</Menu.Item>
          {off ? null : <Menu.Item onClick={() => test.mutate()}>Send test event</Menu.Item>}
          <Menu.Item onClick={() => turn.mutate(off)}>{off ? "Turn on" : "Turn off"}</Menu.Item>
          <Menu.Separator />
          <Menu.Item variant="danger" onClick={() => setAsked("delete")}>
            Delete webhook
          </Menu.Item>
        </Menu.Popup>
      </Menu.Root>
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
  useTitle("Webhooks");
  const columns: Column<Webhook>[] = [
    {
      id: "url",
      header: "URL",
      cell: (w) => <span title={w.url}>{w.url}</span>,
      detail: (w) => w.disabled_reason ?? w.last_delivery?.error ?? w.events.join(", "),
      brief: (w) => (
        <span className="flex items-center gap-3">
          <LastDelivery webhook={w} />
          {w.originals ? <Mail webhook={w} /> : null}
        </span>
      ),
    },
    {
      id: "inboxes",
      header: "Inboxes",
      width: 208,
      wide: true,
      cell: (w) => <Scope ids={w.inboxes} />,
    },
    {
      id: "masked",
      header: "Masked mail",
      width: 128,
      wide: true,
      cell: (w) => <Mail webhook={w} />,
    },
    {
      id: "last",
      header: "Last event",
      width: 120,
      wide: true,
      cell: (w) => <LastDelivery webhook={w} />,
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
  return (
    <>
      <PageHeader title="Webhooks" count={list.data?.data.length} actions={<CreateWebhook />} />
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
          loading={list.isPending}
          empty={<EmptyState icon={<PageIcon name="hook" />} title="No webhooks yet." />}
        />
      )}
      <Screening />
    </>
  );
}
