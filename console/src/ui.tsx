import {
  Alert,
  Button,
  type ButtonProps,
  Checkbox,
  Dialog,
  EmptyState,
  Input,
  RadioGroup,
  useField,
  useToast,
} from "@afluem/react";
import {
  type InfiniteData,
  type UseInfiniteQueryResult,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { CloudOff } from "lucide-react";
import {
  type ComponentProps,
  type ReactNode,
  useEffect,
  useState,
  useSyncExternalStore,
} from "react";
import { errorText } from "./api.ts";
import { plural } from "./format.ts";
import { inboxesQuery, PAGE_SIZE } from "./queries.ts";

export function useTitle(title: string) {
  useEffect(() => {
    document.title = `${title} - Inbox`;
  }, [title]);
}

const phone = () => window.matchMedia("(max-width: 639px)");

/** Whether the window is a phone's, where a table keeps the columns a person acts on and says the rest in the quieter line. */
export const usePhone = () =>
  useSyncExternalStore(
    (changed) => {
      const query = phone();
      query.addEventListener("change", changed);
      return () => query.removeEventListener("change", changed);
    },
    () => phone().matches,
  );

export function LoadFailed({ what, error }: { what: string; error: unknown }) {
  return (
    <EmptyState
      icon={<CloudOff size={16} aria-hidden />}
      title={`${what} did not load.`}
      description={errorText(error)}
    />
  );
}

/**
 * A change to the instance. Everything on screen is read again after it.
 * `failed` names a failure in a toast; a form leaves it out and shows the
 * error itself.
 */
export function useAction<Input = void, Output = unknown>({
  run,
  done,
  failed,
  onDone,
}: {
  run: (input: Input) => Promise<Output>;
  done?: (output: Output, input: Input) => string;
  failed?: string;
  onDone?: (output: Output, input: Input) => void;
}) {
  const queryClient = useQueryClient();
  const toast = useToast();
  return useMutation({
    mutationFn: run,
    onSuccess: (output, input) => {
      if (done) toast.add({ kind: "ok", title: done(output, input) });
      onDone?.(output, input);
      void queryClient.invalidateQueries();
    },
    onError: (error) => {
      if (failed) toast.add({ kind: "fail", title: failed, description: errorText(error) });
    },
  });
}

export function FormError({ title, error }: { title: string; error: unknown }) {
  if (!error) return null;
  return (
    <Alert tone="fail" title={title}>
      {errorText(error)}
    </Alert>
  );
}

/** The one line under the title of a row: what does not fit is cut. */
export function Detail({ children }: { children: ReactNode }) {
  return <span className="line-clamp-1 [overflow-wrap:anywhere]">{children}</span>;
}

/** A question before something that cannot be undone. */
export function Confirm({
  trigger,
  title,
  children,
  action,
  onConfirm,
  open,
  onOpenChange,
}: {
  trigger?: ButtonProps;
  title: string;
  children?: ReactNode;
  action: string;
  onConfirm: () => void;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      {trigger ? (
        <Dialog.Trigger render={<Button size="sm" variant="ghost" {...trigger} />} />
      ) : null}
      <Dialog.Popup>
        <Dialog.Body>
          <Dialog.Title>{title}</Dialog.Title>
          {children ? <Dialog.Description>{children}</Dialog.Description> : null}
        </Dialog.Body>
        <Dialog.Footer>
          <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
          <Dialog.Close render={<Button variant="danger" onClick={onConfirm} />}>
            {action}
          </Dialog.Close>
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

/** A text of several lines. Inside a `Field` it takes its label and its message from it. */
export function Textarea({
  mono,
  tall,
  ...rest
}: ComponentProps<"textarea"> & { mono?: boolean; tall?: boolean }) {
  const field = useField();
  return (
    <span className="af-input h-auto">
      <textarea
        id={field?.id}
        aria-describedby={field?.describedBy}
        aria-invalid={field?.invalid || undefined}
        className={`block ${tall ? "min-h-48" : "min-h-20"} w-full resize-y bg-transparent px-2.5 py-2 text-ink outline-none [field-sizing:content] ${mono ? "af-mono" : "text-body"}`}
        {...rest}
      />
    </span>
  );
}

/** The inboxes a key, an agent or a webhook reaches; an empty list is every inbox. */
export function InboxScope({
  value,
  onValueChange,
}: {
  value: string[];
  onValueChange: (value: string[]) => void;
}) {
  const [some, setSome] = useState(value.length > 0);
  const [q, setQ] = useState("");
  const every = useQuery(inboxesQuery()).data?.data ?? [];
  const inboxes = useQuery(inboxesQuery(q)).data?.data ?? [];
  return (
    <>
      <RadioGroup
        label="Inboxes"
        value={some ? "some" : "every"}
        onValueChange={(next) => {
          setSome(next === "some");
          onValueChange([]);
        }}
        options={[
          { value: "every", label: "Every inbox", hint: "Also the ones created later." },
          { value: "some", label: "Only some", disabled: every.length === 0 },
        ]}
      />
      {some && every.length > 10 ? (
        <Input
          type="search"
          aria-label="Search inboxes"
          placeholder="Search address or name"
          value={q}
          onChange={(event) => setQ(event.currentTarget.value)}
        />
      ) : null}
      {some ? (
        <fieldset className="af-stack max-h-48 overflow-y-auto" aria-label="Which inboxes">
          {inboxes.map((inbox) => (
            <Checkbox
              key={inbox.id}
              label={inbox.address}
              checked={value.includes(inbox.id)}
              required={value.length === 0}
              onChange={(event) =>
                onValueChange(
                  event.currentTarget.checked
                    ? [...value, inbox.id]
                    : value.filter((id) => id !== inbox.id),
                )
              }
            />
          ))}
        </fieldset>
      ) : null}
    </>
  );
}

/** Names the inboxes of a key, an agent or a webhook. */
export function useScopeText() {
  const list = useQuery(inboxesQuery()).data;
  return (ids: string[]) => {
    if (ids.length === 0) return "Every inbox";
    if (!list) return "";
    const known = ids.flatMap((id) => list.data.find((i) => i.id === id)?.address ?? []);
    const rest = ids.length - known.length;
    if (rest > 0)
      known.push(
        plural(
          rest,
          list.next_cursor ? "more inbox" : "deleted inbox",
          list.next_cursor ? "more inboxes" : "deleted inboxes",
        ),
      );
    return known.join(", ");
  };
}

/** The rows of a paged list and the props of its `LoadMore`, absent when one page holds them all. */
export function rowsOf<Row>(list: UseInfiniteQueryResult<InfiniteData<{ data: Row[] }>>) {
  const pages = list.data?.pages ?? [];
  const rows = pages.flatMap((page) => page.data);
  const more =
    list.hasNextPage || pages.length > 1
      ? {
          shown: rows.length,
          total: rows.length,
          totalCapped: list.hasNextPage,
          step: PAGE_SIZE,
          loading: list.isFetchingNextPage,
          onLoadMore: () => void list.fetchNextPage(),
        }
      : undefined;
  return { rows, more };
}
