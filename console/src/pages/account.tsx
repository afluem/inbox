import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Fingerprint, X } from "lucide-react";
import { type ReactNode, useState } from "react";
import { type Account, ask, client, fieldError, type Instance, type Passkey } from "../api.ts";
import { plural, ROLE, when } from "../format.ts";
import {
  applyTheme,
  Button,
  Card,
  Checkbox,
  Dialog,
  Field,
  Input,
  KeyValue,
  Segmented,
  useTheme,
} from "../kit/index.ts";
import { hasPasskeys, makePasskey, thisBrowser } from "../passkey.ts";
import { accountQuery, instanceQuery } from "../queries.ts";
import { Confirm, FormError, Proof, useAction, useRole } from "../ui.tsx";

/** Has the browser make a passkey, and the instance keep it. Without a password, the login has to be fresh. */
export async function addPasskey(email: string, name: string, password?: string) {
  const options = await ask(
    client.POST("/v1/account/passkeys/challenge", { body: password ? { password } : {} }),
  );
  const made = await makePasskey(options, email);
  return ask(client.POST("/v1/account/passkeys", { body: { name, ...made } }));
}

/** A button and the dialog it opens, whose form starts empty each time. */
function Ask({
  button,
  children,
}: {
  button: ReactNode;
  children: (close: () => void) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger render={<Button size="sm" />}>{button}</Dialog.Trigger>
      <Dialog.Popup>{children(() => setOpen(false))}</Dialog.Popup>
    </Dialog.Root>
  );
}

function PasswordForm({ account, onDone }: { account: Account; onDone: () => void }) {
  const [current, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  const save = useAction({
    run: () => ask(client.POST("/v1/account/password", { body: { current, password } })),
    done: () => "Changed your password",
    onDone,
  });
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate();
      }}
    >
      <Dialog.Header>
        <Dialog.Title>Change password</Dialog.Title>
        <Dialog.Description>
          You are logged out in every other browser.
          {account.role === "admin" ? " Invitations and password links you made end." : null}
          {account.passkeys.length > 0
            ? " Your passkeys stay: remove any you do not recognize."
            : null}
        </Dialog.Description>
      </Dialog.Header>
      <Dialog.Body>
        <FormError
          title="The password did not change."
          error={save.error}
          fields={["current", "password"]}
        />
        <input type="email" autoComplete="username" value={account.email} readOnly hidden />
        <Field label="Current password" error={fieldError(save.error, "current")}>
          <Input
            required
            type="password"
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.currentTarget.value)}
          />
        </Field>
        <Field
          label="New password"
          help="At least 12 characters"
          error={fieldError(save.error, "password")}
        >
          <Input
            required
            type="password"
            minLength={12}
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.currentTarget.value)}
          />
        </Field>
      </Dialog.Body>
      <Dialog.Footer>
        <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
        <Button variant="primary" type="submit" loading={save.isPending}>
          Change password
        </Button>
      </Dialog.Footer>
    </form>
  );
}

function PasskeyForm({
  email,
  first,
  onDone,
}: {
  email: string;
  /** Whether the person has no passkey yet, so that this one changes how they log in. */
  first: boolean;
  onDone: () => void;
}) {
  const [name, setName] = useState(thisBrowser);
  const [password, setPassword] = useState("");
  const add = useAction({
    run: () => addPasskey(email, name, password),
    done: (passkey) => `Added ${passkey.name}`,
    onDone,
  });
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        add.mutate();
      }}
    >
      <Dialog.Header>
        <Dialog.Title>Add a passkey</Dialog.Title>
        {first ? (
          <Dialog.Description>
            After this, your password alone does not log you in, and you are logged out in every
            other browser. If you lose the passkey, you need a password link from an administrator,
            or access to the server.
          </Dialog.Description>
        ) : null}
      </Dialog.Header>
      <Dialog.Body>
        <FormError
          title="The passkey was not added."
          error={add.error}
          fields={["password", "name"]}
        />
        <input type="email" autoComplete="username" value={email} readOnly hidden />
        <Field label="Password" error={fieldError(add.error, "password")}>
          <Input
            required
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.currentTarget.value)}
          />
        </Field>
        <Field label="Name of the passkey" error={fieldError(add.error, "name")}>
          <Input
            required
            maxLength={100}
            autoComplete="off"
            value={name}
            onChange={(e) => setName(e.currentTarget.value)}
          />
        </Field>
      </Dialog.Body>
      <Dialog.Footer>
        <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
        <Button variant="primary" type="submit" loading={add.isPending}>
          Add passkey
        </Button>
      </Dialog.Footer>
    </form>
  );
}

function PasskeyLine({
  passkey,
  last,
  required,
}: {
  passkey: Passkey;
  last: boolean;
  /** Whether everyone needs one, so that the last one stays. */
  required: boolean;
}) {
  const remove = useAction({
    run: () =>
      ask(client.DELETE("/v1/account/passkeys/{id}", { params: { path: { id: passkey.id } } })),
    done: () => `Removed ${passkey.name}`,
    failed: "The passkey was not removed.",
  });
  return (
    <li className="flex items-center gap-2.5">
      <Fingerprint size={16} aria-hidden className="shrink-0 text-muted" />
      <span className="min-w-0 flex-1">
        <span className="block">{passkey.name}</span>
        <span className="block text-muted text-sm">
          {passkey.last_used_at
            ? `Used ${when(passkey.last_used_at)}`
            : `Added ${when(passkey.created_at)}`}
        </span>
      </span>
      {last && required ? (
        <span className="text-muted text-sm">Your only one, and everyone needs one</span>
      ) : null}
      <Confirm
        trigger={
          last && required
            ? undefined
            : {
                iconOnly: true,
                "aria-label": `Remove ${passkey.name}`,
                loading: remove.isPending,
                children: <X size={16} aria-hidden />,
              }
        }
        title={`Remove ${passkey.name}?`}
        action="Remove"
        onConfirm={() => remove.mutate()}
      >
        {last
          ? "It is your last passkey, so your password alone logs you in again."
          : "It no longer logs you in."}
      </Confirm>
      <Proof before={remove} />
    </li>
  );
}

function Passkeys({ account, required }: { account: Account; required: boolean }) {
  const none = account.passkeys.length === 0;
  if (none && !hasPasskeys())
    return (
      <span className="text-muted">
        {window.isSecureContext ? "This browser has none" : "Browsers have them only over https"}
      </span>
    );
  return (
    <div className="flex flex-col items-start gap-3">
      {none ? null : (
        <ul className="flex w-full flex-col gap-2.5">
          {account.passkeys.map((passkey) => (
            <PasskeyLine
              key={passkey.id}
              passkey={passkey}
              last={account.passkeys.length === 1}
              required={required}
            />
          ))}
        </ul>
      )}
      {hasPasskeys() ? (
        <Ask button="Add a passkey">
          {(close) => <PasskeyForm email={account.email} first={none} onDone={close} />}
        </Ask>
      ) : null}
    </div>
  );
}

function Elsewhere({ browsers }: { browsers: number }) {
  const end = useAction({
    run: () => ask(client.POST("/v1/account/logout-elsewhere")),
    done: ({ sessions }) => `Logged out in ${plural(sessions, "browser", "browsers")}`,
    failed: "You were not logged out.",
  });
  if (browsers === 0) return <span className="text-muted">Only this browser</span>;
  return (
    <span className="flex flex-wrap items-center gap-x-4 gap-y-2">
      {`This browser and ${plural(browsers, "other", "others")}`}
      <Button size="sm" loading={end.isPending} onClick={() => end.mutate()}>
        Log out the others
      </Button>
    </span>
  );
}

const NOTICES = "Email me when mail waits";

function useNotices() {
  const queryClient = useQueryClient();
  return useAction({
    run: (notices: boolean) => ask(client.PATCH("/v1/account", { body: { notices } })),
    done: ({ notices, email }) => (notices ? `Notices go to ${email}` : "You get no more notices"),
    failed: "Your notices did not change.",
    onDone: (account) => queryClient.setQueryData(accountQuery().queryKey, account),
  });
}

function OwnNotices({ account, instance }: { account: Account; instance: Instance }) {
  const save = useNotices();
  if (instance.notice_address === account.email)
    return <span className="text-muted">The notice address is yours</span>;
  const on = save.isPending ? save.variables : account.notices;
  const off = instance.sending === "off";
  return (
    <Checkbox
      label={NOTICES}
      hint={
        off
          ? "The instance does not send mail yet"
          : "At most one per inbox every 10 minutes, without the message itself"
      }
      checked={on}
      disabled={off && !on}
      onChange={(event) => save.mutate(event.currentTarget.checked)}
    />
  );
}

/** What an empty Review offers somebody who decides: a mail once it is not empty. */
export function NoticesOffer() {
  const decides = useRole("approver");
  const account = useQuery({ ...accountQuery(), enabled: decides }).data;
  const instance = useQuery({ ...instanceQuery(), enabled: false }).data;
  const save = useNotices();
  if (
    !decides ||
    !account ||
    account.notices ||
    !instance ||
    instance.sending === "off" ||
    instance.notice_address === account.email
  )
    return null;
  return (
    <Button loading={save.isPending} onClick={() => save.mutate(true)}>
      {NOTICES}
    </Button>
  );
}

/** The person who is logged in: how they log in, where, and what they are told. */
export function AccountCard({ instance }: { instance: Instance }) {
  const account = useQuery(accountQuery()).data;
  const theme = useTheme();
  return (
    <Card flush>
      <KeyValue
        divided
        items={[
          { label: "Email", value: instance.email },
          { label: "Role", value: ROLE[instance.role].label },
          {
            label: "Password",
            value: account ? (
              <Ask button="Change password">
                {(close) => <PasswordForm account={account} onDone={close} />}
              </Ask>
            ) : null,
          },
          {
            label: "Passkeys",
            value: account ? (
              <Passkeys account={account} required={instance.passkeys_required} />
            ) : null,
          },
          {
            label: "Logged in",
            value: account ? <Elsewhere browsers={account.elsewhere} /> : null,
          },
          ...(account && account.role !== "reader"
            ? [
                {
                  label: "Notices",
                  value: <OwnNotices account={account} instance={instance} />,
                },
              ]
            : []),
          {
            label: "Appearance",
            value: (
              <Segmented
                label="Appearance"
                value={theme}
                onValueChange={applyTheme}
                options={[
                  { value: "system", label: "Device" },
                  { value: "light", label: "Light" },
                  { value: "dark", label: "Dark" },
                ]}
              />
            ),
          },
        ]}
      />
    </Card>
  );
}
