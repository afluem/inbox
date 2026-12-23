import {
  Alert,
  Button,
  Card,
  CopyButton,
  EmptyState,
  Field,
  Input,
  LinkList,
  ListSearch,
  LoadMore,
  Menu,
  PageHeader,
  PageIcon,
  RadioGroup,
  Status,
  Tabs,
  Timestamp,
  Toolbar,
} from "@afluem/react";
import { useInfiniteQuery, usePrefetchInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Ellipsis, Search } from "lucide-react";
import { useState } from "react";
import { ask, client, type Inbox, type InboxChanges, type Thread } from "../api.ts";
import { NOTABLE, nameOf, partyOf, STATUS, subjectOf, when } from "../format.ts";
import { INBOXES, inboxPath, threadPath } from "../paths.ts";
import { inboxQuery, messagesQuery, threadsQuery } from "../queries.ts";
import {
  Confirm,
  Detail,
  FormError,
  LoadFailed,
  rowsOf,
  Textarea,
  useAction,
  useTitle,
} from "../ui.tsx";
import { WriteMessage } from "./write.tsx";

const SEND: { value: Inbox["send_policy"]; label: string; hint: string }[] = [
  { value: "approval", label: "After approval", hint: "A person approves every message." },
  {
    value: "replies",
    label: "Answers and trusted recipients",
    hint: "Answers to verified senders, and mail to trusted recipients only, go out at once. A person approves the rest.",
  },
  { value: "anyone", label: "To anyone", hint: "Every message goes out at once." },
];

const RECEIVE: { value: Inbox["receive_policy"]; label: string; hint: string }[] = [
  {
    value: "anyone",
    label: "From anyone",
    hint: "Mail with a forged sender is held for a person.",
  },
  {
    value: "trusted",
    label: "From trusted senders",
    hint: "Also from people the inbox wrote to. A person releases the rest.",
  },
];

function Rules({ inbox }: { inbox: Inbox }) {
  const [draft, setDraft] = useState({
    name: inbox.name,
    send_policy: inbox.send_policy,
    receive_policy: inbox.receive_policy,
    trusted: inbox.trusted.join("\n"),
    daily_limit: String(inbox.daily_limit),
  });
  const set = (next: Partial<typeof draft>) => setDraft({ ...draft, ...next });
  const save = useAction({
    run: () => {
      const body: InboxChanges = {
        ...draft,
        trusted: draft.trusted.split(/[\s,;]+/).filter(Boolean),
        daily_limit: Number(draft.daily_limit),
      };
      return ask(
        client.PATCH("/v1/inboxes/{inbox}", { params: { path: { inbox: inbox.id } }, body }),
      );
    },
    done: () => "Saved the rules",
    onDone: (saved) => set({ trusted: saved.trusted.join("\n") }),
  });
  return (
    <form
      className="af-form max-w-[560px]"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate();
      }}
    >
      <FormError title="The rules were not saved." error={save.error} />
      <Field label="Name">
        <Input
          maxLength={100}
          value={draft.name}
          onChange={(e) => set({ name: e.currentTarget.value })}
        />
      </Field>
      <RadioGroup
        label="Sends"
        value={draft.send_policy}
        onValueChange={(send_policy) => set({ send_policy })}
        options={SEND}
      />
      {draft.send_policy === "anyone" ? (
        <Alert tone="warn" title="A message can persuade an agent to send mail nobody asked for." />
      ) : null}
      <RadioGroup
        label="Receives"
        value={draft.receive_policy}
        onValueChange={(receive_policy) => set({ receive_policy })}
        options={RECEIVE}
      />
      <Field label="Trusted" help="Addresses and domains, one per line">
        <Textarea
          mono
          spellCheck={false}
          placeholder={"ana@example.com\nexample.com"}
          value={draft.trusted}
          onChange={(e) => set({ trusted: e.currentTarget.value })}
        />
      </Field>
      <Field label="Daily limit">
        <Input
          type="number"
          required
          min={0}
          suffix="messages"
          value={draft.daily_limit}
          onChange={(e) => set({ daily_limit: e.currentTarget.value })}
        />
      </Field>
      <div>
        <Button variant="primary" type="submit" loading={save.isPending}>
          Save rules
        </Button>
      </div>
    </form>
  );
}

function threadRow(thread: Thread) {
  const { last } = thread;
  return {
    id: thread.id,
    href: threadPath(thread.id),
    title: subjectOf(last).replace(/^re: /i, ""),
    detail: (
      <Detail>{`${partyOf(last)}${thread.messages > 1 ? `, ${thread.messages} messages` : ""}${last.preview ? `: ${last.preview}` : ""}`}</Detail>
    ),
    end: NOTABLE.has(last.status) ? (
      <Status status={STATUS[last.status].kind}>{STATUS[last.status].word}</Status>
    ) : (
      <Timestamp plain value={last.created_at}>
        {when(last.created_at)}
      </Timestamp>
    ),
  };
}

function Threads({
  inbox,
  q,
  onSearch,
  testing,
  onTest,
}: {
  inbox: Inbox;
  q: string;
  onSearch: (q: string) => void;
  testing: boolean;
  onTest: () => void;
}) {
  const list = useInfiniteQuery(threadsQuery({ inbox: inbox.address, ...(q ? { q } : {}) }));
  const { rows, more } = rowsOf(list);
  if (list.isError && !list.data) return <LoadFailed what="The threads" error={list.error} />;
  if (!list.data) return null;
  if (rows.length === 0 && !q)
    return (
      <EmptyState
        icon={<PageIcon name="envelope" />}
        title="No mail yet."
        action={
          <Button loading={testing} onClick={onTest}>
            Send test message
          </Button>
        }
      />
    );
  return (
    <div className="af-stack grid-cols-1">
      <Toolbar>
        <ListSearch value={q} onSearch={onSearch} label="Search sender, subject or text" />
      </Toolbar>
      {rows.length > 0 ? (
        <LinkList
          label="Threads"
          navigation
          rows={rows.map(threadRow)}
          footer={more ? <LoadMore {...more} /> : undefined}
        />
      ) : (
        <EmptyState icon={<Search size={16} aria-hidden />} title={`No thread matches "${q}".`} />
      )}
    </div>
  );
}

function Held({ inbox }: { inbox: Inbox }) {
  const list = useInfiniteQuery(messagesQuery({ inbox: inbox.id, status: "held" }));
  const { rows, more } = rowsOf(list);
  if (list.isError && !list.data) return <LoadFailed what="The held messages" error={list.error} />;
  if (!list.data) return null;
  if (rows.length === 0)
    return <EmptyState icon={<PageIcon name="envelope" />} title="No held messages." />;
  return (
    <LinkList
      label="Held messages"
      navigation
      rows={rows.map((m) => ({
        id: m.id,
        href: threadPath(m.thread_id, m.id),
        title: subjectOf(m),
        detail: <Detail>{`${nameOf(m.from)}: ${m.preview}`}</Detail>,
        end: (
          <Timestamp plain value={m.created_at}>
            {when(m.created_at)}
          </Timestamp>
        ),
      }))}
      footer={more ? <LoadMore {...more} /> : undefined}
    />
  );
}

export type InboxTab = "threads" | "held" | "rules";

export function InboxPage({
  address,
  tab,
  q,
  onSearch,
  onNavigate,
}: {
  address: string;
  tab: InboxTab;
  q: string;
  onSearch: (q: string) => void;
  onNavigate: (href: string) => void;
}) {
  const [deleting, setDeleting] = useState(false);
  const query = useQuery(inboxQuery(address));
  usePrefetchInfiniteQuery(threadsQuery({ inbox: address, ...(q ? { q } : {}) }));
  const inbox = query.data;
  const test = useAction({
    run: () =>
      ask(
        client.POST("/v1/inboxes/{inbox}/test-message", { params: { path: { inbox: address } } }),
      ),
    done: () => "A test message arrived",
    failed: "The test message was not created.",
  });
  const remove = useAction({
    run: () => ask(client.DELETE("/v1/inboxes/{inbox}", { params: { path: { inbox: address } } })),
    done: () => `Deleted ${address}`,
    failed: "The inbox was not deleted.",
    onDone: () => onNavigate(INBOXES),
  });
  useTitle(address);
  const header = {
    title: address,
    mono: true,
    back: { label: "Inboxes", href: INBOXES },
  };
  if (!inbox)
    return (
      <>
        <PageHeader {...header} />
        {query.isError ? <LoadFailed what="The inbox" error={query.error} /> : null}
      </>
    );
  return (
    <>
      <PageHeader
        {...header}
        description={inbox.name || undefined}
        actions={
          <>
            <CopyButton value={inbox.address} label="Copy address" />
            <Menu.Root>
              <Menu.Trigger
                render={<Button iconOnly aria-label="More actions" loading={remove.isPending} />}
              >
                <Ellipsis size={16} aria-hidden />
              </Menu.Trigger>
              <Menu.Popup align="end">
                <Menu.Item onClick={() => test.mutate()}>Send test message</Menu.Item>
                <Menu.Separator />
                <Menu.Item variant="danger" onClick={() => setDeleting(true)}>
                  Delete inbox
                </Menu.Item>
              </Menu.Popup>
            </Menu.Root>
            <Confirm
              open={deleting}
              onOpenChange={setDeleting}
              title={`Delete ${inbox.address}?`}
              action="Delete inbox"
              onConfirm={() => remove.mutate()}
            >
              Its mail is deleted too and cannot be restored. New mail to the address is refused.
            </Confirm>
            <WriteMessage from={inbox.address} onNavigate={onNavigate} />
          </>
        }
      />
      <Tabs
        label="Inbox"
        current={tab}
        tabs={[
          { id: "threads", label: "Threads", href: inboxPath(inbox.address) },
          {
            id: "held",
            label: "Held",
            href: inboxPath(inbox.address, "held"),
            count: inbox.held,
            tone: "warn",
          },
          { id: "rules", label: "Rules", href: inboxPath(inbox.address, "rules") },
        ]}
      />
      {tab === "threads" ? (
        <Threads
          inbox={inbox}
          q={q}
          onSearch={onSearch}
          testing={test.isPending}
          onTest={() => test.mutate()}
        />
      ) : null}
      {tab === "held" ? <Held inbox={inbox} /> : null}
      {tab === "rules" ? (
        <Card padded>
          <Rules key={inbox.id} inbox={inbox} />
        </Card>
      ) : null}
    </>
  );
}
