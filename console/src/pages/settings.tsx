import { useQuery } from "@tanstack/react-query";
import {
  applyTheme,
  Card,
  KeyValue,
  LINK,
  PageHeader,
  Section,
  Segmented,
  useTheme,
} from "../kit/index.ts";
import { instanceQuery } from "../queries.ts";
import { useTitle } from "../ui.tsx";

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
