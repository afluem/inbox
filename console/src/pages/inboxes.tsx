import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Check, Circle, Plus } from "lucide-react";
import { type ReactNode, useRef, useState } from "react";
import { ask, client, fieldError, type Inbox } from "../api.ts";
import { when } from "../format.ts";
import {
  Button,
  type Column,
  DataTable,
  Dialog,
  EmptyState,
  Field,
  Form,
  Input,
  ItemList,
  ListSearch,
  LoadMore,
  PageHeader,
  Section,
  Select,
  Timestamp,
  useShortcut,
} from "../kit/index.ts";
import { DOMAINS, inboxPath, KEYS, REVIEW, SENDING } from "../paths.ts";
import {
  accountQuery,
  agentsQuery,
  approvedQuery,
  domainsQuery,
  inboxPagesQuery,
  instanceQuery,
  keysQuery,
} from "../queries.ts";
import {
  FormError,
  LoadFailed,
  openLater,
  rowsOf,
  useAction,
  useOpener,
  useRole,
  useSettled,
  useTitle,
} from "../ui.tsx";
import { agentsPath } from "./agents-model.ts";

const CREATE = "create-inbox";

function CreateInbox({ onNavigate }: { onNavigate: (href: string) => void }) {
  const [open, setOpen] = useState(false);
  useOpener(CREATE, () => setOpen(true));
  const [local, setLocal] = useState("");
  const [chosen, setDomain] = useState("");
  const [name, setName] = useState("");
  const first = useRef<HTMLInputElement>(null);
  const domains = useQuery(domainsQuery()).data?.data ?? [];
  const domain = chosen || (domains.find((d) => d.main) ?? domains[0])?.name || "";
  const create = useAction({
    run: () =>
      ask(
        client.POST("/v1/inboxes", {
          body: { ...(local ? { address: `${local}@${domain}` } : {}), ...(name ? { name } : {}) },
        }),
      ),
    onDone: (inbox) => {
      setOpen(false);
      onNavigate(inboxPath(inbox.address));
    },
  });
  useShortcut({
    keys: "c",
    description: "Create inbox",
    group: "Inboxes",
    run: () => setOpen(true),
  });
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) create.reset();
      }}
    >
      <Dialog.Trigger render={<Button variant="primary" />}>
        <Plus size={16} aria-hidden />
        Create inbox
      </Dialog.Trigger>
      <Dialog.Popup initialFocus={first}>
        <Form onSubmit={() => create.mutate()}>
          <Dialog.Header>
            <Dialog.Title>Create inbox</Dialog.Title>
          </Dialog.Header>
          <Dialog.Body>
            <FormError
              title="The inbox was not created."
              error={create.error}
              fields={["address", "name"]}
            />
            <Field
              label="Address"
              optional
              help="Leave it empty for a random address."
              error={fieldError(create.error, "address")}
            >
              <div
                className={
                  domains.length > 1
                    ? "grid gap-2 sm:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]"
                    : undefined
                }
              >
                <Input
                  ref={first}
                  mono
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  pattern="[A-Za-z0-9](?:[A-Za-z0-9._\-]*[A-Za-z0-9])?"
                  format="Letters, digits, dots, hyphens and underscores"
                  suffix={domains.length > 1 ? "@" : `@${domain}`}
                  value={local}
                  onChange={(e) => setLocal(e.currentTarget.value)}
                />
                {domains.length > 1 ? (
                  <Select
                    id={undefined}
                    aria-label="Domain"
                    value={domain}
                    onChange={(e) => setDomain(e.currentTarget.value)}
                  >
                    {domains.map((d) => (
                      <option key={d.name}>{d.name}</option>
                    ))}
                  </Select>
                ) : null}
              </div>
            </Field>
            <Field label="Sender name" optional error={fieldError(create.error, "name")}>
              <Input
                autoComplete="off"
                maxLength={100}
                value={name}
                onChange={(e) => setName(e.currentTarget.value)}
              />
            </Field>
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={create.isPending}>
              Create inbox
            </Button>
          </Dialog.Footer>
        </Form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

/** What the first steps of a new instance are told from, once all of it is known. A person who hides them hides them for their account, in every browser. While they may still come, the page under its title waits for them, so the table does not move down. */
function useFirstSteps(on: boolean) {
  const account = useQuery({ ...accountQuery(), enabled: on });
  const hiding = useAction({
    run: () => ask(client.PATCH("/v1/account", { body: { first_steps_hidden: true } })),
    failed: "The first steps were not hidden.",
  });
  const hidden = account.data?.first_steps_hidden || hiding.isPending || hiding.isSuccess;
  const known = useSettled(account);
  const asks = on && !hidden;
  const asked = [
    useQuery({ ...instanceQuery(), enabled: asks }),
    useQuery({ ...agentsQuery(), enabled: asks }),
    useQuery({ ...keysQuery(), enabled: asks }),
    useQuery({ ...domainsQuery(), enabled: asks }),
    useQuery({ ...approvedQuery(), enabled: asks }),
  ] as const;
  const [instance, agents, keys, domains, approved] = [
    asked[0].data,
    asked[1].data?.data,
    asked[2].data?.data,
    asked[3].data?.data,
    asked[4].isError ? false : asked[4].data,
  ];
  const settled = useSettled(...asked);
  const hide = () => hiding.mutate();
  if (!on || hidden) return { ready: true, hidden: true, hide };
  if (!known || !settled) return { ready: false, hidden: false, hide };
  if (!instance || !agents || !keys || !domains || approved === undefined)
    return { ready: true, hidden: false, hide };
  return {
    ready: true,
    hidden: false,
    hide,
    known: { instance, agents, keys, domains, approved },
  };
}

/** What a new instance still lacks, in the order that leads to the first approval; gone once all is done or a person hides it. */
function FirstSteps({
  inboxes,
  known: { instance, agents, keys, domains, approved },
  onHide,
  onNavigate,
  otherwise,
}: {
  inboxes: number;
  known: NonNullable<ReturnType<typeof useFirstSteps>["known"]>;
  onHide: () => void;
  onNavigate: (href: string) => void;
  /** What stands there when there are no steps to show. */
  otherwise: ReactNode;
}) {
  const go = (label: string, href: string, open?: string) => (
    <Button
      size="sm"
      onClick={() => {
        if (open) openLater(open);
        onNavigate(href);
      }}
    >
      {label}
    </Button>
  );
  const steps = [
    {
      id: "inbox",
      title: "Create an inbox",
      done: inboxes > 0,
      end: (
        <Button size="sm" onClick={() => openLater(CREATE)}>
          Create inbox
        </Button>
      ),
    },
    {
      id: "agent",
      title: "Connect an agent or a program",
      done: agents.length + keys.length > 0,
      end: (
        <span className="flex flex-wrap gap-2">
          {go("Connect agent", agentsPath("claude-code"))}
          {go("Create key", KEYS, "create-key")}
        </span>
      ),
    },
    {
      id: "send",
      title: "Send mail to other addresses",
      done: instance.sending !== "off",
      end: go("Set up sending", SENDING),
    },
    ...(instance.local
      ? []
      : [
          {
            id: "receive",
            title: "Receive mail from the internet",
            done: domains.some((d) => d.status === "ok" || d.status === "warn"),
            end: go("Check DNS", DOMAINS),
          },
        ]),
    {
      id: "approve",
      title: "Approve the first message",
      done: approved,
      end: go("Open Review", REVIEW),
    },
  ];
  if (steps.every((s) => s.done)) return otherwise;
  return (
    <Section
      title="First steps"
      aside={
        <Button size="sm" variant="ghost" onClick={onHide}>
          Hide
        </Button>
      }
    >
      <ItemList
        items={steps.map(({ done, end, ...step }) => ({
          ...step,
          lead: done ? (
            <Check size={16} aria-label="Done" />
          ) : (
            <Circle size={16} aria-label="To do" />
          ),
          end: done ? undefined : end,
        }))}
      />
    </Section>
  );
}

/** What waits for a person in an inbox, or else that it is in practice; nothing when neither is so. */
function Waits({ inbox }: { inbox: Inbox }) {
  const words = [
    inbox.waiting_approval > 0 ? `${inbox.waiting_approval} to approve` : "",
    inbox.held > 0 ? `${inbox.held} held` : "",
  ].filter(Boolean);
  if (words.length > 0) return <span className="text-ink">{words.join(", ")}</span>;
  return inbox.practice ? "In practice" : null;
}

const waits = (inbox: Inbox) => inbox.waiting_approval + inbox.held > 0 || inbox.practice;

/** The name of an inbox when it says more than its address. */
const nameOf = (inbox: Inbox) =>
  inbox.name.toLowerCase() === inbox.address.split("@")[0]?.toLowerCase() ? "" : inbox.name;

const COLUMNS: Column<Inbox>[] = [
  {
    id: "inbox",
    header: "Inbox",
    cell: (inbox) => inbox.address,
    brief: (inbox) => (waits(inbox) ? <Waits inbox={inbox} /> : nameOf(inbox)),
  },
  { id: "name", header: "Sender name", width: 200, wide: true, cell: nameOf },
  {
    id: "waits",
    header: "Waits",
    width: 168,
    wide: true,
    cell: (inbox) => <Waits inbox={inbox} />,
  },
  {
    id: "last",
    header: "Last mail",
    width: 88,
    align: "end",
    cell: (inbox) =>
      inbox.last_message_at ? (
        <Timestamp value={inbox.last_message_at}>{when(inbox.last_message_at)}</Timestamp>
      ) : (
        <span className="text-faint">Never</span>
      ),
  },
];

export function InboxesPage({
  q,
  onSearch,
  onNavigate,
}: {
  q: string;
  onSearch: (q: string) => void;
  onNavigate: (href: string) => void;
}) {
  const list = useInfiniteQuery(inboxPagesQuery(q));
  const { rows, more } = rowsOf(list);
  const admin = useRole("admin");
  const steps = useFirstSteps(admin && !q);
  const ready = Boolean(list.data) && steps.ready;
  const some = q !== "" || rows.length > 0 || (!ready && steps.hidden);
  const none = rows.length === 0 ? <EmptyState title="No inboxes yet." /> : null;
  useTitle("Inboxes");
  return (
    <>
      <PageHeader
        title="Inboxes"
        actions={admin ? <CreateInbox onNavigate={onNavigate} /> : undefined}
      />
      {ready && !q && steps.known ? (
        <FirstSteps
          inboxes={rows.length}
          known={steps.known}
          onHide={steps.hide}
          onNavigate={onNavigate}
          otherwise={none}
        />
      ) : null}
      {ready && !q && !steps.known ? none : null}
      {list.isError && !list.data ? <LoadFailed what="The inboxes" error={list.error} /> : null}
      {some && !(list.isError && !list.data) ? (
        <div className="flex flex-col gap-3">
          <div className="sm:max-w-80">
            <ListSearch value={q} onSearch={onSearch} label="Search address or name" />
          </div>
          <DataTable
            label="Inboxes"
            navigation
            columns={COLUMNS}
            rows={ready ? rows : []}
            rowKey={(inbox) => inbox.id}
            rowHref={(inbox) => inboxPath(inbox.address)}
            loading={!ready}
            empty={<EmptyState title={`No inbox matches "${q}".`} />}
            footer={more && ready ? <LoadMore {...more} /> : undefined}
          />
        </div>
      ) : null}
    </>
  );
}
