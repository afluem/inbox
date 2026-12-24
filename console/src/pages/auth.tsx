import { type FormEvent, type ReactNode, useState } from "react";
import { ApiError, ask, client } from "../api.ts";
import { Alert, Button, CopyValue, Field, FORM, Input } from "../kit/index.ts";
import { Mark } from "../shell.tsx";
import { FormError, useAction, useTitle } from "../ui.tsx";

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

export function LoginPage({ onDone }: { onDone: () => void }) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [lost, setLost] = useState(false);
  const login = useAction({
    run: () => ask(client.POST("/v1/login", { body: { email, password } })),
    onDone,
  });
  useTitle("Log in");
  const submit = (event: FormEvent) => {
    event.preventDefault();
    login.mutate();
  };
  return (
    <Frame title="Log in">
      <form className={FORM} onSubmit={submit}>
        <FormError title="You were not logged in." error={login.error} />
        <Field label="Email">
          <Input
            required
            type="email"
            autoComplete="username"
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
        {lost ? (
          <Alert title="Set a new password on the server.">
            <CopyValue mono>{`inbox reset-password ${email || "EMAIL"}`}</CopyValue>
          </Alert>
        ) : (
          <Button variant="ghost" onClick={() => setLost(true)}>
            Forgot password?
          </Button>
        )}
      </form>
    </Frame>
  );
}
