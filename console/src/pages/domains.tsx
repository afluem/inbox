import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight, Plus } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { ask, client, type DnsCheck, type Domain, type DomainSigning, fieldError } from "../api.ts";
import { stamp } from "../format.ts";
import {
  Alert,
  Button,
  Card,
  CopyValue,
  cx,
  Dialog,
  EmptyState,
  Field,
  Form,
  Input,
  LINK,
  LinkList,
  Menu,
  PageHeader,
  Reveal,
  Status,
} from "../kit/index.ts";
import { DOMAINS, domainPath } from "../paths.ts";
import { domainsQuery, instanceQuery, sendingQuery } from "../queries.ts";
import {
  Confirm,
  FormError,
  LoadFailed,
  Proved,
  RowMenu,
  useAction,
  useOpener,
  useTitle,
} from "../ui.tsx";
import { presetOf } from "./sending-model.ts";

const WORD: Record<Exclude<Domain["status"], "ok">, string> = {
  warn: "Incomplete",
  fail: "Not receiving",
  unknown: "Not checked",
};

const wordOf = (check: DnsCheck) => {
  if (check.status === "ok") return "Verified";
  if (check.status === "unknown") return "Not checked";
  if (check.name === "DMARC" && check.found) return "Incomplete";
  return check.found ? "Mismatch" : "Missing";
};

/** The columns of the records, where there is room for them beside each other. */
const COLUMNS =
  "@min-[680px]:grid-cols-[88px_40px_minmax(0,1fr)_minmax(0,1fr)_104px_28px] @min-[680px]:gap-x-4";

/** A part of a record: beside its name in a narrow list, and in its column in a wide one. */
const Part = ({ label, children }: { label: string; children: ReactNode }) => (
  <div className="col-span-full flex min-w-0 gap-3 @min-[680px]:col-span-1">
    <span className="w-10 shrink-0 text-muted text-sm @min-[680px]:sr-only">{label}</span>
    <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">{children}</div>
  </div>
);

/** A record at the DNS provider: where it goes, what it says, and what DNS answers now. */
function DnsRecord({
  name,
  host: at,
  value,
  addresses,
  given,
  where,
  status,
  children,
  menu,
}: {
  name: string;
  /** Its type and its host, such as "MX example.com". */
  host: string;
  value?: string;
  /** The addresses the instance saw for its own hostname, each a value to copy in place of `value`. */
  addresses?: { type: string; value: string }[];
  /** Whether the instance does not know the value, so that there is nothing to copy. */
  given?: boolean;
  /** The page of who does know the value. */
  where?: string;
  status: ReactNode;
  /** What a person has to know about it now. */
  children?: ReactNode;
  menu?: ReactNode;
}) {
  const type = at.slice(0, at.indexOf(" "));
  const host = at.slice(type.length + 1);
  const copied = (text: string) => (
    <CopyValue mono clamp>
      {text}
    </CopyValue>
  );
  const described = (text: string) =>
    where ? (
      <a
        className={cx(LINK, "inline-flex items-center gap-1")}
        href={where}
        target="_blank"
        rel="noreferrer"
      >
        {text}
        <ArrowUpRight size={14} aria-hidden />
      </a>
    ) : (
      <span className="text-muted">{text}</span>
    );
  const shown = given ? described : copied;
  return (
    <div
      className={cx(
        "grid grid-cols-[minmax(0,1fr)_auto_auto] items-baseline gap-x-3 gap-y-1.5 border-line border-t px-4 py-3",
        COLUMNS,
      )}
    >
      <span className="font-medium">{name}</span>
      <span className="@min-[680px]:order-1">{status}</span>
      <span className="-my-1 empty:-ml-3 self-start @min-[680px]:order-1 @min-[680px]:empty:ml-0">
        {menu}
      </span>
      <Part label="Type">
        <span className="font-mono text-sm">{type}</span>
      </Part>
      <Part label="Host">
        {given && name === "DKIM" ? <span className="text-muted">{host}</span> : copied(host)}
      </Part>
      <Part label="Value">
        {addresses?.length ? (
          <span className="flex flex-col items-start gap-1.5">
            {addresses.map((address) => (
              <span key={address.value} className="flex max-w-full items-baseline gap-3">
                {address.type === type ? null : (
                  <span className="font-mono text-muted text-sm">{address.type}</span>
                )}
                {copied(address.value)}
              </span>
            ))}
          </span>
        ) : value ? (
          shown(value)
        ) : null}
      </Part>
      {children ? (
        <div className="order-2 col-span-full text-muted text-sm [overflow-wrap:anywhere] @min-[680px]:col-start-3">
          {children}
        </div>
      ) : null}
    </div>
  );
}

/** What a person has to know about a record now: what DNS answers in its place, and why that matters. */
function aboutRecord({ found, status, detail }: DnsCheck): ReactNode {
  const other = status === "ok" ? undefined : found;
  const why = found || status !== "fail" ? detail : undefined;
  if (!other && !why) return undefined;
  return (
    <>
      {other ? (
        <p>
          {"Now "}
          <span className="font-mono">{other}</span>
        </p>
      ) : null}
      {why ? <p>{why}</p> : null}
    </>
  );
}

/** Asks before it makes another DKIM key. The one that signs goes on until DNS has the new one. */
function NewKey({ name }: { name: string }) {
  const [open, setOpen] = useState(false);
  const make = useAction({
    run: () => ask(client.POST("/v1/domains/{name}/key", { params: { path: { name } } })),
    onDone: () => setOpen(false),
  });
  return (
    <>
      <RowMenu of="the DKIM key">
        <Menu.Item onClick={() => setOpen(true)}>Make new key</Menu.Item>
      </RowMenu>
      <Dialog.Root
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) make.reset();
        }}
      >
        <Dialog.Popup>
          <Proved before={make}>
            <Dialog.Header>
              <Dialog.Title>Make a new DKIM key?</Dialog.Title>
              <Dialog.Description>
                The present one signs until DNS answers the record of the new one.
              </Dialog.Description>
              <FormError title="The key was not made." error={make.error} />
            </Dialog.Header>
            <Dialog.Footer>
              <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
              <Button variant="primary" loading={make.isPending} onClick={() => make.mutate()}>
                Make key
              </Button>
            </Dialog.Footer>
          </Proved>
        </Dialog.Popup>
      </Dialog.Root>
    </>
  );
}

/** The record of a key that signs once it is published. */
function PendingKey({ name, next }: { name: string; next: DomainSigning["next"] }) {
  const [shown, setShown] = useState(next);
  const [asking, setAsking] = useState(false);
  if (next && next !== shown) setShown(next);
  const forget = useAction({
    run: () => ask(client.DELETE("/v1/domains/{name}/key", { params: { path: { name } } })),
    done: () => "Deleted the new key",
    failed: "The new key was not deleted.",
  });
  return (
    <Reveal open={Boolean(next)}>
      {shown ? (
        <DnsRecord
          name="New DKIM key"
          host={shown.host}
          value={shown.value}
          status={<Status status="info">Waiting for DNS</Status>}
          menu={
            <RowMenu of="the new DKIM key" loading={forget.isPending}>
              <Menu.Item variant="danger" onClick={() => setAsking(true)}>
                Delete
              </Menu.Item>
            </RowMenu>
          }
        >
          Publish this record. The key signs once DNS answers it.
        </DnsRecord>
      ) : null}
      <Confirm
        open={asking}
        onOpenChange={setAsking}
        title="Delete the new key?"
        action="Delete key"
        onConfirm={() => forget.mutate()}
      >
        Its record in DNS does nothing then.
      </Confirm>
    </Reveal>
  );
}

/** A key that no longer signs, whose record goes from DNS a while later. */
function OldKey({ old }: { old: NonNullable<DomainSigning["old"]>[number] }) {
  const free = Date.parse(old.removable_at) <= Date.now();
  return (
    <DnsRecord
      name="Old DKIM key"
      host={old.host}
      status={<Status status={free ? "ok" : "info"}>{free ? "Can go" : "Keep for now"}</Status>}
    >
      {free
        ? "No mail needs this record. Remove it from DNS."
        : `Mail on its way needs this record until ${stamp(old.removable_at)}.`}
    </DnsRecord>
  );
}

/** What a record says in place of a value the instance does not know: the address of the server in its own words, and the rest as the instance says it. */
const SERVER = "The IP address of this server";

/** The addresses the instance saw for its hostname, which are what the Server record and the one for IPv6 beside it hold. */
const addressesOf = ({ ipv4, ipv6 }: DnsCheck) => [
  ...(ipv4 ? [{ type: "A", value: ipv4 }] : []),
  ...(ipv6 ? [{ type: "AAAA", value: ipv6 }] : []),
];

/** The records of a domain, in one list. What a sending service gives leads to the page of that service. */
function Records({ domain }: { domain: Domain }) {
  const { name, signing } = domain;
  const service = presetOf(useQuery(sendingQuery()).data?.service);
  return (
    <Card flush className="@container">
      <div
        aria-hidden
        className={cx(
          "hidden h-9 items-center bg-sunken px-4 font-medium text-muted text-xs @min-[680px]:grid",
          COLUMNS,
        )}
      >
        <span>Record</span>
        <span>Type</span>
        <span>Host</span>
        <span>Value</span>
        <span>Status</span>
      </div>
      <ul aria-label="DNS records" className="-mt-px">
        {domain.records.map((record) => {
          const signs = record.name === "DKIM" ? signing : undefined;
          return (
            <li key={`${record.name} ${record.host}`}>
              <DnsRecord
                name={record.name}
                host={record.host}
                value={record.hint && record.host.startsWith("A ") ? SERVER : record.expected}
                addresses={addressesOf(record)}
                given={record.hint}
                where={
                  record.hint && (record.name === "SPF" || record.name === "DKIM")
                    ? service?.dns
                    : undefined
                }
                status={<Status status={record.status}>{wordOf(record)}</Status>}
                menu={signs && !signs.next ? <NewKey name={name} /> : undefined}
              >
                {aboutRecord(record)}
              </DnsRecord>
              {signs ? <PendingKey name={name} next={signs.next} /> : null}
              {signs?.old?.map((old) => (
                <OldKey key={old.selector} old={old} />
              ))}
            </li>
          );
        })}
      </ul>
    </Card>
  );
}

/** What keeps a domain from working whole; nothing while it does. Localhost has no DNS to check. */
function DomainStatus({ domain, local }: { domain: Domain; local: boolean }) {
  if (local && domain.main) return <Status status="unknown">This computer only</Status>;
  if (domain.status === "ok") return null;
  return <Status status={domain.status}>{WORD[domain.status]}</Status>;
}

/** Why an instance without a hostname has no DNS to set up. */
const LocalOnly = () => (
  <Alert title="Only this computer reaches localhost.">
    Set INBOX_HOSTNAME to receive mail from the internet and to add domains.
  </Alert>
);

function AddDomain({ onNavigate }: { onNavigate: (href: string) => void }) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const first = useRef<HTMLInputElement>(null);
  useOpener("add-domain", () => setOpen(true));
  const add = useAction({
    run: () => ask(client.POST("/v1/domains", { body: { name: name.trim() } })),
    onDone: (domain) => {
      setOpen(false);
      onNavigate(domainPath(domain.name));
    },
  });
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) add.reset();
      }}
    >
      <Dialog.Trigger render={<Button variant="primary" />}>
        <Plus size={16} aria-hidden />
        Add domain
      </Dialog.Trigger>
      <Dialog.Popup initialFocus={first}>
        <Form onSubmit={() => add.mutate()}>
          <Dialog.Header>
            <Dialog.Title>Add domain</Dialog.Title>
          </Dialog.Header>
          <Dialog.Body>
            <FormError title="The domain was not added." error={add.error} fields={["name"]} />
            <Field
              label="Domain"
              help="Its mail moves here. Use a subdomain when the domain has mail elsewhere."
              error={fieldError(add.error, "name")}
            >
              <Input
                ref={first}
                mono
                required
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
                placeholder="agents.example.com"
                value={name}
                onChange={(e) => setName(e.currentTarget.value)}
              />
            </Field>
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={add.isPending}>
              Add domain
            </Button>
          </Dialog.Footer>
        </Form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

export function DomainsPage({ onNavigate }: { onNavigate: (href: string) => void }) {
  const list = useQuery(domainsQuery());
  const local = useQuery(instanceQuery()).data?.local === true;
  useTitle("Domains");
  return (
    <>
      <PageHeader
        title="Domains"
        actions={local ? undefined : <AddDomain onNavigate={onNavigate} />}
      />
      {local ? <LocalOnly /> : null}
      {list.isError && !list.data ? <LoadFailed what="The domains" error={list.error} /> : null}
      {list.data ? (
        <LinkList
          label="Domains"
          navigation
          rows={list.data.data.map((domain) => ({
            id: domain.name,
            href: domainPath(domain.name),
            title: domain.name,
            end: <DomainStatus domain={domain} local={local} />,
          }))}
        />
      ) : null}
    </>
  );
}

export function DomainPage({
  name,
  onNavigate,
}: {
  name: string;
  onNavigate: (href: string) => void;
}) {
  const list = useQuery(domainsQuery());
  const local = useQuery(instanceQuery()).data?.local === true;
  const domain = list.data?.data.find((d) => d.name === name);
  const [asking, setAsking] = useState(false);
  const params = { path: { name } };
  const { mutate: check, ...checking } = useAction({
    run: () => ask(client.POST("/v1/domains/{name}/check", { params })),
    failed: "DNS was not checked.",
  });
  const remove = useAction({
    run: () => ask(client.DELETE("/v1/domains/{name}", { params })),
    done: () => `Deleted ${name}`,
    failed: "The domain was not deleted.",
    onDone: () => onNavigate(DOMAINS),
  });
  const reachable = Boolean(domain) && !(local && domain?.main);
  const fresh = reachable && !domain?.checked_at;
  useEffect(() => {
    if (fresh) check();
  }, [fresh, check]);
  useTitle(name);
  return (
    <>
      <PageHeader
        title={name}
        back={{ label: "Domains", href: DOMAINS }}
        status={domain ? <DomainStatus domain={domain} local={local} /> : undefined}
        actions={
          domain ? (
            <>
              {reachable ? (
                <Button loading={checking.isPending} onClick={() => check()}>
                  Check DNS
                </Button>
              ) : null}
              {domain.main ? null : (
                <RowMenu label="More actions" size="md" loading={remove.isPending}>
                  <Menu.Item variant="danger" onClick={() => setAsking(true)}>
                    Delete
                  </Menu.Item>
                </RowMenu>
              )}
              <Confirm
                open={asking}
                onOpenChange={setAsking}
                title={`Delete ${name}?`}
                action="Delete domain"
                onConfirm={() => remove.mutate()}
              >
                The instance refuses mail to it from now on.
              </Confirm>
            </>
          ) : undefined
        }
      />
      {list.isError && !list.data ? <LoadFailed what="The domain" error={list.error} /> : null}
      {list.data && !domain ? <EmptyState title="This domain does not exist." /> : null}
      {domain && !reachable ? <LocalOnly /> : null}
      {domain && reachable ? <Records domain={domain} /> : null}
    </>
  );
}
