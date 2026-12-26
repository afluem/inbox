import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useRef, useState } from "react";
import { ask, client, fieldError, type Pause } from "../api.ts";
import { plural, SUPPRESSED, stamp } from "../format.ts";
import {
  Alert,
  Button,
  Card,
  Dialog,
  Field,
  Input,
  ItemList,
  KeyValue,
  ListSearch,
  LoadMore,
  Section,
  StatusIcon,
  Timestamp,
} from "../kit/index.ts";
import { healthQuery, suppressionsQuery } from "../queries.ts";
import { FormError, LoadFailed, rowsOf, useAction } from "../ui.tsx";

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
    <Button size="sm" loading={resume.isPending} onClick={() => resume.mutate()}>
      Let it send
    </Button>
  );
}

/** The domains that are close to what Google counts as a bulk sender. */
export function NearBulk() {
  const near = useQuery(healthQuery()).data?.gmail?.filter((d) => d.near) ?? [];
  return near.map((d) => (
    <Alert
      key={d.domain}
      tone="warn"
      title={`${d.domain} sent ${plural(d.messages, "message")} to Gmail in 24 hours`}
    >
      Past about {d.limit.toLocaleString("en-US")} to personal accounts, Google treats a domain as a
      bulk sender for good. It then asks for SPF, DKIM and DMARC, for one-click unsubscribe in
      marketing mail, and for few reports of spam.
    </Alert>
  ));
}

/** What came back in the last day, and what sends nothing without a person because of it. */
export function CameBack() {
  const query = useQuery(healthQuery());
  if (!query.data)
    return query.isError ? <LoadFailed what="What came back" error={query.error} /> : null;
  const { returns: r, pauses } = query.data;
  const rows = [
    { label: "No such address", value: r.hard, note: "Gets no more mail" },
    { label: "Mailbox is off", value: r.disabled, note: "Gets no more after the second" },
    { label: "Reported as spam", value: r.complaints, note: "Gets no more mail" },
    { label: "Refused", value: r.refusals, note: "For what it says or for its domain" },
  ];
  return (
    <Section title="Came back in 24 hours">
      {pauses.length ? (
        <ItemList
          items={pauses.map((p) => ({
            id: `${p.kind} ${p.subject}`,
            lead: <StatusIcon status="warn" size={16} />,
            title: (
              <>
                <span className="font-medium">{p.name}</span> sends nothing without a person
              </>
            ),
            detail: (
              <>
                {p.reason}. <Timestamp value={p.at}>{stamp(p.at)}</Timestamp>
              </>
            ),
            end: <PausedOne pause={p} />,
          }))}
        />
      ) : null}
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
    done: (s) => `${s.address} gets no more mail`,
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
        Add address
      </Dialog.Trigger>
      <Dialog.Popup initialFocus={first}>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            add.mutate();
          }}
        >
          <Dialog.Header>
            <Dialog.Title>Stop mail to an address</Dialog.Title>
            <Dialog.Description>From every inbox, also for people.</Dialog.Description>
          </Dialog.Header>
          <Dialog.Body>
            <FormError title="The address was not added." error={add.error} fields={["address"]} />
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
              Add address
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

function Allow({ address }: { address: string }) {
  const allow = useAction({
    run: () => ask(client.DELETE("/v1/suppressions/{address}", { params: { path: { address } } })),
    done: () => `${address} gets mail again`,
    failed: "The address still gets no mail.",
  });
  return (
    <Button
      size="sm"
      variant="ghost"
      aria-label={`Allow mail to ${address}`}
      loading={allow.isPending}
      onClick={() => allow.mutate()}
    >
      Allow
    </Button>
  );
}

/** The addresses that get no mail from any inbox. */
export function Suppressions() {
  const [q, setQ] = useState("");
  const query = useInfiniteQuery(suppressionsQuery(q));
  const { rows, more } = rowsOf(query);
  return (
    <Section title="Addresses that get no mail" aside={<AddAddress />}>
      {query.isError && !query.data ? (
        <LoadFailed what="The list" error={query.error} />
      ) : (
        <>
          {rows.length || q ? (
            <ListSearch label="Search addresses" value={q} onSearch={setQ} />
          ) : null}
          {rows.length ? (
            <ItemList
              items={rows.map((s) => ({
                id: s.address,
                title: s.address,
                detail: [SUPPRESSED[s.reason], s.detail].filter(Boolean).join(". "),
                end: (
                  <span className="flex items-center gap-3 text-muted text-sm">
                    <Timestamp value={s.created_at}>{stamp(s.created_at)}</Timestamp>
                    <Allow address={s.address} />
                  </span>
                ),
              }))}
            />
          ) : query.data ? (
            <p className="text-muted">
              {q
                ? "No address matches."
                : "None. An address goes here when a message comes back because it does not exist."}
            </p>
          ) : null}
          {more ? <LoadMore {...more} /> : null}
        </>
      )}
    </Section>
  );
}
