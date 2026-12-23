import {
  Alert,
  Button,
  Card,
  Dialog,
  Field,
  FileAttachment,
  KeyValue,
  type KeyValueItem,
  Menu,
  PageHeader,
  Segmented,
  Status,
  Timestamp,
} from "@afluem/react";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { Ellipsis } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { ask, client, type Message } from "../api.ts";
import { checksOf, nameOf, STATUS, senderStatus, size, stamp, subjectOf } from "../format.ts";
import { inboxPath, REVIEW, SENDING, threadPath } from "../paths.ts";
import { domainsQuery, instanceQuery, messagesQuery, threadQuery } from "../queries.ts";
import { Confirm, FormError, LoadFailed, Textarea, useAction, useTitle } from "../ui.tsx";

export type Review = "approve" | "held";

type Decision = "approve" | "release" | "reject";

function decide(id: string, decision: Decision, note?: string) {
  const params = { path: { id } };
  if (decision === "approve") return ask(client.POST("/v1/messages/{id}/approve", { params }));
  if (decision === "release") return ask(client.POST("/v1/messages/{id}/release", { params }));
  return ask(
    client.POST("/v1/messages/{id}/reject", {
      params,
      body: note?.trim() ? { note: note.trim() } : {},
    }),
  );
}

function Reject({ onReject }: { onReject: (note: string) => void }) {
  const [note, setNote] = useState("");
  return (
    <Dialog.Root>
      <Dialog.Trigger render={<Button />}>Reject</Dialog.Trigger>
      <Dialog.Popup>
        <Dialog.Body className="af-form">
          <Dialog.Title>Reject message?</Dialog.Title>
          <Field label="Note to the agent" help="Optional">
            <Textarea
              maxLength={1000}
              placeholder="Ask for the invoice number first."
              value={note}
              onChange={(e) => setNote(e.currentTarget.value)}
            />
          </Field>
        </Dialog.Body>
        <Dialog.Footer>
          <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
          <Dialog.Close render={<Button variant="danger" onClick={() => onReject(note)} />}>
            Reject message
          </Dialog.Close>
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

function Pending({ message, onDecided }: { message: Message; onDecided: () => void }) {
  const decision = useAction({
    run: ({ kind, note }: { kind: Decision; note?: string }) => decide(message.id, kind, note),
    done: (_, { kind }) =>
      ({
        approve: "Approved the message",
        release: "Released the message",
        reject: "Rejected the message",
      })[kind],
    failed: "The message did not change.",
    onDone: onDecided,
  });
  const pending = decision.isPending ? decision.variables.kind : undefined;
  if (message.status === "held")
    return (
      <Alert
        tone="warn"
        title={message.reason ?? "This message is held."}
        action={
          <Button
            variant="primary"
            loading={pending === "release"}
            onClick={() => decision.mutate({ kind: "release" })}
          >
            Release to agents
          </Button>
        }
      />
    );
  return (
    <div className="flex flex-wrap items-center gap-3">
      <Button
        variant="primary"
        loading={pending === "approve"}
        onClick={() => decision.mutate({ kind: "approve" })}
      >
        Approve and send
      </Button>
      <Reject onReject={(note) => decision.mutate({ kind: "reject", note })} />
      {message.reason ? <span className="af-muted">{message.reason}</span> : null}
    </div>
  );
}

const addresses = (list: { address: string }[] | undefined) =>
  (list ?? []).map((a) => a.address).join(", ");

function facts(m: Message): KeyValueItem[] {
  const items: KeyValueItem[] = [];
  if (m.from.name) items.push({ label: "From", value: m.from.address, mono: true });
  items.push({ label: "To", value: addresses(m.to) || "-", mono: true });
  if (m.cc?.length) items.push({ label: "Cc", value: addresses(m.cc), mono: true });
  if (m.bcc?.length) items.push({ label: "Bcc", value: m.bcc.join(", "), mono: true });
  if (m.reply_to) items.push({ label: "Reply to", value: m.reply_to, mono: true });
  if (m.created_by) items.push({ label: "Written by", value: m.created_by });
  if (m.decided_by) items.push({ label: "Decided by", value: m.decided_by });
  if (m.note) items.push({ label: "Note", value: m.note });
  for (const code of m.codes ?? [])
    items.push({ label: "Code", value: code, mono: true, copy: true });
  const a = m.direction === "inbound" ? m.authentication : undefined;
  if (a) items.push({ label: "Checks", value: checksOf(a) });
  return items;
}

function MessageMenu({ message, onDeleted }: { message: Message; onDeleted: () => void }) {
  const [asking, setAsking] = useState(false);
  const remove = useAction({
    run: () => ask(client.DELETE("/v1/messages/{id}", { params: { path: { id: message.id } } })),
    done: () => "Deleted the message",
    failed: "The message was not deleted.",
    onDone: onDeleted,
  });
  return (
    <>
      <Menu.Root>
        <Menu.Trigger
          render={<Button size="sm" variant="ghost" iconOnly aria-label="More actions" />}
        >
          <Ellipsis size={16} aria-hidden />
        </Menu.Trigger>
        <Menu.Popup align="end">
          <Menu.Item render={<a href={`/v1/messages/${message.id}/raw`} download />}>
            Download original
          </Menu.Item>
          <Menu.Separator />
          <Menu.Item variant="danger" onClick={() => setAsking(true)}>
            Delete message
          </Menu.Item>
        </Menu.Popup>
      </Menu.Root>
      <Confirm
        open={asking}
        onOpenChange={setAsking}
        title="Delete message?"
        action="Delete message"
        onConfirm={() => remove.mutate()}
      >
        It cannot be restored.
      </Confirm>
    </>
  );
}

/** The version people read. One to approve opens on the HTML, which is what most recipients see. */
function Body({ message }: { message: Message }) {
  const waits = message.status === "waiting_approval";
  const [view, setView] = useState<"text" | "html">(waits && message.has_html ? "html" : "text");
  return (
    <>
      {waits && message.text_differs ? (
        <Alert
          tone="warn"
          title="The HTML and the text say different things. Read both before you approve."
        />
      ) : null}
      {message.has_html ? (
        <Segmented
          label="Version"
          value={view}
          onValueChange={setView}
          options={[
            { value: "text", label: "Text" },
            { value: "html", label: "HTML" },
          ]}
        />
      ) : null}
      {view === "html" ? (
        <iframe
          title={`HTML of ${subjectOf(message)}`}
          src={`/v1/messages/${message.id}/html`}
          sandbox=""
          className="h-[480px] w-full rounded-md border border-line bg-white"
        />
      ) : (
        <p className="max-w-[72ch] whitespace-pre-wrap text-body text-ink [overflow-wrap:anywhere]">
          {message.text || <span className="af-muted">No text</span>}
        </p>
      )}
      {message.truncated ? (
        <Alert title="The text is cut here. The original has all of it." />
      ) : null}
    </>
  );
}

function MessageCard({
  message: m,
  onDecided,
  onDeleted,
}: {
  message: Message;
  onDecided: () => void;
  onDeleted: () => void;
}) {
  const status = m.status === "received" ? senderStatus(m) : STATUS[m.status];
  const undecided = m.status === "held" || m.status === "waiting_approval";
  return (
    <Card
      id={m.id}
      className="scroll-mt-4"
      title={nameOf(m.from)}
      padded
      aside={
        <span className="flex items-center gap-3">
          <Status status={status.kind}>{status.word}</Status>
          <Timestamp value={m.created_at}>{stamp(m.created_at)}</Timestamp>
          <MessageMenu message={m} onDeleted={onDeleted} />
        </span>
      }
    >
      <div className="af-stack gap-5">
        {m.status === "held" ? <Pending message={m} onDecided={onDecided} /> : null}
        <KeyValue wide items={facts(m)} />
        {m.hidden_text ? (
          <Alert
            tone="warn"
            title="The HTML hides text from people. The text version leaves it out."
          />
        ) : null}
        {!undecided && m.reason ? (
          <Alert tone={status.kind === "fail" ? "fail" : "info"} title={m.reason} />
        ) : null}
        <Body message={m} />
        {m.attachments?.map((file) => (
          <FileAttachment
            key={file.index}
            name={file.filename || `File ${file.index + 1}`}
            detail={`${file.content_type}, ${size(file.size)}`}
            action={
              <Button
                size="sm"
                render={
                  <a
                    href={`/v1/messages/${m.id}/attachments/${file.index}`}
                    download={file.filename}
                  />
                }
              >
                Download
              </Button>
            }
          />
        ))}
        {m.status === "waiting_approval" ? <Pending message={m} onDecided={onDecided} /> : null}
      </div>
    </Card>
  );
}

/** A person's own answer. It leaves at once: nobody approves it. */
function Reply({
  to,
  primary,
  onNavigate,
}: {
  to: Message;
  primary: boolean;
  onNavigate: (href: string) => void;
}) {
  const [text, setText] = useState("");
  const sendingOff = useQuery(instanceQuery()).data?.sending === "off";
  const domains = useQuery(domainsQuery()).data?.data;
  const address = to.reply_to || to.from.address;
  const send = useAction({
    run: () => ask(client.POST("/v1/messages", { body: { in_reply_to: to.id, text } })),
    done: (m) => `Replied to ${addresses(m.to)}`,
    onDone: () => setText(""),
  });
  if (sendingOff && domains && !domains.some((d) => address.endsWith(`@${d.name}`)))
    return (
      <Alert
        title={`Sending is off, so a reply cannot reach ${address}.`}
        action={
          <Button size="sm" onClick={() => onNavigate(SENDING)}>
            Set up sending
          </Button>
        }
      />
    );
  return (
    <form
      className="af-form"
      onSubmit={(event) => {
        event.preventDefault();
        send.mutate();
      }}
    >
      <FormError title="The reply was not sent." error={send.error} />
      <Field label={`Reply to ${address}`}>
        <Textarea required value={text} onChange={(e) => setText(e.currentTarget.value)} />
      </Field>
      <div>
        <Button
          type="submit"
          variant={primary ? "primary" : "secondary"}
          disabled={!text.trim()}
          loading={send.isPending}
        >
          Send reply
        </Button>
      </div>
    </form>
  );
}

export function ThreadPage({
  id,
  anchor,
  review,
  onNavigate,
}: {
  id: string;
  /** The message the link points at. */
  anchor: string;
  review?: Review;
  onNavigate: (href: string) => void;
}) {
  const query = useInfiniteQuery(threadQuery(id));
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = query;
  const queryClient = useQueryClient();
  const messages = useMemo(
    () => query.data?.pages.toReversed().flatMap((page) => page.data),
    [query.data],
  );
  const first = messages?.[0];
  const title = first ? subjectOf(first) : "Thread";
  useTitle(title);

  const scrolled = useRef("");
  useEffect(() => {
    if (!anchor || !messages || scrolled.current === anchor) return;
    if (hasNextPage && !messages.some((m) => m.id === anchor)) {
      if (!isFetchingNextPage) void fetchNextPage();
      return;
    }
    scrolled.current = anchor;
    document.getElementById(anchor)?.scrollIntoView({ block: "start" });
  }, [anchor, messages, hasNextPage, isFetchingNextPage, fetchNextPage]);

  const onDecided = async () => {
    if (!review) return;
    const status = review === "held" ? "held" : "waiting_approval";
    const list = await queryClient
      .fetchInfiniteQuery({ ...messagesQuery({ status }), staleTime: 0 })
      .catch(() => undefined);
    const next = list?.pages[0]?.data[0];
    onNavigate(
      next
        ? threadPath(next.thread_id, next.id, review)
        : `${REVIEW}${review === "held" ? "?tab=held" : ""}`,
    );
  };

  const back = review
    ? { label: "Review", href: `${REVIEW}${review === "held" ? "?tab=held" : ""}` }
    : first
      ? { label: first.inbox, href: inboxPath(first.inbox) }
      : undefined;
  if (!messages || !first)
    return (
      <>
        <PageHeader title={title} back={back} />
        {query.isError ? <LoadFailed what="The thread" error={query.error} /> : null}
      </>
    );
  const answered = messages.findLast(
    (m) => m.direction === "inbound" && m.status === "received" && !m.test,
  );
  const undecided = messages.some((m) => m.status === "held" || m.status === "waiting_approval");
  return (
    <>
      <PageHeader title={title} back={back} />
      <div className="af-stack gap-5">
        {hasNextPage ? (
          <div>
            <Button loading={isFetchingNextPage} onClick={() => void fetchNextPage()}>
              Show earlier messages
            </Button>
          </div>
        ) : null}
        {messages.map((m) => (
          <MessageCard
            key={m.id}
            message={m}
            onDecided={onDecided}
            onDeleted={() => {
              if (review) void onDecided();
              else if (messages.length === 1) onNavigate(inboxPath(m.inbox));
            }}
          />
        ))}
        {answered ? (
          <Reply key={answered.id} to={answered} primary={!undecided} onNavigate={onNavigate} />
        ) : null}
      </div>
    </>
  );
}
