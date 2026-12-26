import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { ArrowUpRight, Check, CircleAlert, LoaderCircle } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { ask, client, type NewSending, type Sending, type SendingTest } from "../api.ts";
import { checksOf, lasted } from "../format.ts";
import {
  Alert,
  Button,
  Card,
  cx,
  Field,
  FORM,
  Form,
  Input,
  ItemList,
  KeyValue,
  type KeyValueItem,
  LINK,
  LinkList,
  Loading,
  Menu,
  PageHeader,
  Section,
  Select,
  Status,
} from "../kit/index.ts";
import { domainPath } from "../paths.ts";
import {
  domainsQuery,
  healthQuery,
  instanceQuery,
  sendingQuery,
  suppressionsQuery,
  TEST_PATIENCE,
} from "../queries.ts";
import {
  Confirm,
  FormError,
  LoadFailed,
  Proof,
  RowMenu,
  useAction,
  useSettled,
  useTitle,
} from "../ui.tsx";
import {
  OWN,
  PRESETS,
  type Preset,
  presetOf,
  regionOf,
  type Service,
  senderOf,
  sendingPath,
  serviceOf,
} from "./sending-model.ts";
import { CameBack, NearBulk, Paused, Suppressions } from "./suppressions.tsx";

type Go = { onNavigate: (href: string) => void };

function Choose({ current }: { current: Sending }) {
  const rows = (services: Service[]) =>
    services.map((s) => ({
      id: s.id,
      href: sendingPath(s.id),
      title: s.label,
      end:
        current.mode !== "off" && senderOf(current) === s.label ? (
          <Status status="ok">In use</Status>
        ) : undefined,
    }));
  return (
    <>
      <Section title="Email service">
        <LinkList label="Email services" navigation rows={rows(PRESETS)} />
      </Section>
      <Section title="Your own">
        <LinkList label="Your own servers" rows={rows(OWN)} />
      </Section>
    </>
  );
}

function useConnect({ onNavigate }: Go, label: string) {
  return useAction({
    run: (body: NewSending) => ask(client.PUT("/v1/sending", { body })),
    done: () => `Mail leaves through ${label}`,
    onDone: () => onNavigate(sendingPath()),
  });
}

function Outside({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a
      className={cx(LINK, "inline-flex items-center gap-1")}
      href={href}
      target="_blank"
      rel="noreferrer"
    >
      {children}
      <ArrowUpRight size={14} aria-hidden />
    </a>
  );
}

function Password({
  label,
  aside,
  help,
  kept,
  value,
  onChange,
}: {
  label: string;
  /** Where the password is made. */
  aside?: ReactNode;
  help?: string;
  kept: boolean;
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <Field label={label} aside={aside} help={help}>
      <Input
        type="password"
        mono
        required={!kept}
        autoComplete="off"
        placeholder={kept ? "Stored. Enter one to replace it" : undefined}
        value={value}
        onChange={(e) => onChange(e.currentTarget.value)}
      />
    </Field>
  );
}

function PresetForm({ preset, current, onNavigate }: { preset: Preset; current: Sending } & Go) {
  const same = current.service === preset.id;
  const [region, setRegion] = useState(regionOf(preset, same ? current.host : undefined));
  const [username, setUsername] = useState((same && current.username) || "");
  const [secret, setSecret] = useState("");
  const connect = useConnect({ onNavigate }, preset.label);
  const host = preset.host(region);
  const kept =
    same &&
    preset.username !== "token" &&
    current.has_password &&
    current.host === host &&
    (Boolean(preset.username) || current.username === username.trim());
  const usernameOf = () => {
    if (preset.username === "token") return secret.trim();
    return preset.username?.fixed ?? username.trim();
  };
  return (
    <Form
      className={FORM}
      onSubmit={() =>
        connect.mutate({
          mode: "relay",
          service: preset.id,
          host,
          port: preset.port,
          security: preset.security,
          username: usernameOf(),
          ...(secret ? { password: secret } : {}),
        })
      }
    >
      <FormError title={`${preset.label} is not connected.`} error={connect.error} />
      {preset.regions ? (
        <Field label="Region">
          <Select value={region} onChange={(e) => setRegion(e.currentTarget.value)}>
            {preset.regions.map((r) => (
              <option key={r.value} value={r.value}>
                {r.label}
              </option>
            ))}
          </Select>
        </Field>
      ) : null}
      {preset.username ? null : (
        <Field label={preset.usernameLabel ?? "User name"}>
          <Input
            mono
            required
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            value={username}
            onChange={(e) => setUsername(e.currentTarget.value)}
          />
        </Field>
      )}
      <Password
        label={preset.secret}
        aside={<Outside href={preset.create.href(region)}>{preset.create.label}</Outside>}
        help={preset.note}
        kept={kept}
        value={secret}
        onChange={setSecret}
      />
      <div>
        <Button variant="primary" type="submit" loading={connect.isPending}>
          Connect
        </Button>
      </div>
      <Proof before={connect} />
    </Form>
  );
}

const PORTS = { starttls: "587", tls: "465", none: "25" };

function ServerForm({ current, onNavigate }: { current: Sending } & Go) {
  const same = current.mode === "relay" && !presetOf(current.service);
  const [draft, setDraft] = useState({
    host: (same && current.host) || "",
    port: String((same && current.port) || 587),
    security: (same && current.security) || ("starttls" as const),
    username: (same && current.username) || "",
    password: "",
  });
  const set = (next: Partial<typeof draft>) => setDraft({ ...draft, ...next });
  const connect = useConnect({ onNavigate }, draft.host.trim());
  const kept =
    same &&
    current.has_password &&
    current.host === draft.host.trim() &&
    (current.username ?? "") === draft.username.trim();
  return (
    <Form
      className={FORM}
      onSubmit={() =>
        connect.mutate({
          mode: "relay",
          service: "smtp",
          host: draft.host.trim(),
          port: Number(draft.port),
          security: draft.security,
          username: draft.username.trim(),
          ...(draft.password || !kept ? { password: draft.password } : {}),
        })
      }
    >
      <FormError title="The server is not connected." error={connect.error} />
      <div className="grid grid-cols-[minmax(0,1fr)_104px] gap-3">
        <Field label="Server">
          <Input
            mono
            required
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            placeholder="smtp.example.com"
            value={draft.host}
            onChange={(e) => set({ host: e.currentTarget.value })}
          />
        </Field>
        <Field label="Port">
          <Input
            type="number"
            mono
            required
            min={1}
            max={65535}
            value={draft.port}
            onChange={(e) => set({ port: e.currentTarget.value })}
          />
        </Field>
      </div>
      <Field label="Encryption">
        <Select
          value={draft.security}
          onChange={(e) => {
            const security = e.currentTarget.value as typeof draft.security;
            set({
              security,
              ...(draft.port === PORTS[draft.security] ? { port: PORTS[security] } : {}),
            });
          }}
        >
          <option value="starttls">STARTTLS, usual on port 587</option>
          <option value="tls">TLS from the start, usual on port 465</option>
          <option value="none">None, for a private network</option>
        </Select>
      </Field>
      <Field
        label="User name"
        optional
        help="Empty for a server that knows this one by its address."
      >
        <Input
          mono
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          value={draft.username}
          onChange={(e) => set({ username: e.currentTarget.value })}
        />
      </Field>
      {draft.username.trim() ? (
        <Password
          label="Password"
          kept={kept}
          value={draft.password}
          onChange={(password) => set({ password })}
        />
      ) : null}
      <div>
        <Button variant="primary" type="submit" loading={connect.isPending}>
          Connect
        </Button>
      </div>
      <Proof before={connect} />
    </Form>
  );
}

function DirectForm({ local, onNavigate }: { local: boolean } & Go) {
  const connect = useConnect({ onNavigate }, "this server");
  if (local)
    return (
      <Alert title="A server with a name can deliver mail. This one runs on localhost.">
        Set INBOX_HOSTNAME where the instance runs.
      </Alert>
    );
  return (
    <Form className={FORM} onSubmit={() => connect.mutate({ mode: "direct" })}>
      <FormError title="This server cannot deliver mail." error={connect.error} />
      <KeyValue
        items={[
          {
            label: "Port 25",
            value: "Open towards other servers. AWS, Google Cloud and Azure block it by default.",
          },
          { label: "DNS", value: "SPF, DKIM, DMARC and reverse DNS. Domains shows the values." },
          { label: "IP address", value: "Gmail and Outlook trust a new one slowly." },
        ]}
      />
      <div>
        <Button variant="primary" type="submit" loading={connect.isPending}>
          Check and turn on
        </Button>
      </div>
      <Proof before={connect} />
    </Form>
  );
}

const icon = {
  ok: <Check size={16} aria-label="Done" />,
  warn: <CircleAlert size={16} aria-label="Needs attention" />,
  wait: (
    <LoaderCircle
      size={16}
      aria-label="Waiting"
      className="animate-spin motion-reduce:animate-none"
    />
  ),
};

/** What became of the last test: taken, back through the internet, and verified there. */
function Steps({ test, sender, onNavigate }: { test: SendingTest; sender: string } & Go) {
  const waited = Date.now() - Date.parse(test.sent_at);
  const late = !test.arrived_at && waited > TEST_PATIENCE;
  const domains = (
    <Button size="sm" onClick={() => onNavigate(domainPath(test.to.split("@")[1] ?? ""))}>
      Check DNS
    </Button>
  );
  const items = [
    {
      id: "taken",
      lead: icon.ok,
      title: sender === "This server" ? "The next server took it" : `${sender} took it`,
      detail: test.reply || undefined,
    },
  ] as Parameters<typeof ItemList>[0]["items"];
  if (!test.returns)
    items.push({
      id: "look",
      lead: icon.ok,
      title: `Look for it at ${test.to}`,
      detail: "Also among the spam.",
    });
  else if (!test.arrived_at)
    items.push(
      late
        ? {
            id: "back",
            lead: icon.warn,
            title: "It has not come back",
            detail: "Mail for this domain may go to another server.",
            end: domains,
          }
        : { id: "back", lead: icon.wait, title: "Waiting for it to come back" },
    );
  else {
    const verified = test.authentication?.result === "pass";
    const signed = verified && !test.warning;
    items.push(
      {
        id: "back",
        lead: icon.ok,
        title: `It came back in ${lasted(test.sent_at, test.arrived_at)}`,
      },
      {
        id: "verified",
        lead: signed ? icon.ok : icon.warn,
        title: signed
          ? "Receivers can verify the sender"
          : verified
            ? "Only SPF verifies the sender"
            : "Receivers cannot verify the sender",
        detail:
          (verified && test.warning) || (test.authentication && checksOf(test.authentication)),
        end: signed ? undefined : domains,
      },
    );
  }
  return (
    <div aria-live="polite">
      <ItemList items={items} />
    </div>
  );
}

function Test({
  current,
  local,
  email,
  onNavigate,
}: {
  current: Sending;
  local: boolean;
  email: string;
} & Go) {
  const domains = (useQuery(domainsQuery()).data?.data ?? []).map((d) => d.name);
  const main = useQuery(instanceQuery()).data?.hostname ?? "";
  const [to, setTo] = useState(email);
  const [chosen, setDomain] = useState("");
  const domain = chosen || main;
  const send = useAction({
    run: () =>
      ask(client.POST("/v1/sending/test", { body: local ? { to: to.trim() } : { domain } })),
  });
  const [, tick] = useState(0);
  const waiting = current.test?.returns && !current.test.arrived_at;
  useEffect(() => {
    if (!waiting) return;
    const timer = setInterval(() => tick((n) => n + 1), 5000);
    return () => clearInterval(timer);
  }, [waiting]);
  return (
    <Section title="Test">
      <Form className="flex flex-col gap-3" onSubmit={() => send.mutate()}>
        <FormError title="The test was not sent." error={send.error} />
        <div className="flex flex-wrap items-end gap-2">
          {local ? (
            <Field label="Send to" className="w-72 max-w-full flex-auto sm:flex-none">
              <Input
                type="email"
                mono
                required
                value={to}
                onChange={(e) => setTo(e.currentTarget.value)}
              />
            </Field>
          ) : domains.length > 1 ? (
            <Field label="From" className="w-72 max-w-full flex-auto sm:flex-none">
              <Select value={domain} onChange={(e) => setDomain(e.currentTarget.value)}>
                {domains.map((d) => (
                  <option key={d}>{d}</option>
                ))}
              </Select>
            </Field>
          ) : null}
          <Button
            variant={current.test ? "secondary" : "primary"}
            type="submit"
            loading={send.isPending}
          >
            {current.test ? "Send another test" : "Send test"}
          </Button>
        </div>
        {current.test && !send.isPending && !send.error ? (
          <Steps test={current.test} sender={senderOf(current)} onNavigate={onNavigate} />
        ) : null}
      </Form>
    </Section>
  );
}

function facts(s: Sending): KeyValueItem[] {
  if (s.mode === "direct")
    return [{ label: "Service", value: "This server, to the servers of the recipients" }];
  const service = senderOf(s);
  return [
    ...(service === s.host ? [] : [{ label: "Service", value: service }]),
    {
      label: "Server",
      value: `${s.host}:${s.port}`,
      mono: true,
      help: s.fixed ? "INBOX_RELAY_URL sets it, where the instance runs." : undefined,
    },
    ...(s.security === "none" ? [{ label: "Encryption", value: "None" }] : []),
    ...(s.username ? [{ label: "User name", value: s.username, mono: true }] : []),
  ];
}

export function SendingPage({ service, onNavigate }: { service?: string } & Go) {
  const query = useQuery(sendingQuery());
  const instance = useQuery(instanceQuery()).data;
  const picked = serviceOf(service);
  const [asking, setAsking] = useState(false);
  const on = Boolean(
    query.data &&
      query.data.mode !== "off" &&
      (query.data.fixed || !(picked || service === "choose")),
  );
  const health = useQuery({ ...healthQuery(), enabled: on });
  const suppressed = useInfiniteQuery({ ...suppressionsQuery(""), enabled: on });
  const domains = useQuery({ ...domainsQuery(), enabled: on });
  const settled = useSettled(health, suppressed, domains);
  const stop = useAction({
    run: () => ask(client.DELETE("/v1/sending")),
    done: () => "Turned sending off",
    failed: "Sending is still on.",
  });
  const current = query.data;
  const changes = service === "choose" && current?.mode !== "off" && !current?.fixed;
  useTitle(
    current && picked && !current.fixed ? picked.label : changes ? "Change the service" : "Sending",
  );
  if (!current || !instance)
    return (
      <>
        <PageHeader title="Sending" />
        {query.isError ? <LoadFailed what="Sending" error={query.error} /> : null}
      </>
    );
  const { local } = instance;
  const back = { label: "Sending", href: sendingPath() };
  if (picked && !current.fixed) {
    const preset = presetOf(picked.id);
    return (
      <>
        <PageHeader title={picked.label} back={back} />
        <div className="max-w-[560px]">
          {preset ? (
            <PresetForm key={preset.id} preset={preset} current={current} onNavigate={onNavigate} />
          ) : picked.id === "direct" ? (
            <DirectForm local={local} onNavigate={onNavigate} />
          ) : (
            <ServerForm current={current} onNavigate={onNavigate} />
          )}
        </div>
      </>
    );
  }
  if (current.mode === "off" || (service === "choose" && !current.fixed))
    return (
      <>
        <PageHeader
          title={changes ? "Change the service" : "Sending"}
          {...(current.mode === "off" ? { status: <Status status="warn">Off</Status> } : { back })}
        />
        {current.problem ? (
          <Alert
            tone="fail"
            title={`${current.problem.charAt(0).toUpperCase()}${current.problem.slice(1)}.`}
          />
        ) : null}
        <Choose current={current} />
      </>
    );
  const header = (
    <PageHeader
      title="Sending"
      actions={
        current.fixed ? undefined : (
          <>
            <Button onClick={() => onNavigate(sendingPath("choose"))}>Change</Button>
            <RowMenu label="More actions" size="md" loading={stop.isPending}>
              <Menu.Item variant="danger" onClick={() => setAsking(true)}>
                Turn off
              </Menu.Item>
            </RowMenu>
            <Confirm
              open={asking}
              onOpenChange={setAsking}
              title="Turn sending off?"
              action="Turn off"
              onConfirm={() => stop.mutate()}
            >
              Mail then stays between the inboxes of this instance. The stored password is deleted.
            </Confirm>
          </>
        )
      }
    />
  );
  if (!settled)
    return (
      <>
        {header}
        <Loading label="how mail leaves" />
      </>
    );
  return (
    <>
      {header}
      <Paused />
      <NearBulk />
      <Card flush>
        <KeyValue divided items={facts(current)} />
      </Card>
      <Test current={current} local={local} email={instance.email} onNavigate={onNavigate} />
      <CameBack />
      <Suppressions />
    </>
  );
}
