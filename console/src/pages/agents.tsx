import {
  Card,
  CodeBlock,
  type Column,
  CopyValue,
  DataTable,
  ItemList,
  KeyValue,
  PageHeader,
  Section,
  Status,
  Tabs,
  Timestamp,
} from "@afluem/react";
import { useQuery } from "@tanstack/react-query";
import { MessageSquareText } from "lucide-react";
import { useEffect, useRef } from "react";
import { ask, type ConnectedAgent, client } from "../api.ts";
import { ACCESS, stamp } from "../format.ts";
import { agentsQuery, inboxesQuery, instanceQuery } from "../queries.ts";
import { Confirm, LoadFailed, useAction, usePhone, useScopeText, useTitle } from "../ui.tsx";
import { type AgentClientId, agentsPath, guides, prompts } from "./agents-model.ts";

function Disconnect({ agent }: { agent: ConnectedAgent }) {
  const disconnect = useAction({
    run: () => ask(client.DELETE("/v1/agents/{id}", { params: { path: { id: agent.id } } })),
    done: () => `Disconnected ${agent.name}`,
    failed: "The agent was not disconnected.",
  });
  return (
    <Confirm
      trigger={{ loading: disconnect.isPending, children: "Disconnect" }}
      title={`Disconnect ${agent.name}?`}
      action="Disconnect agent"
      onConfirm={() => disconnect.mutate()}
    >
      It loses access at once. Its inboxes and their mail stay.
    </Confirm>
  );
}

export function AgentsPage({ current }: { current: AgentClientId }) {
  const instance = useQuery(instanceQuery()).data;
  const agents = useQuery({ ...agentsQuery(), refetchInterval: 3000 });
  const inboxes = useQuery(inboxesQuery()).data?.data;
  const before = useRef<Set<string>>(undefined);
  if (agents.data) before.current ??= new Set(agents.data.data.map((a) => a.id));
  const fresh = agents.data?.data.find((a) => !before.current?.has(a.id));
  const scope = useScopeText();
  const phone = usePhone();
  const url = `${instance?.public_url ?? window.location.origin}/mcp`;
  const all = guides(url);
  const guide = all.find((g) => g.id === current) ?? all[0];
  const tabs = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const tab = tabs.current?.querySelector(`[href="${agentsPath(current)}"]`);
    const list = tab?.parentElement;
    if (tab instanceof HTMLElement && list)
      list.scrollLeft = tab.offsetLeft - (list.clientWidth - tab.offsetWidth) / 2;
  }, [current]);
  useTitle("Agents");
  const columns: Column<ConnectedAgent>[] = [
    {
      id: "name",
      header: "Agent",
      cell: (a) => a.name,
      detail: (a) =>
        phone
          ? `${ACCESS[a.access].label}, ${a.inboxes.length ? scope(a.inboxes) : "every inbox"}`
          : undefined,
    },
    { id: "access", header: "Access", width: 120, cell: (a) => ACCESS[a.access].label },
    { id: "inboxes", header: "Inboxes", width: 160, cell: (a) => scope(a.inboxes) },
    {
      id: "used",
      header: "Last used",
      width: 150,
      mono: true,
      cell: (a) =>
        a.last_used_at ? (
          <Timestamp value={a.last_used_at}>{stamp(a.last_used_at)}</Timestamp>
        ) : (
          "Never"
        ),
    },
    { id: "actions", header: "", width: 120, align: "end", cell: (a) => <Disconnect agent={a} /> },
  ];
  return (
    <>
      <PageHeader title="Agents" />
      {agents.isError && !agents.data ? (
        <LoadFailed what="The agents" error={agents.error} />
      ) : null}
      {agents.data?.data.length ? (
        <DataTable
          label="Connected agents"
          columns={columns.filter((c) => !phone || !["access", "inboxes", "used"].includes(c.id))}
          rows={agents.data.data}
          rowKey={(a) => a.id}
        />
      ) : null}
      <Card title="Connect an agent" padded>
        <div className="af-stack gap-5">
          <KeyValue items={[{ label: "MCP", value: url, mono: true, copy: true }]} />
          <div ref={tabs} className="min-w-0">
            <Tabs
              label="Agent"
              current={current}
              tabs={all.map((g) => ({ id: g.id, label: g.label, href: agentsPath(g.id) }))}
            />
          </div>
          <ol className="af-stack gap-5" aria-label={`Connect ${guide?.label}`}>
            {guide?.steps.map((step, i) => (
              <li key={step.title} className="af-stack">
                <div className="flex gap-3">
                  <span className="af-mono af-muted">{i + 1}</span>
                  <div className="af-stack af-stack--tight">
                    <strong className="text-body font-semibold text-ink">{step.title}</strong>
                    <span className="af-muted text-body">{step.detail}</span>
                  </div>
                </div>
                {step.code ? (
                  <CodeBlock title={step.code.title} code={step.code.code} copy />
                ) : null}
              </li>
            ))}
          </ol>
          <div aria-live="polite">
            {fresh ? (
              <Status status="ok">{`${fresh.name} is connected`}</Status>
            ) : (
              <Status status="unknown">Waits for the agent to sign in</Status>
            )}
          </div>
        </div>
      </Card>
      <Section title="Ask it">
        <ItemList
          items={prompts(inboxes?.[0]?.address).map((prompt) => ({
            id: prompt,
            lead: <MessageSquareText size={16} aria-hidden />,
            title: <CopyValue>{prompt}</CopyValue>,
          }))}
        />
      </Section>
    </>
  );
}
