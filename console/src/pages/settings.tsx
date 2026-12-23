import { useQuery } from "@tanstack/react-query";
import { Card, KeyValue, LINK, PageHeader } from "../kit/index.ts";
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
  useTitle("Settings");
  if (!instance) return <PageHeader title="Settings" />;
  return (
    <>
      <PageHeader title="Settings" />
      <Card>
        <KeyValue
          items={[
            { label: "Account", value: instance.email },
            { label: "Version", value: instance.version, mono: true },
            { label: "Hostname", value: instance.hostname, mono: true, copy: true },
            { label: "API", value: `${instance.public_url}/v1`, mono: true, copy: true },
            { label: "MCP", value: `${instance.public_url}/mcp`, mono: true, copy: true },
            {
              label: "Contract",
              value: (
                <a className={LINK} href="/openapi.json" target="_blank" rel="noreferrer">
                  openapi.json
                </a>
              ),
            },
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
