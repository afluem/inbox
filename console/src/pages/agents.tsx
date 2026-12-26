import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { ask, type ConnectedAgent, client } from "../api.ts";
import { ACCESS, when } from "../format.ts";
import {
  Button,
  CodeBlock,
  type Column,
  CopyValue,
  DataTable,
  Menu,
  PageHeader,
  Status,
  Tabs,
  Timestamp,
} from "../kit/index.ts";
import { agentsQuery, inboxesQuery, instanceQuery } from "../queries.ts";
import { Confirm, LoadFailed, RowMenu, Scope, useAction, useReach, useTitle } from "../ui.tsx";
import { type AgentClientId, agentsPath, guides, prompts } from "./agents-model.ts";
import { EditLimits, limitsText } from "./limits.tsx";

function Actions({ agent }: { agent: ConnectedAgent }) {
  const [asked, setAsked] = useState<"limits" | "disconnect">();
  const params = { path: { id: agent.id } };
  const disconnect = useAction({
    run: () => ask(client.DELETE("/v1/agents/{id}", { params })),
    done: () => `Disconnected ${agent.name}`,
    failed: "The agent was not disconnected.",
  });
  const toggle = (what: typeof asked) => (open: boolean) => setAsked(open ? what : undefined);
  return (
    <>
      <RowMenu of={agent.name} loading={disconnect.isPending}>
        <Menu.Item onClick={() => setAsked("limits")}>Limits</Menu.Item>
        <Menu.Separator />
        <Menu.Item variant="danger" onClick={() => setAsked("disconnect")}>
          Disconnect
        </Menu.Item>
      </RowMenu>
      <EditLimits
        open={asked === "limits"}
        onOpenChange={toggle("limits")}
        name={agent.name}
        writes={agent.access !== "read"}
        limits={agent.limits}
        save={(limits) => ask(client.PATCH("/v1/agents/{id}", { params, body: { limits } }))}
      />
      <Confirm
        open={asked === "disconnect"}
        onOpenChange={toggle("disconnect")}
        title={`Disconnect ${agent.name}?`}
        action="Disconnect agent"
        onConfirm={() => disconnect.mutate()}
      >
        It loses access at once. Its inboxes and their mail stay.
      </Confirm>
    </>
  );
}

function Step({ n, title, children }: { n: number; title: string; children?: ReactNode }) {
  return (
    <li className="flex min-w-0 gap-3.5">
      <span
        aria-hidden
        className="grid size-6 shrink-0 place-items-center rounded-full bg-selected font-medium text-sm tabular-nums"
      >
        {n}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-2.5 pt-0.5">
        <strong className="font-medium">{title}</strong>
        {children}
      </div>
    </li>
  );
}

/** How to connect one client, and whether an agent came while somebody reads it. */
function Connect({ current, fresh }: { current: AgentClientId; fresh?: ConnectedAgent }) {
  const instance = useQuery(instanceQuery()).data;
  const inboxes = useQuery(inboxesQuery()).data?.data;
  const all = guides(`${instance?.public_url ?? window.location.origin}/mcp`);
  const guide = all.find((g) => g.id === current);
  const tabs = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const tab = tabs.current?.querySelector(`[href="${agentsPath(current)}"]`);
    const list = tab?.parentElement;
    if (tab instanceof HTMLElement && list)
      list.scrollLeft = tab.offsetLeft - (list.clientWidth - tab.offsetWidth) / 2;
  }, [current]);
  const steps = guide?.steps ?? [];
  return (
    <div className="flex flex-col gap-6">
      <div ref={tabs} className="min-w-0">
        <Tabs
          label="Agent"
          current={current}
          tabs={all.map((g) => ({ id: g.id, label: g.label, href: agentsPath(g.id) }))}
        />
      </div>
      <ol className="flex flex-col gap-6" aria-label={`Connect ${guide?.label}`}>
        {steps.map(({ title, detail, code }, i) => (
          <Step key={title} n={i + 1} title={title}>
            {detail ? <p className="-mt-2 text-muted">{detail}</p> : null}
            {code ? <CodeBlock {...code} /> : null}
            {i === steps.length - 1 ? (
              <div aria-live="polite">
                {fresh ? (
                  <Status status="ok">{`${fresh.name} is connected`}</Status>
                ) : (
                  <Status status="unknown">Waits for the agent to sign in</Status>
                )}
              </div>
            ) : null}
          </Step>
        ))}
        <Step n={steps.length + 1} title="Ask it">
          <ul className="flex flex-col gap-2">
            {prompts(inboxes?.[0]?.address).map((prompt) => (
              <li key={prompt}>
                <CopyValue>{prompt}</CopyValue>
              </li>
            ))}
          </ul>
        </Step>
      </ol>
    </div>
  );
}

/** The agents that are connected, or how to connect one: on its own page, and in place of an empty list. */
export function AgentsPage({
  current,
  onNavigate,
}: {
  current?: AgentClientId;
  onNavigate: (href: string) => void;
}) {
  const agents = useQuery({ ...agentsQuery(), refetchInterval: 3000 });
  const before = useRef<Set<string>>(undefined);
  if (agents.data) before.current ??= new Set(agents.data.data.map((a) => a.id));
  const fresh = agents.data?.data.find((a) => !before.current?.has(a.id));
  const reach = useReach();
  useTitle(current ? "Connect an agent" : "Agents");
  if (current)
    return (
      <>
        <PageHeader title="Connect an agent" back={{ label: "Agents", href: agentsPath() }} />
        <Connect current={current} fresh={fresh} />
      </>
    );
  const columns: Column<ConnectedAgent>[] = [
    {
      id: "name",
      header: "Name",
      cell: (a) => a.name,
      detail: (a) => limitsText(a.limits, a.usage),
      brief: (a) => reach(ACCESS[a.access].label, a.inboxes),
    },
    {
      id: "access",
      header: "Access",
      width: 136,
      wide: true,
      cell: (a) => ACCESS[a.access].label,
    },
    {
      id: "inboxes",
      header: "Inboxes",
      width: 216,
      wide: true,
      cell: (a) => <Scope ids={a.inboxes} />,
    },
    {
      id: "used",
      header: "Last used",
      width: 96,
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
      width: 56,
      align: "end",
      control: true,
      cell: (a) => <Actions agent={a} />,
    },
  ];
  const some = Boolean(agents.data?.data.length);
  return (
    <>
      <PageHeader
        title="Agents"
        actions={
          some ? (
            <Button variant="primary" onClick={() => onNavigate(agentsPath("claude-code"))}>
              <Plus size={16} aria-hidden />
              Connect agent
            </Button>
          ) : undefined
        }
      />
      {agents.isError && !agents.data ? (
        <LoadFailed what="The agents" error={agents.error} />
      ) : null}
      {some ? (
        <DataTable
          label="Connected agents"
          columns={columns}
          rows={agents.data?.data ?? []}
          rowKey={(a) => a.id}
        />
      ) : null}
      {agents.data && before.current?.size === 0 ? (
        <Connect current="claude-code" fresh={fresh} />
      ) : null}
    </>
  );
}
