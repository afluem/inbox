import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useRef, useState } from "react";
import { type Access, ask, type CreatedKey, client, fieldError, type Key } from "../api.ts";
import { ACCESS, when } from "../format.ts";
import {
  Button,
  CodeBlock,
  type Column,
  DataTable,
  Dialog,
  EmptyState,
  Field,
  Form,
  Input,
  Menu,
  PageHeader,
  RadioGroup,
  SecretDialog,
  Segmented,
  Timestamp,
} from "../kit/index.ts";
import { inboxesQuery, keysQuery } from "../queries.ts";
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
  useReach,
  useTitle,
} from "../ui.tsx";
import { EditLimits, LimitChoice, limitsText, NO_LIMITS, withLimits } from "./limits.tsx";

const LEVELS: Access[] = ["read", "send", "manage", "ingest", "returns"];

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
  const returns = {
    id: "returns",
    label: "Report returned mail",
    code: `curl ${origin}/v1/returns \\\n  ${auth} \\\n  ${json} \\\n  -d '{"events":[{"type":"bounce","address":"ana@example.com","message_id":"...","status":"5.1.1"}]}'`,
  };
  return {
    read: [wait],
    send: [wait, send],
    manage: [create, wait, send],
    ingest: [ingest],
    returns: [returns],
  }[access];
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
    <div className="flex min-w-0 flex-col items-start gap-2.5">
      {calls.length > 1 ? (
        <Segmented
          label="Use it to"
          value={tab}
          onValueChange={setTab}
          options={calls.map((c) => ({ value: c.id, label: c.label }))}
        />
      ) : null}
      {call ? <CodeBlock code={call.code} /> : null}
    </div>
  );
}

function CreateKey() {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [access, setAccess] = useState<Access>("send");
  const [inboxes, setInboxes] = useState<string[]>([]);
  const [limits, setLimits] = useState(NO_LIMITS);
  const [created, setCreated] = useState<CreatedKey>();
  const first = useRef<HTMLInputElement>(null);
  useOpener("create-key", () => setOpen(true));
  const create = useAction({
    run: () =>
      ask(
        client.POST("/v1/keys", {
          body: {
            name,
            access,
            inboxes,
            ...(access === "ingest" ? {} : withLimits(limits, writes({ access }))),
          },
        }),
      ),
    onDone: (key) => {
      setOpen(false);
      setName("");
      setAccess("send");
      setInboxes([]);
      setLimits(NO_LIMITS);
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
          <Proved before={create}>
            <Form onSubmit={() => create.mutate()}>
              <Dialog.Header>
                <Dialog.Title>Create API key</Dialog.Title>
              </Dialog.Header>
              <Dialog.Body>
                <FormError
                  title="The key was not created."
                  error={create.error}
                  fields={["name"]}
                />
                <Field label="Name" error={fieldError(create.error, "name")}>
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
                {access === "ingest" ? null : (
                  <LimitChoice
                    writes={writes({ access })}
                    value={limits}
                    onValueChange={setLimits}
                  />
                )}
              </Dialog.Body>
              <Dialog.Footer>
                <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
                <Button variant="primary" type="submit" loading={create.isPending}>
                  Create key
                </Button>
              </Dialog.Footer>
            </Form>
          </Proved>
        </Dialog.Popup>
      </Dialog.Root>
      <SecretDialog
        open={created !== undefined}
        onClose={() => setCreated(undefined)}
        title={`API key ${created?.name ?? ""} created`}
        secret={created?.secret ?? ""}
      >
        {created ? <KeyUse created={created} /> : null}
      </SecretDialog>
    </>
  );
}

function Actions({ apiKey }: { apiKey: Key }) {
  const [asked, setAsked] = useState<"limits" | "revoke">();
  const params = { path: { id: apiKey.id } };
  const revoke = useAction({
    run: () => ask(client.DELETE("/v1/keys/{id}", { params })),
    done: () => `Revoked ${apiKey.name}`,
    failed: "The key was not revoked.",
  });
  const toggle = (what: typeof asked) => (open: boolean) => setAsked(open ? what : undefined);
  return (
    <>
      <RowMenu of={apiKey.name} loading={revoke.isPending}>
        {apiKey.access === "ingest" ? null : (
          <>
            <Menu.Item onClick={() => setAsked("limits")}>Limits</Menu.Item>
            <Menu.Separator />
          </>
        )}
        <Menu.Item variant="danger" onClick={() => setAsked("revoke")}>
          Revoke
        </Menu.Item>
      </RowMenu>
      <EditLimits
        open={asked === "limits"}
        onOpenChange={toggle("limits")}
        name={apiKey.name}
        writes={writes(apiKey)}
        limits={apiKey.limits}
        save={(limits) => ask(client.PATCH("/v1/keys/{id}", { params, body: { limits } }))}
      />
      <Confirm
        open={asked === "revoke"}
        onOpenChange={toggle("revoke")}
        title={`Revoke ${apiKey.name}?`}
        action="Revoke key"
        onConfirm={() => revoke.mutate()}
      >
        Programs that use it get 401 at once. A revoked key cannot be restored.
      </Confirm>
    </>
  );
}

const writes = (k: { access: Access }) => k.access === "send" || k.access === "manage";

export function KeysPage() {
  const keys = useQuery(keysQuery());
  const reach = useReach();
  useTitle("API keys");
  const columns: Column<Key>[] = [
    {
      id: "name",
      header: "Name",
      cell: (k) => k.name,
      detail: (k) => limitsText(k.limits, k.usage),
      brief: (k) => reach(ACCESS[k.access].label, k.inboxes),
    },
    {
      id: "hint",
      header: "Key",
      width: 112,
      wide: true,
      cell: (k) => <span className="font-mono text-sm">{`...${k.hint}`}</span>,
    },
    {
      id: "access",
      header: "Access",
      width: 160,
      wide: true,
      cell: (k) => ACCESS[k.access].label,
    },
    {
      id: "inboxes",
      header: "Inboxes",
      width: 192,
      wide: true,
      cell: (k) => <Scope ids={k.inboxes} />,
    },
    {
      id: "used",
      header: "Last used",
      width: 96,
      wide: true,
      align: "end",
      cell: (k) =>
        k.last_used_at ? (
          <Timestamp value={k.last_used_at}>{when(k.last_used_at)}</Timestamp>
        ) : (
          <span className="text-faint">Never</span>
        ),
    },
    {
      id: "actions",
      header: "",
      width: 56,
      align: "end",
      control: true,
      cell: (k) => <Actions apiKey={k} />,
    },
  ];
  return (
    <>
      <PageHeader title="API keys" actions={<CreateKey />} />
      {keys.isError && !keys.data ? (
        <LoadFailed what="The keys" error={keys.error} />
      ) : (
        <DataTable
          label="API keys"
          columns={columns}
          rows={keys.data?.data ?? []}
          rowKey={(k) => k.id}
          loading={keys.isPending}
          empty={<EmptyState title="No API keys yet." />}
        />
      )}
    </>
  );
}
