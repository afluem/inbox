import { useInfiniteQuery } from "@tanstack/react-query";
import { Bot, KeyRound, type LucideIcon, Server, User } from "lucide-react";
import { useState } from "react";
import type { ActivityEntry } from "../api.ts";
import { when } from "../format.ts";
import {
  type Column,
  DataTable,
  EmptyState,
  ListSearch,
  LoadMore,
  PageHeader,
  Timestamp,
} from "../kit/index.ts";
import { activityQuery } from "../queries.ts";
import { LoadFailed, rowsOf, useTitle } from "../ui.tsx";

const KIND: Record<ActivityEntry["actor_kind"], { word: string; icon: LucideIcon }> = {
  person: { word: "Person", icon: User },
  api_key: { word: "API key", icon: KeyRound },
  agent: { word: "Agent", icon: Bot },
  system: { word: "Instance", icon: Server },
};

const ACTION: Record<string, string> = {
  "account.created": "Joined",
  "account.logged_in": "Logged in",
  "account.logged_out_elsewhere": "Logged out elsewhere",
  "account.notices_off": "Turned their notices off",
  "account.notices_on": "Turned their notices on",
  "account.password_changed": "Changed their password",
  "passkey.added": "Added a passkey",
  "passkey.removed": "Deleted a passkey",
  "passkeys.optional": "Made passkeys optional at",
  "passkeys.required": "Asked everyone for a passkey at",
  "account.password_reset": "Set a new password",
  "address.allowed": "Allowed again",
  "address.suppressed": "Suppressed",
  "agent.changed": "Changed the limits of an agent",
  "agent.connected": "Connected an agent",
  "agent.disconnected": "Revoked an agent",
  "domain.added": "Added a domain",
  "domain.deleted": "Deleted a domain",
  "domain.key_canceled": "Deleted the new DKIM key of",
  "domain.key_made": "Made a DKIM key for",
  "domain.key_used": "Signs with the new DKIM key of",
  "inbox.changed": "Changed the rules",
  "inbox.created": "Created an inbox",
  "inbox.deleted": "Deleted an inbox",
  "key.changed": "Changed the limits of a key",
  "key.created": "Created a key",
  "key.revoked": "Revoked a key",
  "message.approved": "Approved a message",
  "message.deleted": "Deleted a message",
  "message.refused": "Refused a message",
  "message.rejected": "Rejected a message",
  "message.released": "Released a message",
  "message.written": "Wrote a message",
  "notice.failed": "Could not send a notice to",
  "notice.sent": "Sent a notice to",
  "notices.changed": "Changed where notices go",
  "person.changed": "Changed the access of",
  "person.invited": "Invited",
  "person.password_link": "Made a password link for",
  "person.removed": "Removed",
  "person.uninvited": "Deleted the invitation of",
  "screening.changed": "Changed the screening program",
  "screening.secret": "Made a new secret for the screening program",
  "screening.stopped": "Revoked the screening program",
  "sending.changed": "Changed sending",
  "sending.paused": "Asked for a person before mail of",
  "sending.resumed": "Let send again",
  "sending.stopped": "Turned sending off",
  "webhook.changed": "Changed a webhook",
  "webhook.created": "Created a webhook",
  "webhook.deleted": "Deleted a webhook",
  "webhook.stopped": "Stopped a webhook",
};

type Row = ActivityEntry & { key: string };

/** What an entry is about, after its action: for a message, who it is to or from instead of its ID. What somebody did with their own account names them once. */
const about = (e: ActivityEntry) =>
  e.subject.startsWith("msg_") && e.detail
    ? e.detail
    : [e.subject === e.actor ? "" : e.subject, e.detail].filter(Boolean).join(", ");

const actionOf = (entry: ActivityEntry) => ACTION[entry.action] ?? entry.action;

/** What the instance calls each action and each kind of actor, beside the words this page shows for it. */
const NAMED = [
  ...Object.entries(ACTION).map(([name, shown]) => ({ name, shown })),
  ...Object.entries(KIND).map(([name, { word }]) => ({ name, shown: word })),
].map(({ name, shown }) => ({ name, shown: shown.toLowerCase() }));

/** The longest search the instance takes. */
const LONGEST = 2000;

/** What the instance is asked for what a person looks for: each word, or the name the instance has for an action or a kind of actor that this page shows with that word. */
const asked = (q: string) => {
  const words = [...new Set(q.toLowerCase().split(/\s+/).filter(Boolean))];
  const named = words
    .map((word) =>
      [word, ...NAMED.filter((n) => n.shown.includes(word)).map((n) => n.name)].join("|"),
    )
    .join(" ");
  return named.length <= LONGEST ? named : words.join(" ").slice(0, LONGEST);
};

/** An entry in one line: what was done in ink, and to what beside it. What does not fit shows whole in a tooltip. */
function What({ entry }: { entry: ActivityEntry }) {
  const action = actionOf(entry);
  const rest = about(entry);
  const id = entry.subject.startsWith("msg_") ? ` (${entry.subject})` : "";
  return (
    <span data-full={`${action} ${rest}${id}`}>
      {action}
      {rest ? <span className="font-normal text-muted">{` ${rest}`}</span> : null}
    </span>
  );
}

/** Who did it, with what kind of actor that is as an icon. */
function Who({ entry }: { entry: ActivityEntry }) {
  const { word, icon: Icon } = KIND[entry.actor_kind];
  const who = entry.actor_kind === "system" ? word : entry.actor;
  return (
    <span data-full={`${word}: ${entry.actor}`}>
      <Icon size={14} aria-label={word} className="mr-2 inline align-[-2px] text-faint" />
      {who}
    </span>
  );
}

const COLUMNS: Column<Row>[] = [
  {
    id: "what",
    header: "What",
    cell: (e) => <What entry={e} />,
    brief: (e) => <Who entry={e} />,
  },
  { id: "who", header: "Who", width: 208, wide: true, cell: (e) => <Who entry={e} /> },
  {
    id: "at",
    header: "When",
    width: 80,
    align: "end",
    cell: (e) => <Timestamp value={e.at}>{when(e.at)}</Timestamp>,
  },
];

export function ActivityPage() {
  const [q, setQ] = useState("");
  const list = useInfiniteQuery(activityQuery(asked(q)));
  const { rows, more } = rowsOf(list);
  const keyed = rows.map((entry, i) => ({ ...entry, key: `${rows.length - i}` }));
  useTitle("Activity");
  return (
    <>
      <PageHeader title="Activity" />
      {list.isError && !list.data ? (
        <LoadFailed what="The activity" error={list.error} />
      ) : (
        <div className="flex flex-col gap-3">
          <div className="sm:max-w-80">
            <ListSearch label="Search the activity" value={q} onSearch={setQ} />
          </div>
          <DataTable
            label="Activity"
            columns={COLUMNS}
            rows={keyed}
            rowKey={(e) => e.key}
            loading={list.isPending}
            empty={<EmptyState title={q ? `No activity matches "${q}".` : "No activity yet."} />}
            footer={more ? <LoadMore {...more} /> : undefined}
          />
        </div>
      )}
    </>
  );
}
