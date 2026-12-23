import {
  Button,
  Checkbox,
  type Column,
  DataTable,
  Dialog,
  EmptyState,
  Field,
  Input,
  Menu,
  PageHeader,
  PageIcon,
  SecretDialog,
  Status,
} from "@afluem/react";
import { useQuery } from "@tanstack/react-query";
import { Ellipsis, Plus } from "lucide-react";
import { useRef, useState } from "react";
import { ask, type CreatedWebhook, client, type Webhook, type WebhookEvent } from "../api.ts";
import { webhooksQuery } from "../queries.ts";
import {
  Confirm,
  FormError,
  InboxScope,
  LoadFailed,
  useAction,
  usePhone,
  useScopeText,
  useTitle,
} from "../ui.tsx";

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
  const first = useRef<HTMLInputElement>(null);
  const action = webhook ? "Save webhook" : "Create webhook";
  const save = useAction({
    run: async () => {
      const body = { url: url.trim(), events: events as WebhookEvent[], inboxes };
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
          <Dialog.Body className="af-form">
            <Dialog.Title>{webhook ? "Edit webhook" : "Create webhook"}</Dialog.Title>
            <FormError title="The webhook was not saved." error={save.error} />
            <Field label="URL">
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
            <fieldset className="af-choices">
              <legend className="af-field-label mb-2">Events</legend>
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
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={save.isPending}>
              {action}
            </Button>
          </Dialog.Footer>
        </form>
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
        onOpenChange={(next) => {
          if (!next) setCreated(undefined);
        }}
        title="Webhook created"
        noun="secret"
        secret={created?.secret ?? ""}
      >
        Verifies the signature of each request, as in Standard Webhooks.
      </SecretDialog>
    </>
  );
}

function LastDelivery({ webhook }: { webhook: Webhook }) {
  const last = webhook.last_delivery;
  if (webhook.disabled_reason)
    return (
      <Status status={webhook.disabled_reason === "Turned off" ? "unknown" : "fail"}>Off</Status>
    );
  if (!last) return <span className="af-muted">None yet</span>;
  if (last.state === "delivered") return <Status status="ok">Delivered</Status>;
  if (last.state === "failed") return <Status status="fail">Failed</Status>;
  return (
    <Status status={last.error ? "warn" : "info"}>{last.error ? "Retrying" : "Sending"}</Status>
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
  const scope = useScopeText();
  const phone = usePhone();
  useTitle("Webhooks");
  const columns: Column<Webhook>[] = [
    {
      id: "url",
      header: "URL",
      mono: true,
      cell: (w) => w.url,
      detail: (w) =>
        phone ? (
          <LastDelivery webhook={w} />
        ) : (
          (w.disabled_reason ?? w.last_delivery?.error ?? w.events.join(", "))
        ),
    },
    { id: "inboxes", header: "Inboxes", width: 200, cell: (w) => scope(w.inboxes) },
    { id: "last", header: "Last event", width: 130, cell: (w) => <LastDelivery webhook={w} /> },
    { id: "actions", header: "", width: 60, align: "end", cell: (w) => <Actions webhook={w} /> },
  ];
  return (
    <>
      <PageHeader title="Webhooks" count={list.data?.data.length} actions={<CreateWebhook />} />
      {list.isError && !list.data ? <LoadFailed what="The webhooks" error={list.error} /> : null}
      {list.data?.data.length ? (
        <DataTable
          label="Webhooks"
          columns={columns.filter((c) => !phone || !["inboxes", "last"].includes(c.id))}
          rows={list.data.data}
          rowKey={(w) => w.id}
        />
      ) : null}
      {list.data?.data.length === 0 ? (
        <EmptyState icon={<PageIcon name="hook" />} title="No webhooks yet." />
      ) : null}
    </>
  );
}
