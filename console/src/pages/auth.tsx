import { useQuery } from "@tanstack/react-query";
import { Fingerprint } from "lucide-react";
import { type FormEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { ApiError, ask, client, errorText, fieldError, type PasskeyProof } from "../api.ts";
import { ROLE } from "../format.ts";
import { A, Alert, Button, CopyValue, Field, FORM, Input, KeyValue } from "../kit/index.ts";
import { askPasskey, hasPasskeys, thisBrowser } from "../passkey.ts";
import { LOGIN } from "../paths.ts";
import { accountQuery, passkeyLoginQuery } from "../queries.ts";
import { Mark } from "../shell.tsx";
import { FormError, useAction, useTitle } from "../ui.tsx";
import { addPasskey } from "./account.tsx";

export function Frame({ title, children }: { title: string; children: ReactNode }) {
  return (
    <main className="scroll-quiet flex h-dvh items-start justify-center overflow-y-auto px-4 pt-[max(48px,14dvh)]">
      <div className="flex w-full max-w-[380px] flex-col gap-7 pb-12">
        <div className="flex flex-col gap-6">
          <Mark size={32} />
          <h1 className="font-medium text-2xl [overflow-wrap:anywhere]">{title}</h1>
        </div>
        {children}
      </div>
    </main>
  );
}

/** Creates the first account, with the code the instance printed when it started. */
export function SetupPage({ code: known, onDone }: { code: string; onDone: () => void }) {
  const [code, setCode] = useState(known);
  const [asks, setAsks] = useState(!known);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const setup = useAction({
    run: () => ask(client.POST("/v1/setup", { body: { code: code.trim(), email, password } })),
    onDone,
  });
  if (!asks && setup.error instanceof ApiError && setup.error.code === "wrong_code") setAsks(true);
  useTitle("Create your account");
  const submit = (event: FormEvent) => {
    event.preventDefault();
    setup.mutate();
  };
  return (
    <Frame title="Create your account">
      <form className={FORM} onSubmit={submit}>
        <FormError title="The account was not created." error={setup.error} />
        {asks ? (
          <Field label="Setup code" help="In the log of the instance, after it starts">
            <Input
              required
              mono
              autoComplete="off"
              value={code}
              onChange={(e) => setCode(e.currentTarget.value)}
            />
          </Field>
        ) : null}
        <Field label="Email">
          <Input
            required
            type="email"
            autoComplete="username"
            value={email}
            onChange={(e) => setEmail(e.currentTarget.value)}
          />
        </Field>
        <Field label="Password" help="At least 12 characters">
          <Input
            required
            type="password"
            minLength={12}
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.currentTarget.value)}
          />
        </Field>
        <Button variant="primary" type="submit" loading={setup.isPending}>
          Create account
        </Button>
      </form>
    </Frame>
  );
}

/** Where an invitation or a password link goes: a person chooses a password and is logged in. */
export function LinkPage({
  kind,
  token,
  onDone,
}: {
  /** What the address says the link is for; the instance has the last word. */
  kind: "invitation" | "password";
  token: string;
  onDone: () => void;
}) {
  const [password, setPassword] = useState("");
  const link = useQuery({
    queryKey: ["link", token],
    queryFn: () => ask(client.POST("/v1/links/open", { body: { token } })),
    staleTime: Number.POSITIVE_INFINITY,
  });
  const use = useAction({
    run: () => ask(client.POST("/v1/links/use", { body: { token, password } })),
    onDone,
  });
  const joins = (link.data?.kind ?? kind) === "invitation";
  useTitle(joins ? "Join" : "Choose a new password");
  const ended =
    use.error instanceof ApiError && use.error.code === "link_ended" ? use.error : link.error;
  if (ended)
    return (
      <Frame title={joins ? "Join" : "Choose a new password"}>
        <Alert tone="fail" title={errorText(ended)} />
        <Button render={<A href={LOGIN} />}>Log in</Button>
      </Frame>
    );
  if (!link.data) return null;
  const { email, role, hostname, created_by } = link.data;
  return (
    <Frame title={joins ? `Join ${hostname}` : "Choose a new password"}>
      {joins ? (
        <KeyValue
          items={[
            { label: "Invited by", value: created_by },
            {
              label: "Role",
              value: (
                <>
                  {ROLE[role].label}
                  <span className="block text-muted text-sm">{ROLE[role].hint}</span>
                </>
              ),
            },
          ]}
        />
      ) : (
        <p className="text-muted">
          You are logged out in every other browser, and your passkeys are removed.
        </p>
      )}
      <form
        className={FORM}
        onSubmit={(event) => {
          event.preventDefault();
          use.mutate();
        }}
      >
        <FormError title="The password was not saved." error={use.error} />
        <Field label="Email">
          <Input readOnly type="email" autoComplete="username" value={email} />
        </Field>
        <Field label="Password" help="At least 12 characters">
          <Input
            required
            autoFocus
            type="password"
            minLength={12}
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.currentTarget.value)}
          />
        </Field>
        <Button variant="primary" type="submit" loading={use.isPending}>
          {joins ? "Join" : "Save password"}
        </Button>
      </form>
    </Frame>
  );
}

/** All that somebody without a passkey sees while the instance asks everyone for one. Who logged in a while ago gives the password again. */
export function PasskeyPage() {
  const account = useQuery(accountQuery()).data;
  const [password, setPassword] = useState("");
  const [asks, setAsks] = useState(false);
  const add = useAction({
    run: () => addPasskey(account?.email ?? "", thisBrowser(), password),
    done: (passkey) => `Added ${passkey.name}`,
  });
  const leave = useAction({
    run: () => ask(client.POST("/v1/logout")),
    failed: "You were not logged out.",
  });
  if (!asks && add.error instanceof ApiError && add.error.code === "proof_required") setAsks(true);
  useTitle("Add a passkey");
  return (
    <Frame title="Add a passkey">
      <p className="text-muted">
        Everyone needs one here. After this, your password alone does not log you in.
      </p>
      <form
        className={FORM}
        onSubmit={(event) => {
          event.preventDefault();
          add.mutate();
        }}
      >
        <FormError title="The passkey was not added." error={add.error} fields={["password"]} />
        <Field label="Email">
          <Input readOnly type="email" autoComplete="username" value={account?.email ?? ""} />
        </Field>
        {asks ? (
          <Field label="Password" error={fieldError(add.error, "password")}>
            <Input
              required
              autoFocus
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.currentTarget.value)}
            />
          </Field>
        ) : null}
        {hasPasskeys() ? (
          <Button variant="primary" type="submit" disabled={!account} loading={add.isPending}>
            <Fingerprint size={16} aria-hidden />
            Add passkey
          </Button>
        ) : (
          <Alert
            tone="warn"
            title={
              window.isSecureContext
                ? "This browser has no passkeys. Log in with another one."
                : "Browsers have passkeys only over https."
            }
          />
        )}
        <Button variant="ghost" loading={leave.isPending} onClick={() => leave.mutate()}>
          Log out
        </Button>
      </form>
    </Frame>
  );
}

export function LoginPage({ onDone }: { onDone: () => void }) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [lost, setLost] = useState(false);
  const [asking, setAsking] = useState(false);
  const { data: challenge, refetch } = useQuery({
    ...passkeyLoginQuery(),
    ...(asking ? { refetchInterval: false } : {}),
  });
  const offer = useRef<AbortController>(undefined);
  /** Whether a challenge was answered well. Any other end needs a new one. */
  const enter = async (proof: PasskeyProof | undefined) => {
    let entered = false;
    try {
      if (proof) {
        await ask(client.POST("/v1/login/passkey", { body: proof }));
        entered = true;
      }
    } finally {
      if (!entered) void refetch();
    }
    return entered;
  };
  const withPasskey = async () => {
    offer.current?.abort();
    setAsking(true);
    try {
      return await enter(challenge && (await askPasskey(challenge)));
    } finally {
      setAsking(false);
    }
  };
  const passkey = useAction({
    run: (found: PasskeyProof | undefined) => (found ? enter(found) : withPasskey()),
    onDone: (entered) => {
      if (entered) onDone();
    },
  });
  const login = useAction({
    run: async () => {
      try {
        await ask(client.POST("/v1/login", { body: { email, password } }));
      } catch (error) {
        const needs = error instanceof ApiError && error.code === "passkey_required";
        if (!needs || !hasPasskeys() || !(await withPasskey())) throw error;
      }
    },
    onDone,
  });
  const { mutate } = passkey;
  const { reset } = login;
  useEffect(() => {
    if (!challenge?.available) return;
    const stop = new AbortController();
    offer.current = stop;
    void askPasskey(challenge, stop.signal).then((proof) => {
      if (!proof) return;
      reset();
      mutate(proof);
    });
    return () => stop.abort();
  }, [challenge, mutate, reset]);
  useTitle("Log in");
  const submit = (event: FormEvent) => {
    event.preventDefault();
    passkey.reset();
    login.mutate();
  };
  return (
    <Frame title="Log in">
      <form className={FORM} onSubmit={submit}>
        <FormError title="You were not logged in." error={login.error ?? passkey.error} />
        <Field label="Email">
          <Input
            required
            type="email"
            autoComplete="username webauthn"
            value={email}
            onChange={(e) => setEmail(e.currentTarget.value)}
          />
        </Field>
        <Field label="Password">
          <Input
            required
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.currentTarget.value)}
          />
        </Field>
        <Button variant="primary" type="submit" loading={login.isPending}>
          Log in
        </Button>
        {challenge?.available ? (
          <Button
            loading={passkey.isPending}
            onClick={() => {
              reset();
              mutate(undefined);
            }}
          >
            <Fingerprint size={16} aria-hidden />
            Log in with a passkey
          </Button>
        ) : null}
        {lost ? (
          <Alert title="Ask an administrator for a password link, or set a new one on the server.">
            <CopyValue mono>{`inbox reset-password ${email || "EMAIL"}`}</CopyValue>
          </Alert>
        ) : (
          <Button variant="ghost" onClick={() => setLost(true)}>
            {challenge?.available ? "Lost your password or passkey?" : "Forgot password?"}
          </Button>
        )}
      </form>
    </Frame>
  );
}
