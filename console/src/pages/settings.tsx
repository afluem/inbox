import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { ask, client, type Instance } from "../api.ts";
import { Button, Card, Input, KeyValue, LINK, PageHeader, Section } from "../kit/index.ts";
import { instanceQuery } from "../queries.ts";
import { FormError, useAction, useTitle } from "../ui.tsx";
import { AccountCard } from "./account.tsx";

const POLICY = {
  approval: "After approval",
  replies: "Answers and trusted recipients",
  anyone: "To anyone",
};

/** Where a value is set, for one that does not change here. */
const setBy = (name: string) => (
  <>
    <code className="font-mono" translate="no">
      {name}
    </code>
    {" sets it, where the instance runs."}
  </>
);

/** Where the instance writes when mail starts to wait for a person. */
function NoticeAddress({ instance }: { instance: Instance }) {
  const [address, setAddress] = useState(instance.notice_address ?? "");
  const save = useAction({
    run: () => ask(client.PATCH("/v1/instance", { body: { notice_address: address.trim() } })),
    done: (saved) =>
      saved.notice_address ? `Notices go to ${saved.notice_address}` : "Turned notices off",
    onDone: (saved) => setAddress(saved.notice_address ?? ""),
  });
  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate();
      }}
    >
      <FormError title="The address was not saved." error={save.error} />
      <div className="flex gap-2">
        <Input
          type="email"
          aria-label="Notice address"
          autoComplete="off"
          placeholder="Nobody"
          value={address}
          onChange={(e) => setAddress(e.currentTarget.value)}
        />
        <Button type="submit" loading={save.isPending}>
          Save
        </Button>
      </div>
    </form>
  );
}

/** The account, and the settings the instance started with: those change where it runs, not here. */
export function SettingsPage() {
  const instance = useQuery(instanceQuery()).data;
  useTitle("Settings");
  if (!instance) return <PageHeader title="Settings" />;
  return (
    <>
      <PageHeader title="Settings" />
      <Section title="Account">
        <AccountCard instance={instance} />
      </Section>
      <Section title="Instance">
        <Card flush>
          <KeyValue
            divided
            items={[
              ...(instance.role === "admin"
                ? [
                    {
                      label: "Notice address",
                      value: <NoticeAddress instance={instance} />,
                      help: "The instance writes here when a message starts to wait for approval or is held, at most once per inbox every 10 minutes and never with what the message says.",
                    },
                  ]
                : []),
              {
                label: "New inboxes send",
                value: POLICY[instance.default_send_policy],
                help: setBy("INBOX_DEFAULT_SEND_POLICY"),
              },
              {
                label: "Hostname",
                value: instance.hostname,
                mono: true,
                copy: true,
                help: setBy("INBOX_HOSTNAME"),
              },
              {
                label: "REST API",
                value: `${instance.public_url}/v1`,
                mono: true,
                copy: true,
                help: setBy("INBOX_PUBLIC_URL"),
              },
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
