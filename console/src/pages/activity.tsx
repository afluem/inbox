import {
  type Column,
  DataTable,
  EmptyState,
  LoadMore,
  PageHeader,
  PageIcon,
  Timestamp,
} from "@afluem/react";
import { useInfiniteQuery } from "@tanstack/react-query";
import type { ActivityEntry } from "../api.ts";
import { stamp } from "../format.ts";
import { activityQuery } from "../queries.ts";
import { LoadFailed, rowsOf, usePhone, useTitle } from "../ui.tsx";

const KIND: Record<ActivityEntry["actor_kind"], string> = {
  person: "Person",
  api_key: "API key",
  agent: "Agent",
  system: "Instance",
};

type Row = ActivityEntry & { key: string };

const COLUMNS: Column<Row>[] = [
  {
    id: "at",
    header: "When, UTC",
    width: 160,
    mono: true,
    cell: (e) => <Timestamp value={e.at}>{stamp(e.at)}</Timestamp>,
  },
  {
    id: "actor",
    header: "Who",
    width: 220,
    cell: (e) => e.actor,
    detail: (e) => KIND[e.actor_kind],
  },
  { id: "action", header: "Action", width: 180, mono: true, cell: (e) => e.action },
  { id: "subject", header: "What", mono: true, cell: (e) => e.subject, detail: (e) => e.detail },
];

const PHONE: Column<Row>[] = [
  {
    id: "action",
    header: "Action",
    mono: true,
    cell: (e) => e.action,
    detail: (e) => (
      <>
        {e.actor}
        <br />
        {e.subject}
      </>
    ),
  },
  {
    id: "at",
    header: "When, UTC",
    width: 124,
    mono: true,
    cell: (e) => <Timestamp value={e.at}>{stamp(e.at).slice(5)}</Timestamp>,
  },
];

export function ActivityPage() {
  const list = useInfiniteQuery(activityQuery());
  const phone = usePhone();
  const { rows, more } = rowsOf(list);
  useTitle("Activity");
  return (
    <>
      <PageHeader title="Activity" />
      {list.isError && !list.data ? <LoadFailed what="The activity" error={list.error} /> : null}
      {rows.length > 0 ? (
        <DataTable
          label="Activity"
          columns={phone ? PHONE : COLUMNS}
          rows={rows.map((entry, i) => ({ ...entry, key: `${rows.length - i}` }))}
          rowKey={(e) => e.key}
          footer={more ? <LoadMore {...more} /> : undefined}
        />
      ) : null}
      {list.data && rows.length === 0 ? (
        <EmptyState icon={<PageIcon name="receipt" />} title="No activity yet." />
      ) : null}
    </>
  );
}
