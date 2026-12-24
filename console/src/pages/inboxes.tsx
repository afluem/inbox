import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Check, Circle, Plus, Search } from "lucide-react";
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
  Input,
  ItemList,
  KeyValue,
  ListSearch,
  LoadMore,
  PageHeader,
  PageIcon,
  Section,
  Select,
  Status,
  Timestamp,
  useShortcut,
} from "../kit/index.ts";
import { AGENTS, DOMAINS, inboxPath, SENDING } from "../paths.ts";
import {
  agentsQuery,
  domainsQuery,
  inboxPagesQuery,
  instanceQuery,
  keysQuery,
} from "../queries.ts";
import { FormError, LoadFailed, rowsOf, useAction, useRole, useTitle } from "../ui.tsx";

function CreateInbox({ onNavigate }: { onNavigate: (href: string) => void }) {
  const [open, setOpen] = useState(false);
  const [local, setLocal] = useState("");
  const [chosen, setDomain] = useState("");
  const [name, setName] = useState("");
  const first = useRef<HTMLInputElement>(null);
  const domains = useQuery(domainsQuery()).data?.data ?? [];
  const policy = useQuery(instanceQuery()).data?.default_send_policy;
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
        <form
          onSubmit={(event) => {
            event.preventDefault();
            create.mutate();
          }}
        >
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
              help="Empty picks a random one"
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
                  title="Letters, digits, dots, hyphens and underscores"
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
            <Field
              label="Name"
              help="Recipients see it as the sender"
              optional
              error={fieldError(create.error, "name")}
            >
              <Input
                autoComplete="off"
                maxLength={100}
                value={name}
                onChange={(e) => setName(e.currentTarget.value)}
              />
            </Field>
            {policy ? <KeyValue items={[{ label: "Sends", value: SENDS[policy] }]} /> : null}
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={create.isPending}>
              Create inbox
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

const HIDDEN = "inbox.first-steps-hidden";
const SERVER_GUIDE = "https://github.com/afluem/inbox/blob/main/docs/install.md";

/** What a new instance still lacks; gone once all is done or a person hides it. */
function FirstSteps({
  inboxes,
  onNavigate,
  otherwise,
}: {
  inboxes: number;
  onNavigate: (href: string) => void;
  /** What stands there when there are no steps to show. */
  otherwise: ReactNode;
}) {
  const [hidden, setHidden] = useState(() => localStorage.getItem(HIDDEN) !== null);
  const instance = useQuery(instanceQuery()).data;
  const agents = useQuery(agentsQuery()).data?.data;
  const keys = useQuery(keysQuery()).data?.data;
  const domains = useQuery(domainsQuery()).data?.data;
  if (!instance || !agents || !keys || !domains) return null;
  if (hidden) return otherwise;
  const go = (label: string, href: string) => (
    <Button size="sm" onClick={() => onNavigate(href)}>
      {label}
    </Button>
  );
  const steps = [
    { id: "inbox", title: "Create an inbox", done: inboxes > 0 },
    {
      id: "agent",
      title: "Connect an agent, or create an API key",
      done: agents.length + keys.length > 0,
      end: go("Connect agent", AGENTS),
    },
    {
      id: "receive",
      title: "Receive mail from the internet",
      detail: instance.local ? "This instance runs on localhost, which only you reach." : undefined,
      done: !instance.local && domains.some((d) => d.status === "ok" || d.status === "warn"),
      end: instance.local ? (
        <Button size="sm" render={<a href={SERVER_GUIDE} target="_blank" rel="noreferrer" />}>
          Run it on a server
        </Button>
      ) : (
        go("Check DNS", DOMAINS)
      ),
    },
    {
      id: "send",
      title: "Send mail to other addresses",
      done: instance.sending !== "off",
      end: go("Set up sending", SENDING),
    },
  ];
  if (steps.every((s) => s.done)) return otherwise;
  return (
    <Section
      title="First steps"
      aside={
        <Button
          size="sm"
          variant="ghost"
          onClick={() => {
            localStorage.setItem(HIDDEN, "1");
            setHidden(true);
          }}
        >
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

/** What an inbox sends without a person, in the words of its rules. */
const SENDS: Record<Inbox["send_policy"], string> = {
  approval: "After approval",
  replies: "Answers and trusted recipients",
  anyone: "To anyone",
};

/** What waits for a person in an inbox; nothing when nothing does. */
function Waits({ inbox }: { inbox: Inbox }) {
  const words = [
    inbox.waiting_approval > 0 ? `${inbox.waiting_approval} to approve` : "",
    inbox.held > 0 ? `${inbox.held} held` : "",
  ].filter(Boolean);
  return words.length > 0 ? <Status status="warn">{words.join(", ")}</Status> : null;
}

const waits = (inbox: Inbox) => inbox.waiting_approval + inbox.held > 0;

/** The name of an inbox, and that it is in practice while it is. */
const noteOf = (inbox: Inbox) =>
  [inbox.name, inbox.practice ? "In practice" : ""].filter(Boolean).join(" · ") || undefined;

const COLUMNS: Column<Inbox>[] = [
  {
    id: "inbox",
    header: "Inbox",
    cell: (inbox) => inbox.address,
    detail: (inbox) => noteOf(inbox),
    brief: (inbox) => (waits(inbox) ? <Waits inbox={inbox} /> : noteOf(inbox)),
  },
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
        <span className="text-faint">None</span>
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
  const some = q !== "" || rows.length > 0 || list.isPending;
  const admin = useRole("admin");
  const none =
    rows.length === 0 ? (
      <EmptyState icon={<PageIcon name="envelope" />} title="No inboxes yet." />
    ) : null;
  useTitle("Inboxes");
  return (
    <>
      <PageHeader
        title="Inboxes"
        count={list.data && !q && !list.hasNextPage ? rows.length : undefined}
        actions={admin ? <CreateInbox onNavigate={onNavigate} /> : undefined}
      />
      {list.data && !q && admin ? (
        <FirstSteps inboxes={rows.length} onNavigate={onNavigate} otherwise={none} />
      ) : null}
      {list.data && !q && !admin ? none : null}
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
            rows={rows}
            rowKey={(inbox) => inbox.id}
            rowHref={(inbox) => inboxPath(inbox.address)}
            loading={list.isPending}
            empty={
              <EmptyState
                icon={<Search size={16} aria-hidden />}
                title={`No inbox matches "${q}".`}
              />
            }
            footer={more ? <LoadMore {...more} /> : undefined}
          />
        </div>
      ) : null}
    </>
  );
}
