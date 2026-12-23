import {
  Button,
  Dialog,
  EmptyState,
  Field,
  Input,
  ItemList,
  LinkList,
  ListSearch,
  LoadMore,
  PageHeader,
  Section,
  Select,
  Status,
  Timestamp,
  Toolbar,
  useShortcut,
} from "@afluem/react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Check, Circle, Plus, Search } from "lucide-react";
import { useRef, useState } from "react";
import { ask, client, type Inbox } from "../api.ts";
import { when } from "../format.ts";
import { AGENTS, DOMAINS, inboxPath, SENDING } from "../paths.ts";
import {
  agentsQuery,
  domainsQuery,
  inboxPagesQuery,
  instanceQuery,
  keysQuery,
} from "../queries.ts";
import { FormError, LoadFailed, rowsOf, useAction, useTitle } from "../ui.tsx";

function CreateInbox({ onNavigate }: { onNavigate: (href: string) => void }) {
  const [open, setOpen] = useState(false);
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
        <form
          onSubmit={(event) => {
            event.preventDefault();
            create.mutate();
          }}
        >
          <Dialog.Body className="af-form">
            <Dialog.Title>Create inbox</Dialog.Title>
            <FormError title="The inbox was not created." error={create.error} />
            <Field label="Address" help="Empty picks a random one">
              <Input
                ref={first}
                mono
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                pattern="[A-Za-z0-9](?:[A-Za-z0-9._\-]*[A-Za-z0-9])?"
                title="Letters, digits, dots, hyphens and underscores"
                suffix={domains.length > 1 ? undefined : `@${domain}`}
                value={local}
                onChange={(e) => setLocal(e.currentTarget.value)}
              />
            </Field>
            {domains.length > 1 ? (
              <Field label="Domain">
                <Select value={domain} onChange={(e) => setDomain(e.currentTarget.value)}>
                  {domains.map((d) => (
                    <option key={d.name}>{d.name}</option>
                  ))}
                </Select>
              </Field>
            ) : null}
            <Field label="Name" help="Shown as the sender. Optional">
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
}: {
  inboxes: number;
  onNavigate: (href: string) => void;
}) {
  const [hidden, setHidden] = useState(() => localStorage.getItem(HIDDEN) !== null);
  const instance = useQuery(instanceQuery()).data;
  const agents = useQuery(agentsQuery()).data?.data;
  const keys = useQuery(keysQuery()).data?.data;
  const domains = useQuery(domainsQuery()).data?.data;
  if (hidden || !instance || !agents || !keys || !domains) return null;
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
  if (steps.every((s) => s.done)) return null;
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
        className="[&>li]:items-center"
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

function end(inbox: Inbox) {
  if (inbox.waiting_approval > 0)
    return <Status status="warn">{`${inbox.waiting_approval} to approve`}</Status>;
  if (inbox.held > 0) return <Status status="warn">{`${inbox.held} held`}</Status>;
  if (!inbox.last_message_at) return <span className="af-muted">No mail</span>;
  return (
    <Timestamp plain value={inbox.last_message_at}>
      {when(inbox.last_message_at)}
    </Timestamp>
  );
}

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
  const some = q !== "" || rows.length > 0;
  useTitle("Inboxes");
  return (
    <>
      <PageHeader
        title="Inboxes"
        count={list.data && !q && !list.hasNextPage ? rows.length : undefined}
        actions={<CreateInbox onNavigate={onNavigate} />}
      />
      {list.data && !q ? <FirstSteps inboxes={rows.length} onNavigate={onNavigate} /> : null}
      {list.isError && !list.data ? <LoadFailed what="The inboxes" error={list.error} /> : null}
      {list.data && some ? (
        <div className="af-stack grid-cols-1">
          <Toolbar>
            <ListSearch value={q} onSearch={onSearch} label="Search address or name" />
          </Toolbar>
          {rows.length > 0 ? (
            <LinkList
              label="Inboxes"
              navigation
              rows={rows.map((inbox) => ({
                id: inbox.id,
                href: inboxPath(inbox.address),
                title: inbox.address,
                mono: true,
                detail: inbox.name || undefined,
                end: end(inbox),
              }))}
              footer={more ? <LoadMore {...more} /> : undefined}
            />
          ) : (
            <EmptyState
              icon={<Search size={16} aria-hidden />}
              title={`No inbox matches "${q}".`}
            />
          )}
        </div>
      ) : null}
    </>
  );
}
