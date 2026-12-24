import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { ask, client, type DnsCheck, type Domain, fieldError } from "../api.ts";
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
  Status,
  Timestamp,
} from "../kit/index.ts";
import { DOMAINS, domainPath } from "../paths.ts";
import { domainsQuery, instanceQuery } from "../queries.ts";
import { Confirm, FormError, LoadFailed, useAction, useTitle } from "../ui.tsx";

const WORD: Record<Domain["status"], string> = {
  ok: "Verified",
  warn: "Incomplete",
  fail: "Not receiving",
  unknown: "Not checked",
};

const wordOf = (check: DnsCheck) =>
  check.status === "ok" ? "Verified" : check.found ? "Mismatch" : "Missing";

/** A record to create at the DNS provider, and what is there now. */
function DnsRecord({ record }: { record: DnsCheck }) {
  const items: KeyValueItem[] = [
    { label: "Host", value: record.host, mono: true, copy: !record.hint },
    { label: "Value", value: record.expected, mono: true, copy: !record.hint },
  ];
  if (record.status !== "ok" && record.found)
    items.push({ label: "Found", value: record.found, mono: true });
  return (
    <li>
      <Card flush>
        <CardHeader
          title={record.name}
          detail={
            record.detail && (record.found || record.status !== "fail") ? record.detail : undefined
          }
          aside={<Status status={record.status}>{wordOf(record)}</Status>}
        />
        <KeyValue divided items={items} />
      </Card>
    </li>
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
              <DnsRecord key={`${record.name} ${record.host}`} record={record} />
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
