import {
  EmptyState,
  LinkList,
  LoadMore,
  PageHeader,
  PageIcon,
  Tabs,
  Timestamp,
} from "@afluem/react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { nameOf, subjectOf, when } from "../format.ts";
import { REVIEW, threadPath } from "../paths.ts";
import { instanceQuery, messagesQuery } from "../queries.ts";
import { Detail, LoadFailed, rowsOf, useTitle } from "../ui.tsx";
import type { Review } from "./thread.tsx";

const EMPTY: Record<Review, string> = {
  approve: "Nothing waits for approval.",
  held: "No held messages.",
};

/** What only a person decides: which mail leaves, and which mail agents may read. */
export function ReviewPage({ tab }: { tab: Review }) {
  const instance = useQuery(instanceQuery()).data;
  const list = useInfiniteQuery(
    messagesQuery({ status: tab === "held" ? "held" : "waiting_approval" }),
  );
  const { rows, more } = rowsOf(list);
  useTitle("Review");
  return (
    <>
      <PageHeader title="Review" />
      <Tabs
        label="Review"
        current={tab}
        tabs={[
          { id: "approve", label: "To approve", href: REVIEW, count: instance?.waiting_approval },
          { id: "held", label: "Held", href: `${REVIEW}?tab=held`, count: instance?.held },
        ]}
      />
      {list.isError && !list.data ? <LoadFailed what="The messages" error={list.error} /> : null}
      {rows.length > 0 ? (
        <LinkList
          label={tab === "held" ? "Held messages" : "Messages to approve"}
          navigation
          rows={rows.map((m) => ({
            id: m.id,
            href: threadPath(m.thread_id, m.id, tab),
            title: subjectOf(m),
            detail: (
              <Detail>
                {tab === "held"
                  ? `${nameOf(m.from)} to ${m.inbox}: ${m.preview}`
                  : `${m.inbox} to ${m.to.join(", ")}: ${m.preview}`}
              </Detail>
            ),
            end: (
              <Timestamp plain value={m.created_at}>
                {when(m.created_at)}
              </Timestamp>
            ),
          }))}
          footer={more ? <LoadMore {...more} /> : undefined}
        />
      ) : null}
      {list.data && rows.length === 0 ? (
        <EmptyState icon={<PageIcon name="rubberStamp" />} title={EMPTY[tab]} />
      ) : null}
    </>
  );
}
