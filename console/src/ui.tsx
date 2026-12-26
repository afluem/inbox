import {
  type InfiniteData,
  type UseInfiniteQueryResult,
  type UseMutationResult,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { Ellipsis, Fingerprint } from "lucide-react";
import {
  type KeyboardEvent,
  type ReactNode,
  useEffect,
  useState,
  useSyncExternalStore,
} from "react";
import { ApiError, ask, client, errorText, fieldError, type Role, reaches } from "./api.ts";
import { plural } from "./format.ts";
import {
  A,
  Alert,
  Button,
  type ButtonProps,
  Checkbox,
  Dialog,
  EmptyState,
  Field,
  Input,
  LINK,
  Menu,
  RadioGroup,
  useToast,
} from "./kit/index.ts";
import { askPasskey, hasPasskeys } from "./passkey.ts";
import { INBOXES } from "./paths.ts";
import { accountQuery, inboxesQuery, instanceQuery, passkeyLoginQuery } from "./queries.ts";

/** Names the page in the tab of the browser; `undefined` leaves that to another part of it. */
export function useTitle(title: string | undefined) {
  useEffect(() => {
    if (title) document.title = `${title} - Inbox`;
  }, [title]);
}

/** Whether the person who is signed in has a role, or one that does more. */
export const useRole = (needs: Role) =>
  reaches(useQuery({ ...instanceQuery(), enabled: false }).data?.role, needs);

/** The email of the person who is signed in. */
export const useMe = () => useQuery({ ...instanceQuery(), enabled: false }).data?.email;

/** Command and Enter, or Control and Enter, send what a person writes. */
export function submitKeys(event: KeyboardEvent<HTMLTextAreaElement>) {
  if (event.key !== "Enter" || !(event.metaKey || event.ctrlKey)) return;
  event.preventDefault();
  event.currentTarget.form?.requestSubmit();
}

const useMedia = (media: string) =>
  useSyncExternalStore(
    (changed) => {
      const query = window.matchMedia(media);
      query.addEventListener("change", changed);
      return () => query.removeEventListener("change", changed);
    },
    () => window.matchMedia(media).matches,
  );

/** Whether a person asked their system for less motion. */
export const isStill = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;

/** Whether the window is as narrow as a phone, where a bar keeps its room for the title. */
export const usePhone = () => useMedia("(max-width: 639px)");

/** Whether a list and a thread fit side by side. */
export const useWide = () => useMedia("(min-width: 1120px)");

/** Says that something did not load, or that it is not there, with the way back. */
export function LoadFailed({ what, error }: { what: string; error: unknown }) {
  if (error instanceof ApiError && error.status === 404)
    return (
      <EmptyState
        title={`${what} does not exist.`}
        action={
          <A href={INBOXES} className={LINK}>
            All inboxes
          </A>
        }
      />
    );
  return <EmptyState title={`${what} did not load.`} description={errorText(error)} />;
}

/** Whether the instance wants the password before a change that lets somebody in. */
const needsProof = (error: unknown) => error instanceof ApiError && error.code === "proof_required";

/**
 * A change to the instance. Everything on screen is read again after it, and
 * after what `onDone` waits for.
 * `failed` names a failure in a toast; a form leaves it out and shows the
 * error itself. One that lets somebody in also needs a `Proof`.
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
  onDone?: (output: Output, input: Input) => unknown;
}) {
  const queryClient = useQueryClient();
  const toast = useToast();
  return useMutation({
    mutationFn: run,
    onSuccess: (output, input) => {
      const title = done?.(output, input);
      if (title) toast.add({ kind: "ok", title });
      void Promise.resolve(onDone?.(output, input)).then(() => queryClient.invalidateQueries());
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) void queryClient.invalidateQueries();
      if (failed && !needsProof(error))
        toast.add({ kind: "fail", title: failed, description: errorText(error) });
    },
  });
}

/** Why a form was not taken. What is about one of `fields` shows under that field instead. */
export function FormError({
  title,
  error,
  fields = [],
}: {
  title: string;
  error: unknown;
  fields?: string[];
}) {
  if (!error || needsProof(error) || fields.some((field) => fieldError(error, field))) return null;
  return (
    <Alert tone="fail" title={title}>
      {errorText(error)}
    </Alert>
  );
}

function ProofForm({ onDone }: { onDone: () => void }) {
  const [password, setPassword] = useState("");
  const email = useMe();
  const account = useQuery({ ...accountQuery(), enabled: hasPasskeys() }).data;
  const has = Boolean(account?.passkeys.length);
  const { data: challenge, refetch } = useQuery({ ...passkeyLoginQuery(), enabled: has });
  const prove = useAction({
    run: () => ask(client.POST("/v1/account/proof", { body: { password } })),
    onDone,
  });
  const sign = useAction({
    run: async () => {
      let proved = false;
      try {
        const passkey = challenge && (await askPasskey(challenge));
        if (passkey) {
          await ask(client.POST("/v1/account/proof", { body: { passkey } }));
          proved = true;
        }
      } finally {
        if (!proved) void refetch();
      }
      return proved;
    },
    onDone: (proved) => {
      if (proved) onDone();
    },
  });
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        event.stopPropagation();
        prove.mutate();
      }}
    >
      <Dialog.Header>
        <Dialog.Title>Confirm it is you</Dialog.Title>
        <Dialog.Description>
          {`You logged in more than 15 minutes ago. Give your password, or ${has ? "use your passkey" : "log in again"}.`}
        </Dialog.Description>
      </Dialog.Header>
      <Dialog.Body>
        <FormError
          title="That did not work."
          error={sign.error ?? prove.error}
          fields={["password"]}
        />
        <input type="email" autoComplete="username" value={email ?? ""} readOnly hidden />
        <Field label="Password" error={fieldError(prove.error, "password")}>
          <Input
            required
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.currentTarget.value)}
          />
        </Field>
      </Dialog.Body>
      <Dialog.Footer>
        {challenge?.available ? (
          <Button
            className="mr-auto"
            loading={sign.isPending}
            onClick={() => {
              prove.reset();
              sign.mutate();
            }}
          >
            <Fingerprint size={16} aria-hidden />
            Use a passkey
          </Button>
        ) : null}
        <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
        <Button variant="primary" type="submit" loading={prove.isPending}>
          Continue
        </Button>
      </Dialog.Footer>
    </form>
  );
}

/**
 * Asks for the password when the instance wants it before a change, and then
 * makes the change. It stands inside the dialog the change is made in.
 */
export function Proof<Output, Input>({
  before: change,
}: {
  before: UseMutationResult<Output, Error, Input>;
}) {
  return (
    <Dialog.Root
      open={needsProof(change.error)}
      onOpenChange={(open) => {
        if (!open) change.reset();
      }}
    >
      <Dialog.Popup>
        <ProofForm onDone={() => change.mutate(change.variables as Input)} />
      </Dialog.Popup>
    </Dialog.Root>
  );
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
        <Dialog.Header>
          <Dialog.Title>{title}</Dialog.Title>
          {children ? <Dialog.Description>{children}</Dialog.Description> : null}
        </Dialog.Header>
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

/** What can be done with one row of a list. */
export function RowMenu({
  of,
  loading,
  children,
}: {
  of: string;
  loading?: boolean;
  children: ReactNode;
}) {
  return (
    <Menu.Root>
      <Menu.Trigger
        render={
          <Button
            size="sm"
            variant="ghost"
            iconOnly
            aria-label={`Actions for ${of}`}
            loading={loading}
          />
        }
      >
        <Ellipsis size={16} aria-hidden />
      </Menu.Trigger>
      <Menu.Popup align="end">{children}</Menu.Popup>
    </Menu.Root>
  );
}

/** The inboxes a person, a key, an agent or a webhook reaches; an empty list is every inbox. */
export function InboxScope({
  value,
  onValueChange,
}: {
  value: string[];
  onValueChange: (value: string[]) => void;
}) {
  const [some, setSome] = useState(value.length > 0);
  const [q, setQ] = useState("");
  const [first] = useState(value);
  const every = useQuery(inboxesQuery()).data?.data ?? [];
  const found = useQuery(inboxesQuery(q)).data?.data ?? [];
  const inboxes = [
    ...found.filter((i) => first.includes(i.id)),
    ...found.filter((i) => !first.includes(i.id)),
  ];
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
          { value: "every", label: "Every inbox" },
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
        <fieldset
          className="scroll-quiet relative -mt-2 max-h-52 overflow-y-auto rounded-lg border border-line px-3.5 py-1.5"
          aria-label="Which inboxes"
        >
          {inboxes.length === 0 ? (
            <p className="py-1.5 text-muted">
              No inbox matches
              <input
                type="checkbox"
                className="absolute opacity-0"
                aria-label="Choose an inbox"
                tabIndex={-1}
                required={value.length === 0}
              />
            </p>
          ) : null}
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

/** Names the inboxes of a person, a key, an agent or a webhook. */
function useScope() {
  const list = useQuery(inboxesQuery()).data;
  return (ids: string[]) => {
    if (ids.length === 0) return ["Every inbox"];
    if (!list) return [];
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
    return known;
  };
}

/** What somebody may do and in which inboxes, in one line. */
export function useReach() {
  const scope = useScope();
  return (may: string, ids: string[]) =>
    `${may} in ${ids.length ? scope(ids).join(", ") : "every inbox"}`;
}

/** The inboxes that ids name, on one line: the first, and how many more. Pointing at it names them all. */
export function Scope({ ids }: { ids: string[] }) {
  const names = useScope()(ids);
  const more = names.length - 1;
  return (
    <span className="flex min-w-0 items-baseline gap-1.5" title={names.join(", ")}>
      <span className="truncate">{names[0]}</span>
      {more > 0 ? (
        <span className="shrink-0 text-faint text-sm tabular-nums">{`+${more}`}</span>
      ) : null}
    </span>
  );
}

/** The rows of a paged list and the props of its `LoadMore`, absent when one page holds them all. */
export function rowsOf<Row>(list: UseInfiniteQueryResult<InfiniteData<{ data: Row[] }>>) {
  const pages = list.data?.pages ?? [];
  const rows = pages.flatMap((page) => page.data);
  const more =
    list.hasNextPage || pages.length > 1
      ? {
          shown: rows.length,
          loading: list.isFetchingNextPage,
          onLoadMore: list.hasNextPage ? () => void list.fetchNextPage() : undefined,
        }
      : undefined;
  return { rows, more };
}
