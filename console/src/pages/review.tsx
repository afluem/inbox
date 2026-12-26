import { Fragment, type ReactNode, useId, useState } from "react";
import type { Review as Found, Message } from "../api.ts";
import { type Mark, markOfFile, markOfRecipient, marksOfLink, NO_SUBJECT } from "../format.ts";
import { A, Button, cx, LINK, Status, Tooltip } from "../kit/index.ts";
import { type Place, threadPath } from "../paths.ts";

/** How many of a kind show before a person asks for the rest. */
const SHOWN = 5;

/** How much of the address of a link its tooltip shows. */
const TIP = 80;

interface Line {
  id: string;
  what: ReactNode;
  /** A second line under it, such as the whole address of a link. */
  whole?: string;
  marks: Mark[];
  href?: string;
}

/** Whether a line stands alone: it needs a look, or it opens something. */
const apart = (line: Line) => Boolean(line.href) || line.marks.some((mark) => mark.kind);

const cut = (text: string, at: number) => (text.length > at ? `${text.slice(0, at)}…` : text);

/** What a line that needs no look says to who points at it. */
const tipOf = (line: Line) =>
  [line.whole ? cut(line.whole, TIP) : "", ...line.marks.map((mark) => mark.word)]
    .filter(Boolean)
    .join(", ");

/** The lines of one kind. The ones that need a look come first, each on its own, and the rest share one line. */
function Lines({ label, many, lines }: { label: string; many: string; lines: Line[] }) {
  const [all, setAll] = useState(false);
  const id = useId();
  const ordered = [...lines.filter(apart), ...lines.filter((line) => !apart(line))];
  const more = ordered.length - SHOWN;
  const shown = all || more < 2 ? ordered : ordered.slice(0, SHOWN);
  const together = shown.filter((line) => !apart(line));
  return (
    <div className="grid @min-[480px]:grid-cols-[72px_minmax(0,1fr)] items-baseline gap-x-4 gap-y-0.5">
      <dt className="py-0.5 text-muted text-sm">{label}</dt>
      <dd className="min-w-0">
        <ul id={id} className="flex flex-col">
          {shown.filter(apart).map((line) => (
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
                  <A
                    href={line.href}
                    className={cx(
                      LINK,
                      "inline-flex min-h-6 items-center text-sm pointer-coarse:min-h-11",
                    )}
                  >
                    Show
                  </A>
                ) : null}
              </span>
            </li>
          ))}
          {together.length ? (
            <li className="min-w-0 py-0.5 [overflow-wrap:anywhere]">
              {together.map((line, i) => (
                <Fragment key={line.id}>
                  {i ? ", " : null}
                  <Tooltip label={tipOf(line)}>
                    {/* biome-ignore lint/a11y/noNoninteractiveTabindex: the focus shows what pointing at it shows */}
                    <span dir="auto" tabIndex={0} className="rounded-sm">
                      {line.what}
                    </span>
                  </Tooltip>
                </Fragment>
              ))}
            </li>
          ) : null}
        </ul>
        {shown.length < ordered.length ? (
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

const FIELDS = [
  ["to", "To"],
  ["cc", "Cc"],
  ["bcc", "Bcc"],
] as const;

/**
 * What the instance found out about a message by itself, always in the same
 * order: who gets it, that it has no subject, where its links go, what its
 * files are, and what the agent read before. Nothing here comes from what the message says of itself.
 * A link that goes to the same address with the same marks is listed once.
 */
export function Review({
  message: m,
  review,
  place,
  recipients: named = true,
}: {
  message: Message;
  review: Found;
  /** The list the message is read from, which a message opened from here keeps. */
  place?: Partial<Place>;
  /** Whether it lists who gets the message, which the details of a message say themselves. */
  recipients?: boolean;
}) {
  const recipients = [...review.recipients].sort(
    (a, b) =>
      Number(markOfRecipient(b).kind === "warn") - Number(markOfRecipient(a).kind === "warn"),
  );
  const links = new Map(
    (review.links ?? []).map((l) => {
      const marks = marksOfLink(l);
      const id = `${l.url} ${marks.map((mark) => mark.word).join(" ")}`;
      return [id, { id, what: l.site, whole: cut(l.url, WHOLE), marks }];
    }),
  );
  const unnamed = review.findings?.some((found) => found.check === NO_SUBJECT);
  if (!named && !unnamed && !links.size && !review.files?.length && !review.read?.length)
    return null;
  return (
    <dl aria-label="What the instance found" className="@container flex flex-col gap-2">
      {(named ? FIELDS : []).map(([field, label]) => {
        const lines = recipients
          .filter((r) => r.field === field)
          .map((r) => ({ id: r.address, what: r.address, marks: [markOfRecipient(r)] }));
        return lines.length ? (
          <Lines key={field} label={label} many="recipients" lines={lines} />
        ) : null;
      })}
      {unnamed ? (
        <Lines
          label="Subject"
          many="subjects"
          lines={[
            {
              id: NO_SUBJECT,
              what: "None",
              marks: [{ kind: "warn", word: "Recipients see no subject" }],
            },
          ]}
        />
      ) : null}
      {links.size ? <Lines label="Links" many="links" lines={[...links.values()]} /> : null}
      {review.files?.length ? (
        <Lines
          label="Files"
          many="files"
          lines={review.files.map((f) => ({
            id: String(f.index),
            what: m.attachments?.[f.index]?.filename || `File ${f.index + 1}`,
            marks: [markOfFile(f)],
            href: f.received ? threadPath(f.received.thread_id, f.received.id, place) : undefined,
          }))}
        />
      ) : null}
      {review.read?.length ? (
        <Lines
          label="Agent read"
          many="messages"
          lines={review.read.map((r) => ({
            id: r.id,
            what: r.from,
            marks: [{ word: "Unverified sender" }],
            href: threadPath(r.thread_id, r.id, place),
          }))}
        />
      ) : null}
    </dl>
  );
}
