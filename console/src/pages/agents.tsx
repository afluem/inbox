import { useQuery } from "@tanstack/react-query";
import { MessageSquareText } from "lucide-react";
import { useEffect, useRef } from "react";
import { ask, type ConnectedAgent, client } from "../api.ts";
import { ACCESS, when } from "../format.ts";
import {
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
} from "../kit/index.ts";
import { agentsQuery, inboxesQuery, instanceQuery } from "../queries.ts";
import { Confirm, LoadFailed, Scope, useAction, useScopeText, useTitle } from "../ui.tsx";
import { type AgentClientId, agentsPath, guides, prompts } from "./agents-model.ts";
import { EditLimits, otherLimits, usageOf } from "./limits.tsx";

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
      brief: (a) =>
        `${a.access === "read" ? "" : `${usageOf(a.limits, a.usage)} in 24 hours · `}${ACCESS[a.access].label} · ${a.inboxes.length ? scope(a.inboxes) : "Every inbox"}`,
    },
    {
      id: "access",
      header: "Access",
      width: 176,
      wide: true,
      cell: (a) => ACCESS[a.access].label,
      detail: (a) => <Scope ids={a.inboxes} />,
    },
    {
      id: "today",
      header: "Last 24 hours",
      width: 216,
      wide: true,
      cell: (a) =>
        a.access === "read" ? <span className="text-faint">-</span> : usageOf(a.limits, a.usage),
      detail: (a) => {
        const rest = otherLimits(a.limits, a.usage);
        return rest ? <span title={rest}>{rest}</span> : undefined;
      },
    },
    {
      id: "used",
      header: "Last used",
      width: 88,
      wide: true,
      align: "end",
      cell: (a) =>
        a.last_used_at ? (
          <Timestamp value={a.last_used_at}>{when(a.last_used_at)}</Timestamp>
        ) : (
          <span className="text-faint">Never</span>
        ),
    },
    {
      id: "actions",
      header: "",
      width: 172,
      align: "end",
      control: true,
      cell: (a) => (
        <span className="flex items-center justify-end">
          {a.access === "read" ? null : (
            <EditLimits
              name={a.name}
              limits={a.limits}
              save={(limits) =>
                ask(
                  client.PATCH("/v1/agents/{id}", {
                    params: { path: { id: a.id } },
                    body: { limits },
                  }),
                )
              }
            />
          )}
          <Disconnect agent={a} />
        </span>
      ),
    },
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
          columns={columns}
          rows={agents.data.data}
          rowKey={(a) => a.id}
        />
      ) : null}
      <Section title="Connect an agent">
        <div className="flex flex-col gap-6 pt-1">
          <KeyValue items={[{ label: "MCP", value: url, mono: true, copy: true }]} />
          <div ref={tabs} className="min-w-0">
            <Tabs
              label="Agent"
              current={current}
              tabs={all.map((g) => ({ id: g.id, label: g.label, href: agentsPath(g.id) }))}
            />
          </div>
          <ol className="flex flex-col gap-6" aria-label={`Connect ${guide?.label}`}>
            {guide?.steps.map((step, i) => (
              <li key={step.title} className="flex min-w-0 gap-3.5">
                <span
                  aria-hidden
                  className="grid size-6 shrink-0 place-items-center rounded-full bg-selected font-medium text-sm tabular-nums"
                >
                  {i + 1}
                </span>
                <div className="flex min-w-0 flex-1 flex-col gap-3 pt-0.5">
                  <div>
                    <strong className="font-medium">{step.title}</strong>
                    <p className="text-muted">{step.detail}</p>
                  </div>
                  {step.code ? <CodeBlock title={step.code.title} code={step.code.code} /> : null}
                </div>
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
      </Section>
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
