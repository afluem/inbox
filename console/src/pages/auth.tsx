import { Alert, Button, CopyValue, Field, Input } from "@afluem/react";
import { type FormEvent, type ReactNode, useState } from "react";
import { ask, client } from "../api.ts";
import { FormError, useAction, useTitle } from "../ui.tsx";

export function Frame({ title, children }: { title: string; children: ReactNode }) {
  return (
    <main className="grid min-h-dvh place-items-center bg-surface px-4 py-12">
      <div className="flex w-full max-w-[400px] flex-col gap-6">
        <div className="flex flex-col gap-4">
          <span className="text-title font-extrabold text-ink">Inbox</span>
          <h1 className="text-page-title text-ink">{title}</h1>
        </div>
        {children}
      </div>
    </main>
  );
}

/** Creates the first account, with the code the instance printed when it started. */
export function SetupPage({ code: known, onDone }: { code: string; onDone: () => void }) {
  const [code, setCode] = useState(known);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const setup = useAction({
    run: () => ask(client.POST("/v1/setup", { body: { code: code.trim(), email, password } })),
    onDone,
  });
  useTitle("Create your account");
  const submit = (event: FormEvent) => {
    event.preventDefault();
    setup.mutate();
  };
  return (
    <Frame title="Create your account">
      <form className="af-form" onSubmit={submit}>
        <FormError title="The account was not created." error={setup.error} />
        {known ? null : (
          <Field label="Setup code" help="In the log of the instance, after it starts">
            <Input
              required
              mono
              autoComplete="off"
              value={code}
              onChange={(e) => setCode(e.currentTarget.value)}
            />
          </Field>
        )}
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
      <form className="af-form" onSubmit={submit}>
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
            Forgot the password
          </Button>
        )}
      </form>
    </Frame>
  );
}
