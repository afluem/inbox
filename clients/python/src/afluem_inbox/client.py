"""Uses the REST API of an inbox instance with an API key."""

import base64
import http.client
import json
import os
import time
import urllib.error
import urllib.request
import uuid
from collections.abc import Iterator, Mapping, Sequence
from datetime import datetime
from typing import Any
from urllib.parse import quote, urlencode

from .types import (
    CodeWaited,
    CreatedWebhook,
    HistoryEvent,
    Inbox,
    Me,
    Message,
    NewAttachment,
    Summary,
    Thread,
    Waited,
    Webhook,
    WholeThread,
)

PATIENCE = 30
PASSING = {429, 502, 503, 504}


class InboxError(Exception):
    """What the instance refused, and what to do about it.

    status is the HTTP status, and code a stable name for a program to act on, such as not_found. errors
    names the fields that are wrong. retry_after has the seconds to wait before another try, when waiting helps.
    """

    def __init__(self, status: int, problem: Mapping[str, Any], retry_after: int | None = None) -> None:
        super().__init__(problem.get("detail") or f"the instance answered {status}")
        self.status = status
        self.code: str = problem.get("code", "unknown")
        self.errors: list[dict[str, Any]] = problem.get("errors") or []
        self.retry_after = retry_after


class Client:
    """Uses the REST API of an inbox instance with an API key.

    url is the address of the instance, such as https://inbox.example.com, and key an API key from the
    console. Without them, INBOX_URL and INBOX_API_KEY. A request that fails in a way that may pass is tried
    again up to retries times. A client may be used from more than one thread.
    """

    def __init__(self, url: str | None = None, key: str | None = None, *, retries: int = 2) -> None:
        self._url = (url or os.environ.get("INBOX_URL", "")).rstrip("/")
        self._key = key or os.environ.get("INBOX_API_KEY", "")
        self._retries = retries
        if not self._url.startswith(("https://", "http://")):
            raise ValueError("pass url, the address of the instance with https://, or set INBOX_URL")
        if not self._key:
            raise ValueError("pass key, an API key from the console, or set INBOX_API_KEY")
        self._opener = urllib.request.build_opener(_NoRedirect)

    def me(self) -> Me:
        """What the key may do, its limits and what is left of them today."""
        return self._json("GET", "/v1/me")

    def inboxes(self, *, q: str | None = None) -> Iterator[Inbox]:
        """The inboxes the key sees, by address."""
        return self._pages("/v1/inboxes", {"q": q})

    def inbox(self, address: str) -> Inbox:
        return self._json("GET", f"/v1/inboxes/{_part(address)}")

    def create_inbox(self, address: str | None = None, *, name: str | None = None) -> Inbox:
        """Creates an inbox, with a random address when none is given. Needs manage access."""
        return self._json("POST", "/v1/inboxes", body=_given(address=address, name=name))

    def delete_inbox(self, address: str) -> None:
        """Deletes an inbox and all its mail for good. Needs manage access."""
        self._ask("DELETE", f"/v1/inboxes/{_part(address)}")

    def wait(
        self,
        inbox: str,
        *,
        from_: str | None = None,
        to: str | None = None,
        subject: str | None = None,
        after: str | None = None,
        since: datetime | None = None,
        timeout: int = 60,
    ) -> Waited:
        """Waits for one message, up to timeout seconds, at most 300.

        from_, to and subject are each a part of the value. The answer has timed_out, the message when one
        came, and a cursor for the after of the next wait. Without after and since, a message of the last five
        minutes counts too.
        """
        query = {"from": from_, "to": to, "subject": subject, "after": after, "since": _moment(since)}
        return self._wait(inbox, query, timeout)

    def wait_for_code(self, inbox: str, from_: str, *, after: str | None = None, timeout: int = 60) -> CodeWaited:
        """Waits for the one-time code or the link that a service sends, up to timeout seconds, at most 300.

        from_ is the domain of the service. The answer has only what a verified sender of that domain sent, and
        no word around it. With timed_out, detail says what came instead.
        """
        body = _given(**{"from": from_}, after=after, timeout=timeout)
        path = f"/v1/inboxes/{_part(inbox)}/wait-for-code"
        return self._json("POST", path, body=body, held=timeout, repeatable=True)

    def watch(
        self,
        inbox: str,
        *,
        from_: str | None = None,
        to: str | None = None,
        subject: str | None = None,
        after: str | None = None,
        since: datetime | None = None,
    ) -> Iterator[Message]:
        """Goes through the messages that arrive, one after the other, and misses none.

        Once it has reached the instance, it goes on while the instance is away. To go on after a restart of your
        program, pass the id of the last message as after.
        """
        query = {"from": from_, "to": to, "subject": subject, "after": after, "since": _moment(since)}
        came = False
        while True:
            answer = self._wait(inbox, query, 60, patient=came)
            came = True
            query |= {"after": answer["cursor"], "since": None}
            if "message" in answer:
                yield answer["message"]

    def messages(
        self, *, inbox: str | None = None, status: str | None = None, q: str | None = None, thread: str | None = None
    ) -> Iterator[Summary]:
        """Lists messages, newest first, without their text."""
        return self._pages("/v1/messages", {"inbox": inbox, "status": status, "q": q, "thread": thread})

    def message(self, id: str, *, wait: int = 0) -> Message:
        """Reads a message. With wait, answers once it waits for nobody, or after that many seconds."""
        return self._json("GET", f"/v1/messages/{_part(id)}", query={"wait": wait or None}, held=wait)

    def history(self, id: str) -> list[HistoryEvent]:
        """Lists what happened to a message and why, oldest first."""
        return self._json("GET", f"/v1/messages/{_part(id)}/history")["data"]

    def attachment(self, id: str, index: int) -> bytes:
        """Downloads a file of a message, by its index in attachments."""
        return self._ask("GET", f"/v1/messages/{_part(id)}/attachments/{index}")

    def delete_message(self, id: str) -> None:
        """Deletes a message for good. Needs manage access."""
        self._ask("DELETE", f"/v1/messages/{_part(id)}")

    def threads(self, *, inbox: str | None = None, status: str | None = None, q: str | None = None) -> Iterator[Thread]:
        """Lists conversations, the one with the newest message first."""
        return self._pages("/v1/threads", {"inbox": inbox, "status": status, "q": q})

    def thread(self, id: str, *, cursor: str | None = None) -> WholeThread:
        """Reads the last 50 messages of a conversation, oldest first. next_cursor leads to the ones before."""
        return self._json("GET", f"/v1/threads/{_part(id)}", query={"cursor": cursor})

    def send(
        self,
        text: str | None = None,
        *,
        inbox: str | None = None,
        from_: str | None = None,
        to: Sequence[str] | None = None,
        subject: str | None = None,
        html: str | None = None,
        markdown: str | None = None,
        cc: Sequence[str] | None = None,
        bcc: Sequence[str] | None = None,
        in_reply_to: str | None = None,
        reply_all: bool | None = None,
        attachments: Sequence[NewAttachment] | None = None,
        idempotency_key: str | None = None,
    ) -> Message:
        """Sends a message from an inbox, or answers one with in_reply_to.

        from_ is another name of inbox, the one the API has: the address of the inbox that sends.

        markdown stands in the place of text and html, which the instance then writes from it.

        The status of the answer says whether it went out or waits for a person, at url. A try after a lost
        answer sends nothing twice; to cover a restart of your program too, pass an idempotency_key of your own.
        """
        body = _given(
            **{"from": inbox if inbox is not None else from_},
            to=to,
            subject=subject,
            text=text,
            html=html,
            markdown=markdown,
            cc=cc,
            bcc=bcc,
            in_reply_to=in_reply_to,
            reply_all=reply_all,
            attachments=attachments,
        )
        headers = {"Idempotency-Key": idempotency_key or str(uuid.uuid4())}
        return self._json("POST", "/v1/messages", body=body, headers=headers, repeatable=True, held=60)

    def webhooks(self) -> list[Webhook]:
        return self._json("GET", "/v1/webhooks")["data"]

    def create_webhook(
        self, url: str, *, events: Sequence[str] | None = None, inboxes: Sequence[str] | None = None
    ) -> CreatedWebhook:
        """Creates a webhook. Its secret is shown this once. Needs manage access to every inbox."""
        return self._json("POST", "/v1/webhooks", body=_given(url=url, events=events, inboxes=inboxes))

    def update_webhook(
        self,
        id: str,
        *,
        url: str | None = None,
        events: Sequence[str] | None = None,
        inboxes: Sequence[str] | None = None,
        enabled: bool | None = None,
    ) -> Webhook:
        """Changes what is given."""
        body = _given(url=url, events=events, inboxes=inboxes, enabled=enabled)
        return self._json("PATCH", f"/v1/webhooks/{_part(id)}", body=body, repeatable=True)

    def test_webhook(self, id: str) -> None:
        """Sends a test event, webhook.test, and what still waits for the webhook."""
        self._ask("POST", f"/v1/webhooks/{_part(id)}/test")

    def delete_webhook(self, id: str) -> None:
        self._ask("DELETE", f"/v1/webhooks/{_part(id)}")

    def _wait(self, inbox: str, query: dict[str, Any], timeout: int, *, patient: bool = False) -> Waited:
        path = f"/v1/inboxes/{_part(inbox)}/wait"
        return self._json("GET", path, query=query | {"timeout": timeout}, held=timeout, patient=patient)

    def _pages(self, path: str, query: dict[str, Any]) -> Iterator[Any]:
        cursor = None
        while True:
            page = self._json("GET", path, query=query | {"limit": 100, "cursor": cursor})
            yield from page["data"]
            cursor = page.get("next_cursor")
            if not cursor:
                return

    def _json(self, method: str, path: str, **call: Any) -> Any:
        return json.loads(self._ask(method, path, **call))

    def _ask(
        self,
        method: str,
        path: str,
        *,
        query: Mapping[str, Any] | None = None,
        body: Mapping[str, Any] | None = None,
        headers: Mapping[str, str] | None = None,
        held: int = 0,
        repeatable: bool = False,
        patient: bool = False,
    ) -> bytes:
        asked = urlencode({name: value for name, value in (query or {}).items() if value is not None})
        request = urllib.request.Request(
            self._url + path + ("?" + asked if asked else ""),
            data=None if body is None else json.dumps(body).encode(),
            headers={
                **(headers or {}),
                "Authorization": f"Bearer {self._key}",
                "Accept": "application/json, */*",
                "Content-Type": "application/json",
                "User-Agent": "afluem-inbox-python",
            },
            method=method,
        )
        tries = 0
        while True:
            again = patient or ((repeatable or method == "GET") and tries < self._retries)
            pause = min(0.5 * 2**tries, PATIENCE)
            try:
                with self._opener.open(request, timeout=PATIENCE + held) as response:
                    return response.read()
            except urllib.error.HTTPError as refused:
                error = _refusal(refused)
                if not again or error.status not in PASSING or (error.retry_after or 0) > PATIENCE:
                    raise error from None
                pause = error.retry_after or pause
            except (OSError, http.client.HTTPException):
                if not again:
                    raise
            time.sleep(pause)
            tries += 1


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    """Follows no redirect, which would take the key somewhere else."""

    def redirect_request(self, *_: Any) -> None:
        return None


def attachment(filename: str, content: bytes, content_type: str = "application/octet-stream") -> NewAttachment:
    """A file for the attachments of a message."""
    return {"filename": filename, "content": base64.b64encode(content).decode(), "content_type": content_type}


def _refusal(refused: urllib.error.HTTPError) -> InboxError:
    with refused:
        try:
            problem = json.loads(refused.read())
        except ValueError:
            problem = {}
    after = refused.headers.get("Retry-After", "")
    seconds = int(after) if after.isdigit() else None
    return InboxError(refused.code, problem if isinstance(problem, dict) else {}, seconds)


def _given(**values: Any) -> dict[str, Any]:
    return {name: value for name, value in values.items() if value is not None}


def _part(value: str) -> str:
    return quote(value, safe="")


def _moment(value: datetime | None) -> str | None:
    return value.astimezone().isoformat() if value else None
