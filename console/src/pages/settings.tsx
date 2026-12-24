import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { ask, client, type Instance } from "../api.ts";
import { ROLE } from "../format.ts";
import {
  applyTheme,
  Button,
  Card,
  Field,
  Input,
  KeyValue,
  LINK,
  PageHeader,
  Section,
  Segmented,
  useTheme,
} from "../kit/index.ts";
import { instanceQuery } from "../queries.ts";
import { FormError, useAction, useTitle } from "../ui.tsx";

const POLICY = {
  approval: "After approval",
  replies: "Answers and trusted recipients",
  anyone: "To anyone",
};

/** The name of the setting that holds a value, where the instance runs. */
const setBy = (name: string) => (
  <code className="font-mono text-xs" translate="no">
    {name}
  </code>
);

/** Where the instance writes when mail starts to wait for a person. */
function Notices({ instance }: { instance: Instance }) {
  const [address, setAddress] = useState(instance.notice_address ?? "");
  const save = useAction({
    run: () => ask(client.PATCH("/v1/instance", { body: { notice_address: address.trim() } })),
    done: (saved) =>
      saved.notice_address ? `Notices go to ${saved.notice_address}` : "Turned notices off",
    onDone: (saved) => setAddress(saved.notice_address ?? ""),
  });
  return (
    <Card>
      <form
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault();
          save.mutate();
        }}
      >
        <FormError title="The address was not saved." error={save.error} />
        <Field
          label="Notice address"
          help="When a message starts to wait for approval or is held, the instance writes here: which inbox, why, how many wait, and a link to Review. At most once per inbox every 10 minutes, and never with what the message says. Approving stays here, signed in. Empty turns notices off"
        >
          <Input
            type="email"
            autoComplete="off"
            placeholder="you@example.com"
            value={address}
            onChange={(e) => setAddress(e.currentTarget.value)}
          />
        </Field>
        <div>
          <Button type="submit" loading={save.isPending}>
            Save address
          </Button>
        </div>
      </form>
    </Card>
  );
}

/** The account, and the settings the instance started with: those change where it runs, not here. */
export function SettingsPage() {
  const instance = useQuery(instanceQuery()).data;
  const theme = useTheme();
  useTitle("Settings");
  if (!instance) return <PageHeader title="Settings" />;
  return (
    <>
      <PageHeader title="Settings" />
      <Section title="Account">
        <Card flush>
          <KeyValue
            divided
            items={[
              { label: "Email", value: instance.email },
              { label: "Role", value: ROLE[instance.role].label },
              {
                label: "Appearance",
                value: (
                  <Segmented
                    label="Appearance"
                    value={theme}
                    onValueChange={applyTheme}
                    options={[
                      { value: "system", label: "Device" },
                      { value: "light", label: "Light" },
                      { value: "dark", label: "Dark" },
                    ]}
                  />
                ),
              },
            ]}
          />
        </Card>
      </Section>
      {instance.role === "admin" ? (
        <Section title="Notices">
          <Notices instance={instance} />
        </Section>
      ) : null}
      <Section title="Instance">
        <Card flush>
          <KeyValue
            divided
            items={[
              {
                label: "Hostname",
                value: instance.hostname,
                mono: true,
                copy: true,
                note: setBy("INBOX_HOSTNAME"),
              },
              {
                label: "New inboxes send",
                value: POLICY[instance.default_send_policy],
                note: setBy("INBOX_DEFAULT_SEND_POLICY"),
              },
              { label: "Version", value: instance.version, mono: true },
            ]}
          />
        </Card>
      </Section>
      <Section title="API">
        <Card flush>
          <KeyValue
            divided
            items={[
              {
                label: "REST",
                value: `${instance.public_url}/v1`,
                mono: true,
                copy: true,
                note: setBy("INBOX_PUBLIC_URL"),
              },
              { label: "MCP", value: `${instance.public_url}/mcp`, mono: true, copy: true },
              {
                label: "Contract",
                value: (
                  <a className={LINK} href="/openapi.json" target="_blank" rel="noreferrer">
                    openapi.json
                  </a>
                ),
              },
            ]}
          />
        </Card>
      </Section>
    </>
  );
}
