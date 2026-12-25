import { type ReactNode, useId, useState } from "react";
import type { Review as Found, Message } from "../api.ts";
import { type Mark, markOfFile, markOfRecipient, marksOfLink } from "../format.ts";
import { A, Button, cx, LINK, Status } from "../kit/index.ts";
import { threadPath } from "../paths.ts";

/** How many of a kind show before a person asks for the rest. */
const SHOWN = 5;

interface Line {
  id: string;
  what: ReactNode;
  /** A second line under it, such as the whole address of a link. */
  whole?: string;
  marks: Mark[];
  href?: string;
}

function Lines({ label, many, lines }: { label: string; many: string; lines: Line[] }) {
  const [all, setAll] = useState(false);
  const id = useId();
  const more = lines.length - SHOWN;
  const shown = all || more < 2 ? lines : lines.slice(0, SHOWN);
  return (
    <div className="grid @min-[480px]:grid-cols-[72px_minmax(0,1fr)] items-baseline gap-x-4 gap-y-0.5 py-2">
      <dt className="py-0.5 text-muted text-sm">{label}</dt>
      <dd className="min-w-0">
        <ul id={id} className="flex flex-col">
          {shown.map((line) => (
            <li
              key={line.id}
              className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 py-0.5"
            >
              <span
                className={cx(
                  "min-w-0 max-w-full flex-1 [overflow-wrap:anywhere]",
                  line.whole ? "basis-full" : "basis-52",
                )}
              >
                <span dir="auto">{line.what}</span>
                {line.whole ? (
                  <span className="block font-mono text-muted text-xs leading-5 [word-break:break-all]">
                    {line.whole}
                  </span>
                ) : null}
              </span>
              <span className="flex flex-wrap items-center gap-x-3">
                {line.marks.map((mark) =>
                  mark.kind ? (
                    <Status key={mark.word} status={mark.kind}>
                      <span className={cx("whitespace-normal", mark.kind === "warn" && "text-ink")}>
                        {mark.word}
                      </span>
                    </Status>
                  ) : (
                    <span key={mark.word} className="text-muted text-sm">
                      {mark.word}
                    </span>
                  ),
                )}
                {line.href ? (
                  <A href={line.href} className={cx(LINK, "text-sm")}>
                    Show
                  </A>
                ) : null}
              </span>
            </li>
          ))}
        </ul>
        {shown.length < lines.length ? (
          <Button
            size="sm"
            variant="ghost"
            aria-controls={id}
            className="-ml-2"
            onClick={() => setAll(true)}
          >
            {`Show ${more} more ${many}`}
          </Button>
        ) : null}
      </dd>
    </div>
  );
}

const WHOLE = 400;

const cutAt = (text: string) => (text.length > WHOLE ? `${text.slice(0, WHOLE)}…` : text);

const FIELDS = [
  ["to", "To"],
  ["cc", "Cc"],
  ["bcc", "Bcc"],
] as const;

/**
 * What the instance found out about a message by itself, always in the same
 * order: who gets it, where its links go, what its files are, and what the
 * agent read before. Nothing here comes from what the message says of itself.
 */
export function Review({ message: m, review }: { message: Message; review: Found }) {
  const recipients = [...review.recipients].sort(
    (a, b) =>
      Number(markOfRecipient(b).kind === "warn") - Number(markOfRecipient(a).kind === "warn"),
  );
  return (
    <dl aria-label="What the instance found" className="@container divide-y divide-line">
      {FIELDS.map(([field, label]) => {
        const lines = recipients
          .filter((r) => r.field === field)
          .map((r) => ({ id: r.address, what: r.address, marks: [markOfRecipient(r)] }));
        return lines.length ? (
          <Lines key={field} label={label} many="recipients" lines={lines} />
        ) : null;
      })}
      {review.links?.length ? (
        <Lines
          label="Links"
          many="links"
          lines={review.links.map((l, i) => ({
            id: `${i} ${l.url}`,
            what: l.site,
            whole: cutAt(l.url),
            marks: marksOfLink(l),
          }))}
        />
      ) : null}
      {review.files?.length ? (
        <Lines
          label="Files"
          many="files"
          lines={review.files.map((f) => ({
            id: String(f.index),
            what: m.attachments?.[f.index]?.filename || `File ${f.index + 1}`,
            marks: [markOfFile(f)],
            href: f.received ? threadPath(f.received.thread_id, f.received.id) : undefined,
          }))}
        />
      ) : null}
      {review.read?.length ? (
        <Lines
          label="Read before"
          many="messages"
          lines={review.read.map((r) => ({
            id: r.id,
            what: r.from,
            marks: [{ word: "Unverified sender" }],
            href: threadPath(r.thread_id, r.id),
          }))}
        />
      ) : null}
    </dl>
  );
}
