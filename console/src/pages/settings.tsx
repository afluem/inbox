import { Card, KeyValue, PageHeader } from "@afluem/react";
import { useQuery } from "@tanstack/react-query";
import { instanceQuery } from "../queries.ts";
import { useTitle } from "../ui.tsx";

const POLICY = {
  approval: "After approval",
  replies: "Answers and trusted recipients",
  anyone: "To anyone",
};

/** The settings the instance started with; they change where it runs, not here. */
export function SettingsPage() {
  const instance = useQuery(instanceQuery()).data;
  useTitle("Instance");
  if (!instance) return <PageHeader title="Instance" />;
  return (
    <>
      <PageHeader title="Instance" />
      <Card padded>
        <KeyValue
          wide
          items={[
            { label: "Account", value: instance.email },
            { label: "Version", value: instance.version, mono: true },
            { label: "Hostname", value: instance.hostname, mono: true, copy: true },
            { label: "API", value: `${instance.public_url}/v1`, mono: true, copy: true },
            { label: "MCP", value: `${instance.public_url}/mcp`, mono: true, copy: true },
            {
              label: "Contract",
              value: (
                <a className="af-link" href="/openapi.json" target="_blank" rel="noreferrer">
                  openapi.json
                </a>
              ),
            },
            { label: "Relay", value: instance.relay ?? "None. Set INBOX_RELAY_URL to send." },
            {
              label: "New inboxes",
              value: `Send: ${POLICY[instance.default_send_policy].toLowerCase()}`,
            },
          ]}
        />
      </Card>
    </>
  );
}
