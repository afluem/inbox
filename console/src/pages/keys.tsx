import {
  Button,
  CodeBlock,
  type Column,
  DataTable,
  Dialog,
  EmptyState,
  Field,
  Input,
  PageHeader,
  PageIcon,
  RadioGroup,
  SecretDialog,
  Segmented,
  Timestamp,
} from "@afluem/react";
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useRef, useState } from "react";
import { type Access, ask, type CreatedKey, client, type Key } from "../api.ts";
import { ACCESS, stamp } from "../format.ts";
import { inboxesQuery, keysQuery } from "../queries.ts";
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

const LEVELS: Access[] = ["read", "send", "manage", "ingest"];

/** The first call to make with a key, with the key itself in $INBOX_API_KEY. */
export function snippets(origin: string, access: Access, inbox: string) {
  const auth = '-H "Authorization: Bearer $INBOX_API_KEY"';
  const json = '-H "Content-Type: application/json"';
  const wait = {
    id: "wait",
    label: "Wait for mail",
    code: `curl ${auth} \\\n  "${origin}/v1/inboxes/${inbox}/wait?timeout=60"`,
  };
  const send = {
    id: "send",
    label: "Send",
    code: `curl ${origin}/v1/messages \\\n  ${auth} \\\n  ${json} \\\n  -d '{"from":"${inbox}","to":["ana@example.com"],"subject":"Hello","text":"Hi Ana"}'`,
  };
  const create = {
    id: "create",
    label: "Create inbox",
    code: `curl -X POST ${origin}/v1/inboxes \\\n  ${auth} \\\n  ${json} \\\n  -d '{}'`,
  };
  const ingest = {
    id: "ingest",
    label: "Hand in mail",
    code: `curl ${origin}/v1/ingest \\\n  ${auth} \\\n  -H "Envelope-To: ${inbox}" \\\n  -H "Client-IP: 203.0.113.7" \\\n  -H "Content-Type: message/rfc822" \\\n  --data-binary @message.eml`,
  };
  return { read: [wait], send: [wait, send], manage: [create, wait, send], ingest: [ingest] }[
    access
  ];
}

function KeyUse({ created }: { created: CreatedKey }) {
  const inboxes = useQuery(inboxesQuery()).data?.data ?? [];
  const inbox = inboxes.find((i) => created.inboxes.includes(i.id)) ?? inboxes[0];
  const calls = snippets(
    window.location.origin,
    created.access,
    inbox?.address ?? "agent@example.com",
  );
  const [tab, setTab] = useState(calls[0]?.id ?? "");
  const call = calls.find((c) => c.id === tab) ?? calls[0];
  return (
    <span className="flex min-w-0 max-w-full flex-col items-start gap-2">
      {calls.length > 1 ? (
        <Segmented
          label="Use it to"
          value={tab}
          onValueChange={setTab}
          options={calls.map((c) => ({ value: c.id, label: c.label }))}
        />
      ) : null}
      {call ? (
        <CodeBlock
          className="w-full min-w-0 max-w-full [&_pre]:overflow-x-auto"
          title={call.label}
          code={call.code}
          copy
        />
      ) : null}
    </span>
  );
}

function CreateKey() {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [access, setAccess] = useState<Access>("send");
  const [inboxes, setInboxes] = useState<string[]>([]);
  const [created, setCreated] = useState<CreatedKey>();
  const first = useRef<HTMLInputElement>(null);
  const create = useAction({
    run: () => ask(client.POST("/v1/keys", { body: { name, access, inboxes } })),
    onDone: (key) => {
      setOpen(false);
      setName("");
      setAccess("send");
      setInboxes([]);
      setCreated(key);
    },
  });
  return (
    <>
      <Dialog.Root
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) create.reset();
        }}
      >
        <Dialog.Trigger render={<Button variant="primary" />}>
          <Plus size={16} aria-hidden />
          Create key
        </Dialog.Trigger>
        <Dialog.Popup initialFocus={first}>
          <form
            onSubmit={(event) => {
              event.preventDefault();
              create.mutate();
            }}
          >
            <Dialog.Body className="af-form">
              <Dialog.Title>Create API key</Dialog.Title>
              <FormError title="The key was not created." error={create.error} />
              <Field label="Name">
                <Input
                  ref={first}
                  required
                  maxLength={100}
                  autoComplete="off"
                  value={name}
                  onChange={(e) => setName(e.currentTarget.value)}
                />
              </Field>
              <RadioGroup
                label="Access"
                value={access}
                onValueChange={setAccess}
                options={LEVELS.map((value) => ({ value, ...ACCESS[value] }))}
              />
              <InboxScope value={inboxes} onValueChange={setInboxes} />
            </Dialog.Body>
            <Dialog.Footer>
              <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
              <Button variant="primary" type="submit" loading={create.isPending}>
                Create key
              </Button>
            </Dialog.Footer>
          </form>
        </Dialog.Popup>
      </Dialog.Root>
      <SecretDialog
        open={created !== undefined}
        onOpenChange={(next) => {
          if (!next) setCreated(undefined);
        }}
        title={`API key ${created?.name ?? ""} created`}
        secret={created?.secret ?? ""}
      >
        {created ? <KeyUse created={created} /> : null}
      </SecretDialog>
    </>
  );
}

function Revoke({ apiKey }: { apiKey: Key }) {
  const revoke = useAction({
    run: () => ask(client.DELETE("/v1/keys/{id}", { params: { path: { id: apiKey.id } } })),
    done: () => `Revoked ${apiKey.name}`,
    failed: "The key was not revoked.",
  });
  return (
    <Confirm
      trigger={{ loading: revoke.isPending, children: "Revoke" }}
      title={`Revoke ${apiKey.name}?`}
      action="Revoke key"
      onConfirm={() => revoke.mutate()}
    >
      Programs that use it get 401 at once. A revoked key cannot be restored.
    </Confirm>
  );
}

export function KeysPage() {
  const keys = useQuery(keysQuery());
  const scope = useScopeText();
  const phone = usePhone();
  useTitle("API keys");
  const columns: Column<Key>[] = [
    {
      id: "name",
      header: "Name",
      cell: (k) => k.name,
      detail: (k) =>
        phone ? `${ACCESS[k.access].label}, ${scope(k.inboxes)}` : `ibx_...${k.hint}`,
    },
    { id: "access", header: "Access", width: 130, cell: (k) => ACCESS[k.access].label },
    { id: "inboxes", header: "Inboxes", width: 180, cell: (k) => scope(k.inboxes) },
    {
      id: "used",
      header: "Last used, UTC",
      width: 160,
      mono: true,
      cell: (k) =>
        k.last_used_at ? (
          <Timestamp value={k.last_used_at}>{stamp(k.last_used_at)}</Timestamp>
        ) : (
          "Never"
        ),
    },
    { id: "actions", header: "", width: 90, align: "end", cell: (k) => <Revoke apiKey={k} /> },
  ];
  return (
    <>
      <PageHeader title="API keys" count={keys.data?.data.length} actions={<CreateKey />} />
      {keys.isError && !keys.data ? <LoadFailed what="The keys" error={keys.error} /> : null}
      {keys.data?.data.length ? (
        <DataTable
          label="API keys"
          columns={columns.filter((c) => !phone || !["access", "inboxes", "used"].includes(c.id))}
          rows={keys.data.data}
          rowKey={(k) => k.id}
        />
      ) : null}
      {keys.data?.data.length === 0 ? (
        <EmptyState icon={<PageIcon name="key" />} title="No API keys yet." />
      ) : null}
    </>
  );
}
