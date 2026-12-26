import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useRef, useState } from "react";
import { ask, client, fieldError, type Pause, type Suppression } from "../api.ts";
import { plural, SUPPRESSED, when } from "../format.ts";
import {
  Alert,
  Button,
  Card,
  type Column,
  DataTable,
  Dialog,
  EmptyState,
  Field,
  Form,
  Input,
  KeyValue,
  ListSearch,
  LoadMore,
  Section,
  Timestamp,
  Tooltip,
} from "../kit/index.ts";
import { healthQuery, suppressionsQuery } from "../queries.ts";
import { FormError, LoadFailed, rowsOf, useAction } from "../ui.tsx";

/** Something that sends nothing without a person since too much of its mail came back, and the way back. */
function PausedOne({ pause: p }: { pause: Pause }) {
  const resume = useAction({
    run: () =>
      ask(
        client.DELETE("/v1/sending/pauses/{kind}/{subject}", {
          params: { path: { kind: p.kind, subject: p.subject } },
        }),
      ),
    done: () => `${p.name} sends again`,
    failed: "It still waits for a person.",
  });
  return (
    <Alert
      tone="warn"
      title={`${p.name} sends nothing without a person`}
      action={
        <Button size="sm" loading={resume.isPending} onClick={() => resume.mutate()}>
          Let it send
        </Button>
      }
    >
      {p.reason}
    </Alert>
  );
}

export const Paused = () =>
  useQuery(healthQuery()).data?.pauses.map((p) => (
    <PausedOne key={`${p.kind} ${p.subject}`} pause={p} />
  ));

/** The domains that are close to what Google counts as a bulk sender. */
export function NearBulk() {
  const near = useQuery(healthQuery()).data?.gmail?.filter((d) => d.near) ?? [];
  return near.map((d) => (
    <Alert
      key={d.domain}
      tone="warn"
      title={`${d.domain} sent ${plural(d.messages, "message")} to Gmail in 24 hours`}
    >
      Past about {d.limit.toLocaleString("en-US")}, Google treats it as a bulk sender for good,
      which needs SPF, DKIM and DMARC, and one-click unsubscribe in marketing mail.
    </Alert>
  ));
}

/** How many messages came back in the last day, by why they did. */
export function CameBack() {
  const query = useQuery(healthQuery());
  if (!query.data)
    return query.isError ? <LoadFailed what="What came back" error={query.error} /> : null;
  const { hard, disabled, complaints, refusals } = query.data.returns;
  const rows = [
    { label: "No such address", value: hard, help: "These get no more mail." },
    { label: "Mailbox is off", value: disabled, help: "These get no more after the second." },
    { label: "Reported as spam", value: complaints, help: "These get no more mail." },
    { label: "Refused", value: refusals, help: "For what the mail says, or for its domain." },
  ].filter((row) => row.value > 0);
  if (!rows.length) return null;
  return (
    <Section title="Came back in 24 hours">
      <Card flush>
        <KeyValue
          divided
          items={rows.map((row) => ({
            ...row,
            value: <span className="tabular-nums">{row.value.toLocaleString("en-US")}</span>,
          }))}
        />
      </Card>
    </Section>
  );
}

function AddAddress() {
  const [open, setOpen] = useState(false);
  const [address, setAddress] = useState("");
  const [note, setNote] = useState("");
  const first = useRef<HTMLInputElement>(null);
  const add = useAction({
    run: () =>
      ask(
        client.POST("/v1/suppressions", {
          body: { address: address.trim(), ...(note.trim() ? { note: note.trim() } : {}) },
        }),
      ),
    done: (s) => `Suppressed ${s.address}`,
    onDone: () => {
      setOpen(false);
      setAddress("");
      setNote("");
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
      <Dialog.Trigger render={<Button size="sm" />}>
        <Plus size={14} aria-hidden />
        Suppress an address
      </Dialog.Trigger>
      <Dialog.Popup initialFocus={first}>
        <Form onSubmit={() => add.mutate()}>
          <Dialog.Header>
            <Dialog.Title>Suppress an address</Dialog.Title>
            <Dialog.Description>
              It gets no mail from any inbox, also when a person writes.
            </Dialog.Description>
          </Dialog.Header>
          <Dialog.Body>
            <FormError
              title="The address was not suppressed."
              error={add.error}
              fields={["address"]}
            />
            <Field label="Address" error={fieldError(add.error, "address")}>
              <Input
                ref={first}
                mono
                required
                type="email"
                autoComplete="off"
                spellCheck={false}
                placeholder="ana@example.com"
                value={address}
                onChange={(e) => setAddress(e.currentTarget.value)}
              />
            </Field>
            <Field label="Note" optional>
              <Input
                maxLength={1000}
                placeholder="Asked for no more mail"
                value={note}
                onChange={(e) => setNote(e.currentTarget.value)}
              />
            </Field>
          </Dialog.Body>
          <Dialog.Footer>
            <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
            <Button variant="primary" type="submit" loading={add.isPending}>
              Suppress
            </Button>
          </Dialog.Footer>
        </Form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

function Allow({ address }: { address: string }) {
  const allow = useAction({
    run: () => ask(client.DELETE("/v1/suppressions/{address}", { params: { path: { address } } })),
    done: () => `${address} gets mail again`,
    failed: "The address is still suppressed.",
  });
  return (
    <Button
      size="sm"
      variant="ghost"
      aria-label={`Allow ${address} again`}
      loading={allow.isPending}
      onClick={() => allow.mutate()}
    >
      Allow again
    </Button>
  );
}

/** Why an address gets no mail: what a person noted, or else what the instance saw. Pointing at it says what the other server answered. */
const Why = ({ of: s }: { of: Suppression }) => {
  const why = (s.reason === "manual" && s.detail) || SUPPRESSED[s.reason];
  if (!s.detail || s.detail === why) return why;
  return (
    <Tooltip label={s.detail}>
      {/* biome-ignore lint/a11y/noNoninteractiveTabindex: what the other server answered is read with the focus on it */}
      <span tabIndex={0} data-tip className="rounded-sm">
        {why}
      </span>
    </Tooltip>
  );
};

const COLUMNS: Column<Suppression>[] = [
  {
    id: "address",
    header: "Address",
    cell: (s) => s.address,
    brief: (s) => <Why of={s} />,
  },
  { id: "why", header: "Why", width: 248, wide: true, cell: (s) => <Why of={s} /> },
  {
    id: "since",
    header: "Since",
    width: 96,
    wide: true,
    align: "end",
    cell: (s) => <Timestamp value={s.created_at}>{when(s.created_at)}</Timestamp>,
  },
  {
    id: "actions",
    header: "",
    width: 112,
    align: "end",
    control: true,
    cell: (s) => <Allow address={s.address} />,
  },
];

/** The suppressed addresses: those that get no mail from any inbox. */
export function Suppressions() {
  const [q, setQ] = useState("");
  const query = useInfiniteQuery(suppressionsQuery(q));
  const { rows, more } = rowsOf(query);
  return (
    <Section id="suppressed" title="Suppressed addresses" aside={<AddAddress />}>
      {query.isError && !query.data ? <LoadFailed what="The list" error={query.error} /> : null}
      {rows.length || q ? (
        <>
          <div className="sm:max-w-80">
            <ListSearch label="Search addresses" value={q} onSearch={setQ} />
          </div>
          <DataTable
            label="Suppressed addresses"
            columns={COLUMNS}
            rows={rows}
            rowKey={(s) => s.address}
            empty={<EmptyState title={`No address matches "${q}".`} />}
            footer={more ? <LoadMore {...more} /> : undefined}
          />
        </>
      ) : query.data ? (
        <p className="text-muted">
          None. An address goes here when a message comes back because it does not exist.
        </p>
      ) : null}
    </Section>
  );
}
