import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { ask, client, type DnsCheck, type Domain, type DomainSigning, fieldError } from "../api.ts";
import { plural, stamp } from "../format.ts";
import {
  Alert,
  Button,
  Card,
  CardHeader,
  Dialog,
  EmptyState,
  Field,
  Input,
  KeyValue,
  type KeyValueItem,
  LinkList,
  PageHeader,
  PageIcon,
  Reveal,
  Status,
  Timestamp,
} from "../kit/index.ts";
import { DOMAINS, domainPath } from "../paths.ts";
import { domainsQuery, instanceQuery } from "../queries.ts";
import { Confirm, FormError, LoadFailed, Proof, useAction, useTitle } from "../ui.tsx";

const WORD: Record<Domain["status"], string> = {
  ok: "Verified",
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

/** A record to create at the DNS provider, and what is there now. */
function DnsRecord({
  record,
  action,
  children,
}: {
  record: DnsCheck;
  action?: ReactNode;
  children?: ReactNode;
}) {
  const items: KeyValueItem[] = [
    { label: "Host", value: record.host, mono: true, copy: !record.hint },
    { label: "Value", value: record.expected, mono: true, copy: !record.hint },
  ];
  if (record.status !== "ok" && record.found)
    items.push({ label: "Found", value: record.found, mono: true });
  return (
    <li className="flex flex-col gap-4">
      <Card flush>
        <CardHeader
          title={record.name}
          detail={
            record.detail && (record.found || record.status !== "fail") ? record.detail : undefined
          }
          aside={
            <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
              {action}
              <Status status={record.status}>{wordOf(record)}</Status>
            </span>
          }
        />
        <KeyValue divided items={items} />
      </Card>
      {children}
    </li>
  );
}

/** Makes another DKIM key. The one that signs goes on until DNS has the new one. */
function NewKey({ name, pending }: { name: string; pending: boolean }) {
  const [open, setOpen] = useState(false);
  const make = useAction({
    run: () => ask(client.POST("/v1/domains/{name}/key", { params: { path: { name } } })),
    onDone: () => setOpen(false),
  });
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) make.reset();
      }}
    >
      {pending ? null : (
        <Dialog.Trigger render={<Button size="sm" variant="ghost" />}>New key</Dialog.Trigger>
      )}
      <Dialog.Popup>
        <Dialog.Header className="border-b-0 pb-5">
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
        <Proof before={make} />
      </Dialog.Popup>
    </Dialog.Root>
  );
}

/** The record of a key that signs once it is published. */
function PendingKey({ name, next }: { name: string; next: DomainSigning["next"] }) {
  const [shown, setShown] = useState(next);
  if (next && next !== shown) setShown(next);
  const forget = useAction({
    run: () => ask(client.DELETE("/v1/domains/{name}/key", { params: { path: { name } } })),
    done: () => "Forgot the new key",
    failed: "The new key is still there.",
  });
  return (
    <Reveal open={Boolean(next)}>
      {shown ? (
        <Card flush>
          <CardHeader
            title="New DKIM key"
            detail="Publish this record. The key signs once DNS answers it"
            aside={
              <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <Confirm
                  trigger={{ loading: forget.isPending, children: "Forget" }}
                  title="Forget the new key?"
                  action="Forget key"
                  onConfirm={() => forget.mutate()}
                >
                  Its record in DNS does nothing then.
                </Confirm>
                <Status status="info">Waiting for DNS</Status>
              </span>
            }
          />
          <KeyValue
            divided
            items={[
              { label: "Host", value: shown.host, mono: true, copy: true },
              { label: "Value", value: shown.value, mono: true, copy: true },
            ]}
          />
        </Card>
      ) : null}
    </Reveal>
  );
}

/** A key that no longer signs, whose record goes from DNS a while later. */
function OldKey({ old }: { old: NonNullable<DomainSigning["old"]>[number] }) {
  const free = Date.parse(old.removable_at) <= Date.now();
  return (
    <Card flush>
      <CardHeader
        title="Old DKIM key"
        detail={
          free
            ? "No mail needs this record. Remove it from DNS"
            : `Mail on its way needs this record until ${stamp(old.removable_at)}`
        }
        aside={<Status status={free ? "ok" : "info"}>{free ? "Can go" : "Keep for now"}</Status>}
      />
      <KeyValue divided items={[{ label: "Host", value: old.host, mono: true, copy: true }]} />
    </Card>
  );
}

/** What a domain says about itself; localhost has no DNS to check. */
function DomainStatus({ domain, local }: { domain: Domain; local: boolean }) {
  if (local && domain.main) return <Status status="unknown">This computer only</Status>;
  return <Status status={domain.status}>{WORD[domain.status]}</Status>;
}

/** Why an instance without a hostname has no DNS to set up. */
const LocalOnly = () => (
  <Alert title="Only this computer can write to localhost.">
    Set INBOX_HOSTNAME to receive mail from the internet and to add domains.
  </Alert>
);

function AddDomain({ onNavigate }: { onNavigate: (href: string) => void }) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const first = useRef<HTMLInputElement>(null);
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
        <form
          onSubmit={(event) => {
            event.preventDefault();
            add.mutate();
          }}
        >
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
        </form>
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
        count={list.data?.data.length}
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
            detail: plural(domain.inboxes, "inbox", "inboxes"),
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
  const signing = domain?.signing;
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
              {domain.main ? null : (
                <Confirm
                  trigger={{ size: "md", loading: remove.isPending, children: "Delete" }}
                  title={`Delete ${name}?`}
                  action="Delete domain"
                  onConfirm={() => remove.mutate()}
                >
                  The instance refuses mail to it from now on.
                </Confirm>
              )}
              {reachable ? (
                <Button loading={checking.isPending} onClick={() => check()}>
                  Check DNS
                </Button>
              ) : null}
            </>
          ) : undefined
        }
      />
      {list.isError && !list.data ? <LoadFailed what="The domain" error={list.error} /> : null}
      {list.data && !domain ? (
        <EmptyState icon={<PageIcon name="at" />} title="This domain does not exist." />
      ) : null}
      {domain && !reachable ? <LocalOnly /> : null}
      {domain && reachable ? (
        <div className="flex flex-col gap-4">
          <ul aria-label="DNS records" className="flex flex-col gap-4">
            {domain.records.map((record) => (
              <DnsRecord
                key={`${record.name} ${record.host}`}
                record={record}
                action={
                  signing && record.name === "DKIM" ? (
                    <NewKey name={name} pending={Boolean(signing.next)} />
                  ) : undefined
                }
              >
                {signing && record.name === "DKIM" ? (
                  <>
                    <PendingKey name={name} next={signing.next} />
                    {signing.old?.map((old) => (
                      <OldKey key={old.selector} old={old} />
                    ))}
                  </>
                ) : null}
              </DnsRecord>
            ))}
          </ul>
          {domain.checked_at ? (
            <p className="text-muted text-sm">
              Checked <Timestamp value={domain.checked_at}>{stamp(domain.checked_at)}</Timestamp>
            </p>
          ) : null}
        </div>
      ) : null}
    </>
  );
}
