import { useInfiniteQuery } from "@tanstack/react-query";
import { History } from "lucide-react";
import type { ReactNode } from "react";
import type { ActivityEntry } from "../api.ts";
import { when } from "../format.ts";
import {
  type Column,
  DataTable,
  EmptyState,
  LoadMore,
  PageHeader,
  Timestamp,
} from "../kit/index.ts";
import { activityQuery } from "../queries.ts";
import { LoadFailed, rowsOf, useNarrow, useTitle } from "../ui.tsx";

const KIND: Record<ActivityEntry["actor_kind"], string> = {
  person: "Person",
  api_key: "API key",
  agent: "Agent",
  system: "Instance",
};

const ACTION: Record<string, string> = {
  "account.created": "Created the account",
  "account.logged_in": "Logged in",
  "account.password_reset": "Set a new password",
  "agent.connected": "Connected an agent",
  "agent.disconnected": "Disconnected an agent",
  "domain.added": "Added a domain",
  "domain.deleted": "Deleted a domain",
  "inbox.changed": "Changed the rules",
  "inbox.created": "Created an inbox",
  "inbox.deleted": "Deleted an inbox",
  "key.created": "Created a key",
  "key.revoked": "Revoked a key",
  "message.approved": "Approved a message",
  "message.deleted": "Deleted a message",
  "message.rejected": "Rejected a message",
  "message.released": "Released a message",
  "message.written": "Wrote a message",
  "sending.changed": "Changed sending",
  "sending.stopped": "Turned sending off",
  "webhook.changed": "Changed a webhook",
  "webhook.created": "Created a webhook",
  "webhook.deleted": "Deleted a webhook",
};

type Row = ActivityEntry & { key: string };

/** What an entry is about: for a message, who it is to or from before its ID. */
function about(e: ActivityEntry): { main: string; detail: ReactNode } {
  if (!e.subject.startsWith("msg_") || !e.detail) return { main: e.subject, detail: e.detail };
  return {
    main: e.detail.charAt(0).toUpperCase() + e.detail.slice(1),
    detail: <span className="font-mono text-xs">{e.subject}</span>,
  };
}

const COLUMNS: Column<Row>[] = [
  { id: "action", header: "Action", width: 180, cell: (e) => ACTION[e.action] ?? e.action },
  {
    id: "subject",
    header: "What",
    cell: (e) => about(e).main,
    detail: (e) => about(e).detail,
  },
  {
    id: "actor",
    header: "Who",
    width: 160,
    cell: (e) => e.actor,
    detail: (e) => KIND[e.actor_kind],
  },
  {
    id: "at",
    header: "When",
    width: 72,
    align: "end",
    cell: (e) => <Timestamp value={e.at}>{when(e.at)}</Timestamp>,
  },
];

const NARROW: Column<Row>[] = [
  {
    id: "action",
    header: "Action",
    cell: (e) => ACTION[e.action] ?? e.action,
    detail: (e) => (
      <>
        {about(e).main}
        <br />
        {e.actor}
      </>
    ),
  },
  {
    id: "at",
    header: "When",
    width: 64,
    align: "end",
    cell: (e) => <Timestamp value={e.at}>{when(e.at)}</Timestamp>,
  },
];

export function ActivityPage() {
  const list = useInfiniteQuery(activityQuery());
  const narrow = useNarrow();
  const { rows, more } = rowsOf(list);
  useTitle("Activity");
  return (
    <>
      <PageHeader title="Activity" />
      {list.isError && !list.data ? <LoadFailed what="The activity" error={list.error} /> : null}
      {rows.length > 0 ? (
        <DataTable
          label="Activity"
          columns={narrow ? NARROW : COLUMNS}
          rows={rows.map((entry, i) => ({ ...entry, key: `${rows.length - i}` }))}
          rowKey={(e) => e.key}
          footer={more ? <LoadMore {...more} /> : undefined}
        />
      ) : null}
      {list.data && rows.length === 0 ? (
        <EmptyState icon={<History size={16} />} title="No activity yet." />
      ) : null}
    </>
  );
}
