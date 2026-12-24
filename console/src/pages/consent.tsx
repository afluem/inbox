import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { type ReactNode, useEffect, useState } from "react";
import { ask, type ConsentAnswer, client, errorText, isSignedOut, needsPasskey } from "../api.ts";
import { ACCESS } from "../format.ts";
import { Alert, Button, FORM, KeyValue, RadioGroup } from "../kit/index.ts";
import { LOGIN, rememberReturn } from "../paths.ts";
import { inboxesQuery, instanceQuery } from "../queries.ts";
import { FormError, InboxScope, Proof, useAction, useTitle } from "../ui.tsx";
import { Frame, PasskeyPage } from "./auth.tsx";
import { LimitChoice, type LimitDraft, limitsOf } from "./limits.tsx";

type Request = Omit<ConsentAnswer, "allow" | "access" | "inboxes" | "limits">;
type AgentAccess = NonNullable<ConsentAnswer["access"]>;

const LEVELS: AgentAccess[] = ["read", "send", "manage"];

/** The request /oauth/authorize checked and passed on in the URL; undefined when it lacks a part. */
export function parseRequest(raw: Record<string, unknown>): Request | undefined {
  const text = (key: string) => (typeof raw[key] === "string" ? raw[key] : "");
  const request = {
    client_id: text("client_id"),
    redirect_uri: text("redirect_uri"),
    code_challenge: text("code_challenge"),
    code_challenge_method: text("code_challenge_method"),
  };
  if (Object.values(request).includes("")) return undefined;
  const optional = ["scope", "resource", "state"].filter((key) => text(key));
  return { ...request, ...Object.fromEntries(optional.map((key) => [key, text(key)])) };
}

/** What /oauth/authorize found wrong. It never sends the browser on to the agent with an error. */
const REFUSALS: Record<string, string> = {
  invalid_client: "This instance does not know the agent. Connect again from the agent.",
  unsupported_response_type: "The agent asked for a kind of access this instance does not give.",
  invalid_request: "The agent sent it without PKCE, which this instance requires.",
  invalid_scope: "The agent asked for a scope this instance does not have.",
  invalid_target: "The agent asked for access to another server.",
};

function Refused({ children, action }: { children: string; action?: ReactNode }) {
  return (
    <Frame title="Connect an agent">
      <Alert tone="fail" title="This request cannot be answered.">
        {children}
      </Alert>
      {action}
    </Frame>
  );
}

/** Goes to Log in and keeps where to come back to. */
function ToLogin({ from }: { from: string }) {
  const navigate = useNavigate();
  useEffect(() => {
    rememberReturn(from);
    void navigate({ to: LOGIN, replace: true });
  }, [from, navigate]);
  return null;
}

/** Lets an agent use the instance, or not, and says how far. */
export function ConsentPage({
  search,
  href,
  onLeave,
}: {
  search: Record<string, unknown>;
  /** This page's own path and query, to come back to after Log in. */
  href: string;
  onLeave: (href: string) => void;
}) {
  const request = parseRequest(search);
  const me = useQuery(instanceQuery());
  const signedOut = isSignedOut(me.error);
  const consent = useQuery({
    queryKey: ["consent", request?.client_id, request?.redirect_uri],
    queryFn: () =>
      ask(
        client.GET("/v1/consent", {
          params: {
            query: {
              client_id: request?.client_id ?? "",
              redirect_uri: request?.redirect_uri ?? "",
            },
          },
        }),
      ),
    enabled: Boolean(request && me.data?.role === "admin"),
  });
  const existing = useQuery({ ...inboxesQuery(), enabled: Boolean(me.data) }).data?.data ?? [];
  const [chosen, setAccess] = useState<AgentAccess>();
  const access = chosen ?? (existing.length > 0 ? "send" : "manage");
  const [inboxes, setInboxes] = useState<string[]>([]);
  const [limits, setLimits] = useState<LimitDraft>();
  const answer = useAction({
    run: (allow: boolean) =>
      ask(
        client.POST("/v1/consent", {
          body: {
            ...(request as Request),
            allow,
            access,
            inboxes,
            ...(allow && access !== "read" && limits ? { limits: limitsOf(limits) } : {}),
          },
        }),
      ),
    onDone: (result) => onLeave(result.redirect_to),
  });
  const leave = useAction({
    run: () => ask(client.POST("/v1/logout")),
    failed: "You were not logged out.",
  });
  const name = consent.data?.name;
  useTitle(name ? `Connect ${name}` : "Connect an agent");

  const refusal = REFUSALS[String(search.error)];
  if (refusal) return <Refused>{refusal}</Refused>;
  if (!request) return <Refused>A part of it is missing. Connect again from the agent.</Refused>;
  if (needsPasskey(me.error)) return <PasskeyPage />;
  if (consent.isError) return <Refused>{errorText(consent.error)}</Refused>;
  if (signedOut) return <ToLogin from={href} />;
  if (me.data && me.data.role !== "admin")
    return (
      <Refused
        action={
          <Button loading={leave.isPending} onClick={() => leave.mutate()}>
            Log in as somebody else
          </Button>
        }
      >
        {`Only an administrator connects an agent, and ${me.data.email} is not one.`}
      </Refused>
    );
  if (!consent.data) return null;
  return (
    <Frame title={`Connect ${name}?`}>
      <KeyValue
        items={[
          { label: "Signed in as", value: me.data?.email },
          { label: "Returns to", value: consent.data.host, mono: true },
        ]}
      />
      <form
        className={FORM}
        onSubmit={(event) => {
          event.preventDefault();
          answer.mutate(true);
        }}
      >
        <FormError title="The answer was not saved." error={answer.error} />
        <RadioGroup
          label="Access"
          value={access}
          onValueChange={setAccess}
          options={LEVELS.map((value) => ({ value, ...ACCESS[value] }))}
        />
        <InboxScope value={inboxes} onValueChange={setInboxes} />
        {access === "read" ? null : <LimitChoice value={limits} onValueChange={setLimits} />}
        <Button
          variant="primary"
          type="submit"
          loading={answer.isPending && answer.variables === true}
        >
          Connect
        </Button>
        <Button
          loading={answer.isPending && answer.variables === false}
          onClick={() => answer.mutate(false)}
        >
          Refuse
        </Button>
      </form>
      <Proof before={answer} />
    </Frame>
  );
}
