import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ask, client, type Instance, type Person } from "../api.ts";
import { plural } from "../format.ts";
import {
  A,
  Button,
  Card,
  Checkbox,
  Form,
  Input,
  KeyValue,
  LINK,
  Loading,
  PageHeader,
  Section,
} from "../kit/index.ts";
import { SENDING } from "../paths.ts";
import { accountQuery, instanceQuery, peopleQuery } from "../queries.ts";
import { Confirm, FormError, Proof, useAction, useSettled, useTitle } from "../ui.tsx";
import { AccountCard } from "./account.tsx";

const POLICY = {
  approval: "After approval",
  replies: "Answers and trusted recipients go out, the rest waits",
  anyone: "To anyone",
};

const NOTICES = "Email the instance's notices to";

/** Where the instance writes when mail starts to wait for a person. Without sending it writes to nobody, so there is nothing to enter. */
function NoticeAddress({ instance }: { instance: Instance }) {
  const kept = instance.notice_address ?? "";
  const [address, setAddress] = useState(kept);
  const save = useAction({
    run: () => ask(client.PATCH("/v1/instance", { body: { notice_address: address.trim() } })),
    done: (saved) =>
      saved.notice_address ? `Notices go to ${saved.notice_address}` : "Turned notices off",
    onDone: (saved) => setAddress(saved.notice_address ?? ""),
  });
  if (instance.sending === "off")
    return (
      <span className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
        {kept || "Nobody"}
        <A href={SENDING} className={LINK}>
          Set up sending
        </A>
      </span>
    );
  return (
    <Form className="flex flex-col gap-3" onSubmit={() => save.mutate()}>
      <FormError title="The address was not saved." error={save.error} />
      <div className="flex gap-2">
        <Input
          type="email"
          aria-label={NOTICES}
          autoComplete="off"
          placeholder="Nobody"
          value={address}
          onChange={(e) => setAddress(e.currentTarget.value)}
        />
        <Button type="submit" disabled={address.trim() === kept} loading={save.isPending}>
          Save
        </Button>
      </div>
    </Form>
  );
}

/** Whether everyone needs a passkey. The rule holds at once, so turning it on asks first and says whom it stops. */
function PasskeyRule({ people, required }: { people: Person[]; required: boolean }) {
  const queryClient = useQueryClient();
  const [asking, setAsking] = useState(false);
  const save = useAction({
    run: (passkeys_required: boolean) =>
      ask(client.PATCH("/v1/instance", { body: { passkeys_required } })),
    done: (saved) =>
      saved.passkeys_required ? "Everyone needs a passkey" : "Passkeys are optional",
    failed: "The rule did not change.",
    onDone: (saved) => queryClient.setQueryData(instanceQuery().queryKey, saved),
  });
  const without = people.filter((p) => p.passkeys === 0);
  const own = without.some((p) => p.you) && !required;
  const stopped = without.length
    ? `${plural(without.length, "person has", "people have")} none, and ${without.length === 1 ? "adds" : "add"} one before anything else.`
    : "Everyone has one. Who joins later adds one first.";
  return (
    <>
      <Checkbox
        label="Everyone needs one"
        hint={own ? "Add a passkey to your account first." : stopped}
        checked={save.isPending ? save.variables : required}
        disabled={own}
        onChange={(event) => (event.currentTarget.checked ? setAsking(true) : save.mutate(false))}
      />
      <Confirm
        open={asking}
        onOpenChange={setAsking}
        title="Require a passkey from everyone?"
        action="Require a passkey"
        onConfirm={() => save.mutate(true)}
      >
        {stopped}
      </Confirm>
      <Proof before={save} />
    </>
  );
}

/** The account, and the instance: what an administrator changes here first, then what the instance started with. */
export function SettingsPage() {
  const instance = useQuery(instanceQuery()).data;
  const admin = instance?.role === "admin";
  const account = useQuery(accountQuery());
  const people = useQuery({ ...peopleQuery(), enabled: admin });
  useTitle("Settings");
  const ready = useSettled(account, ...(admin ? [people] : []));
  if (!instance || !ready)
    return (
      <>
        <PageHeader title="Settings" />
        <Loading label="the settings" />
      </>
    );
  return (
    <>
      <PageHeader title="Settings" />
      <Section title="Account">
        <AccountCard instance={instance} />
      </Section>
      <Section title="Instance" help="Environment variables set these.">
        <Card flush>
          <KeyValue
            divided
            items={[
              ...(admin
                ? [
                    {
                      label: NOTICES,
                      value: <NoticeAddress instance={instance} />,
                      help: "The instance writes here when a message starts to wait for approval or is held, at most once per inbox every 10 minutes and never with what the message says.",
                    },
                  ]
                : []),
              ...(admin && people.data
                ? [
                    {
                      label: "Passkeys",
                      value: (
                        <PasskeyRule
                          people={people.data.data}
                          required={instance.passkeys_required}
                        />
                      ),
                    },
                  ]
                : []),
              { label: "New inboxes send", value: POLICY[instance.default_send_policy] },
              { label: "Hostname", value: instance.hostname, mono: true, copy: true },
              { label: "REST API", value: `${instance.public_url}/v1`, mono: true, copy: true },
              { label: "MCP", value: `${instance.public_url}/mcp`, mono: true, copy: true },
              {
                label: "OpenAPI",
                value: (
                  <a className={LINK} href="/openapi.json" target="_blank" rel="noreferrer">
                    openapi.json
                  </a>
                ),
              },
              { label: "Version", value: instance.version, mono: true },
            ]}
          />
        </Card>
      </Section>
    </>
  );
}
