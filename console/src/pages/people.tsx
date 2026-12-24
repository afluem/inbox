import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Ellipsis, Fingerprint, Plus } from "lucide-react";
import { useRef, useState } from "react";
import {
  ask,
  type CreatedInvitation,
  client,
  fieldError,
  type Invitation,
  type Person,
  type Role,
} from "../api.ts";
import { plural, ROLE, stamp, when } from "../format.ts";
import {
  Alert,
  Avatar,
  Button,
  Card,
  Checkbox,
  type Column,
  DataTable,
  Dialog,
  Field,
  Input,
  Menu,
  PageHeader,
  RadioGroup,
  SecretDialog,
  Section,
  Status,
  Timestamp,
} from "../kit/index.ts";
import { instanceQuery, invitationsQuery, peopleQuery } from "../queries.ts";
import {
  Confirm,
  FormError,
  InboxScope,
  LoadFailed,
  Proof,
  Scope,
  useAction,
  useScopeText,
  useTitle,
} from "../ui.tsx";

const LEVELS: Role[] = ["reader", "approver", "admin"];

interface Access {
  role: Role;
  inboxes: string[];
}

/** What a person may do, and in which inboxes unless they do everything. */
function AccessChoice({
  value,
  onValueChange,
}: {
  value: Access;
  onValueChange: (value: Access) => void;
}) {
  return (
    <>
      <RadioGroup
        label="Role"
        value={value.role}
        onValueChange={(role) =>
          onValueChange({ role, inboxes: role === "admin" ? [] : value.inboxes })
        }
        options={LEVELS.map((role) => ({ value: role, ...ROLE[role] }))}
      />
      {value.role === "admin" ? null : (
        <InboxScope
          value={value.inboxes}
          onValueChange={(inboxes) => onValueChange({ ...value, inboxes })}
        />
      )}
    </>
  );
}

const invite = (body: { email: string } & Access) => ask(client.POST("/v1/invitations", { body }));

/** The link of a new invitation, and whether it also left by mail. */
function InvitationLink({
  created,
  onClose,
}: {
  created?: CreatedInvitation;
  onClose: () => void;
}) {
  return (
    <SecretDialog
      open={created !== undefined}
      onClose={onClose}
      title={`Invited ${created?.email ?? ""}`}
      secret={created?.link ?? ""}
      noun="link"
      spare={created?.mailed}
    >
      {created?.problem ? (
        <Alert tone="warn" title="The invitation was not mailed. Send them the link yourself.">
          {created.problem}
        </Alert>
      ) : null}
      {created ? (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-muted text-sm">
          {created.mailed ? <Status status="ok">{`Mailed to ${created.email}`}</Status> : null}
          <span>{`Works once, until ${stamp(created.expires_at)}`}</span>
        </div>
      ) : null}
    </SecretDialog>
  );
}

const NOBODY = { email: "", role: "approver" as Role, inboxes: [] as string[] };

function Invite() {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(NOBODY);
  const [created, setCreated] = useState<CreatedInvitation>();
  const first = useRef<HTMLInputElement>(null);
  const create = useAction({
    run: () => invite({ ...draft, email: draft.email.trim() }),
    onDone: (invitation) => {
      setOpen(false);
      setDraft(NOBODY);
      setCreated(invitation);
    },
  });
  return (
    <>
      <Dialog.Root
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) create.reset();
        }}
      >
        <Dialog.Trigger render={<Button variant="primary" />}>
          <Plus size={16} aria-hidden />
          Invite
        </Dialog.Trigger>
        <Dialog.Popup initialFocus={first}>
          <form
            onSubmit={(event) => {
              event.preventDefault();
              create.mutate();
            }}
          >
            <Dialog.Header>
              <Dialog.Title>Invite someone</Dialog.Title>
            </Dialog.Header>
            <Dialog.Body>
              <FormError title="Nobody was invited." error={create.error} fields={["email"]} />
              <Field label="Email" error={fieldError(create.error, "email")}>
                <Input
                  ref={first}
                  required
                  type="email"
                  autoComplete="off"
                  value={draft.email}
                  onChange={(e) => setDraft({ ...draft, email: e.currentTarget.value })}
                />
              </Field>
              <AccessChoice
                value={draft}
                onValueChange={(next) => setDraft({ ...draft, ...next })}
              />
            </Dialog.Body>
            <Dialog.Footer>
              <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
              <Button variant="primary" type="submit" loading={create.isPending}>
                Invite
              </Button>
            </Dialog.Footer>
          </form>
          <Proof before={create} />
        </Dialog.Popup>
      </Dialog.Root>
      <InvitationLink created={created} onClose={() => setCreated(undefined)} />
    </>
  );
}

/** Its state starts from the person as they are when the dialog opens. */
function AccessForm({ person, onDone }: { person: Person; onDone: () => void }) {
  const [draft, setDraft] = useState<Access>(person);
  const save = useAction({
    run: () =>
      ask(
        client.PATCH("/v1/people/{id}", {
          params: { path: { id: person.id } },
          body: { role: draft.role, inboxes: draft.inboxes },
        }),
      ),
    done: (p) => `Changed the access of ${p.email}`,
    onDone,
  });
  return (
    <>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          save.mutate();
        }}
      >
        <Dialog.Header>
          <Dialog.Title>{`Access of ${person.email}`}</Dialog.Title>
        </Dialog.Header>
        <Dialog.Body>
          <FormError title="The access did not change." error={save.error} />
          <AccessChoice value={draft} onValueChange={setDraft} />
          {person.you && draft.role !== "admin" ? (
            <Alert
              tone="warn"
              title="You stop being an administrator. Only another one can undo it."
            />
          ) : null}
        </Dialog.Body>
        <Dialog.Footer>
          <Dialog.Close render={<Button />}>Cancel</Dialog.Close>
          <Button variant="primary" type="submit" loading={save.isPending}>
            Save access
          </Button>
        </Dialog.Footer>
      </form>
      <Proof before={save} />
    </>
  );
}

function PersonMenu({ person, only }: { person: Person; only: boolean }) {
  const [asked, setAsked] = useState<"access" | "remove">();
  const params = { path: { id: person.id } };
  const link = useAction({
    run: () => ask(client.POST("/v1/people/{id}/password-link", { params })),
    failed: "The link was not made.",
  });
  const remove = useAction({
    run: () => ask(client.DELETE("/v1/people/{id}", { params })),
    done: () => `Removed ${person.email}`,
    failed: "The person was not removed.",
  });
  const toggle = (what: "access" | "remove") => (open: boolean) =>
    setAsked(open ? what : undefined);
  return (
    <>
      <Menu.Root>
        <Menu.Trigger
          render={
            <Button
              size="sm"
              variant="ghost"
              iconOnly
              aria-label={`Actions for ${person.email}`}
              loading={link.isPending || remove.isPending}
            />
          }
        >
          <Ellipsis size={16} aria-hidden />
        </Menu.Trigger>
        <Menu.Popup align="end">
          {only ? <Menu.Label>The only administrator</Menu.Label> : null}
          <Menu.Item disabled={only} onClick={() => setAsked("access")}>
            Change access
          </Menu.Item>
          {person.you ? null : (
            <Menu.Item onClick={() => link.mutate()}>New password link</Menu.Item>
          )}
          <Menu.Separator />
          <Menu.Item variant="danger" disabled={only} onClick={() => setAsked("remove")}>
            Remove
          </Menu.Item>
        </Menu.Popup>
      </Menu.Root>
      <Dialog.Root open={asked === "access"} onOpenChange={toggle("access")}>
        <Dialog.Popup>
          <AccessForm person={person} onDone={() => setAsked(undefined)} />
        </Dialog.Popup>
      </Dialog.Root>
      <Confirm
        open={asked === "remove"}
        onOpenChange={toggle("remove")}
        title={person.you ? "Remove yourself?" : `Remove ${person.email}?`}
        action="Remove"
        onConfirm={() => remove.mutate()}
      >
        {`${person.you ? "You are" : "They are"} logged out at once.${person.role === "admin" ? " API keys they created and agents they connected keep working." : ""}`}
      </Confirm>
      <Proof before={link} />
      <SecretDialog
        open={link.data !== undefined}
        onClose={link.reset}
        title={`Password link for ${person.email}`}
        secret={link.data?.link ?? ""}
        noun="link"
      >
        {link.data ? (
          <p className="text-muted text-sm">
            {`Send it to them. It works once, until ${stamp(link.data.expires_at)}. They log in as before until they choose a password${person.passkeys > 0 ? ", which also removes their passkeys" : ""}.`}
          </p>
        ) : null}
      </SecretDialog>
    </>
  );
}

function InvitationMenu({ invitation }: { invitation: Invitation }) {
  const [asking, setAsking] = useState(false);
  const renew = useAction({
    run: () =>
      invite({ email: invitation.email, role: invitation.role, inboxes: invitation.inboxes }),
    failed: "The link was not made.",
  });
  const withdraw = useAction({
    run: () =>
      ask(client.DELETE("/v1/invitations/{id}", { params: { path: { id: invitation.id } } })),
    done: () => `Withdrew the invitation of ${invitation.email}`,
    failed: "The invitation was not withdrawn.",
  });
  return (
    <>
      <Menu.Root>
        <Menu.Trigger
          render={
            <Button
              size="sm"
              variant="ghost"
              iconOnly
              aria-label={`Actions for ${invitation.email}`}
              loading={renew.isPending || withdraw.isPending}
            />
          }
        >
          <Ellipsis size={16} aria-hidden />
        </Menu.Trigger>
        <Menu.Popup align="end">
          <Menu.Item onClick={() => renew.mutate()}>Invite again</Menu.Item>
          <Menu.Separator />
          <Menu.Item variant="danger" onClick={() => setAsking(true)}>
            Withdraw
          </Menu.Item>
        </Menu.Popup>
      </Menu.Root>
      <Confirm
        open={asking}
        onOpenChange={setAsking}
        title={`Withdraw the invitation of ${invitation.email}?`}
        action="Withdraw"
        onConfirm={() => withdraw.mutate()}
      >
        The link stops working.
      </Confirm>
      <Proof before={renew} />
      <InvitationLink created={renew.data} onClose={renew.reset} />
    </>
  );
}

/** Whether everyone needs a passkey. The rule holds at once, so it says whom it stops. */
function PasskeyRule({ people, required }: { people: Person[]; required: boolean }) {
  const queryClient = useQueryClient();
  const save = useAction({
    run: (passkeys_required: boolean) =>
      ask(client.PATCH("/v1/instance", { body: { passkeys_required } })),
    done: (saved) =>
      saved.passkeys_required ? "Everyone needs a passkey" : "Passkeys are optional",
    failed: "The rule did not change.",
    onDone: (saved) => queryClient.setQueryData(instanceQuery().queryKey, saved),
  });
  const without = people.filter((p) => p.passkeys === 0);
  const own = without.some((p) => p.you);
  const stopped = `${plural(without.length, "person has", "people have")} none, and ${without.length === 1 ? "adds" : "add"} one before anything else.`;
  return (
    <>
      <Checkbox
        label="Everyone needs a passkey"
        hint={
          own && !required
            ? "Add one to your own account first, in Settings."
            : without.length
              ? stopped
              : "Everyone has one. Who joins later adds one first."
        }
        checked={save.isPending ? save.variables : required}
        disabled={own && !required}
        onChange={(event) => save.mutate(event.currentTarget.checked)}
      />
      <Proof before={save} />
    </>
  );
}

/** What a role reaches, as the second line of a row. */
const Reach = ({ role, inboxes }: Access) =>
  role === "admin" ? "Every inbox" : <Scope ids={inboxes} />;

export function PeoplePage() {
  const people = useQuery(peopleQuery());
  const invitations = useQuery(invitationsQuery()).data?.data ?? [];
  const required =
    useQuery({ ...instanceQuery(), enabled: false }).data?.passkeys_required ?? false;
  const scope = useScopeText();
  useTitle("People");
  const brief = ({ role, inboxes }: Access) =>
    `${ROLE[role].label} · ${inboxes.length ? scope(inboxes) : "Every inbox"}`;
  const admins = (people.data?.data ?? []).filter((p) => p.role === "admin").length;
  const access = {
    id: "role",
    header: "Role",
    width: 232,
    wide: true,
    cell: (p: Access) => ROLE[p.role].label,
    detail: (p: Access) => <Reach {...p} />,
  };
  const columns: Column<Person>[] = [
    {
      id: "person",
      header: "Person",
      cell: (p) => (
        <span className="flex min-w-0 items-center gap-2.5">
          <span className="max-sm:hidden">
            <Avatar name={p.email} small />
          </span>
          <span className="truncate">{p.email}</span>
          {p.you ? <span className="shrink-0 font-normal text-faint">You</span> : null}
          {p.passkeys > 0 ? (
            <Fingerprint
              size={14}
              role="img"
              aria-label="Logs in with a passkey"
              className="shrink-0 text-faint"
            />
          ) : required ? (
            <span className="shrink-0 font-normal text-muted text-sm @max-[599px]:hidden">
              No passkey yet
            </span>
          ) : null}
        </span>
      ),
      brief: (p) => (required && !p.passkeys ? `No passkey yet · ${brief(p)}` : brief(p)),
    },
    access,
    {
      id: "seen",
      header: "Last here",
      width: 96,
      wide: true,
      align: "end",
      cell: (p) =>
        p.last_seen_at ? (
          <Timestamp value={p.last_seen_at}>{when(p.last_seen_at)}</Timestamp>
        ) : (
          <span className="text-faint">Never</span>
        ),
    },
    {
      id: "actions",
      header: "",
      width: 56,
      align: "end",
      control: true,
      cell: (p) => <PersonMenu person={p} only={p.role === "admin" && admins === 1} />,
    },
  ];
  const ended = (i: Invitation) => Date.parse(i.expires_at) <= Date.now();
  const invited: Column<Invitation>[] = [
    {
      id: "person",
      header: "Person",
      cell: (i) => i.email,
      brief: (i) => `${ended(i) ? "Link ended" : `Until ${when(i.expires_at)}`} · ${brief(i)}`,
    },
    access,
    {
      id: "ends",
      header: "Link ends",
      width: 96,
      wide: true,
      align: "end",
      cell: (i) =>
        ended(i) ? (
          <span className="text-faint">Ended</span>
        ) : (
          <Timestamp value={i.expires_at}>{when(i.expires_at)}</Timestamp>
        ),
    },
    {
      id: "actions",
      header: "",
      width: 56,
      align: "end",
      control: true,
      cell: (i) => <InvitationMenu invitation={i} />,
    },
  ];
  return (
    <>
      <PageHeader title="People" count={people.data?.data.length} actions={<Invite />} />
      {people.isError && !people.data ? (
        <LoadFailed what="The people" error={people.error} />
      ) : (
        <DataTable
          label="People"
          columns={columns}
          rows={people.data?.data ?? []}
          rowKey={(p) => p.id}
          loading={people.isPending}
          empty={null}
        />
      )}
      {invitations.length > 0 ? (
        <Section title="Invited">
          <DataTable
            label="Invited"
            columns={invited}
            rows={invitations}
            rowKey={(i) => i.email}
            empty={null}
          />
        </Section>
      ) : null}
      {people.data ? (
        <Section title="Log in">
          <Card>
            <PasskeyRule people={people.data.data} required={required} />
          </Card>
        </Section>
      ) : null}
    </>
  );
}
