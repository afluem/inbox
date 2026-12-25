import base64
import hashlib
import hmac
import json
import os
import threading
import time
import unittest
import uuid
from collections.abc import Callable, Iterator, Mapping
from contextlib import contextmanager
from datetime import UTC, datetime, timedelta
from http.server import BaseHTTPRequestHandler, HTTPServer
from typing import Any, NamedTuple

from afluem_inbox import Client, InboxError, WebhookError, attachment, verify_webhook

inbox = Client()
OPEN = os.environ["CHECK_OPEN_INBOX"]


class Answer(NamedTuple):
    status: int
    body: Any = None
    headers: Mapping[str, str] = {}


class Asked(NamedTuple):
    path: str
    headers: dict[str, str]
    body: bytes


LIMITED = {"code": "daily_limit", "detail": "Wait a day."}


@contextmanager
def serve(*answers: Answer) -> Iterator[tuple[str, list[Asked]]]:
    """Serves answers one after the other, the last one again and again."""
    asked: list[Asked] = []

    class Handler(BaseHTTPRequestHandler):
        def answer(self) -> None:
            body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
            asked.append(Asked(self.path, {name.lower(): value for name, value in self.headers.items()}, body))
            status, answer, headers = answers[min(len(asked), len(answers)) - 1]
            self.send_response(status)
            for name, value in headers.items():
                self.send_header(name, value)
            self.end_headers()
            self.wfile.write(json.dumps(answer).encode())

        do_GET = do_POST = answer

        def log_message(self, *_: object) -> None:
            pass

    with HTTPServer(("127.0.0.1", 0), Handler) as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        yield f"http://127.0.0.1:{server.server_port}", asked
        server.shutdown()


def until(done: Callable[[], object]) -> None:
    late = time.monotonic() + 20
    while not done():
        if time.monotonic() > late:
            raise TimeoutError
        time.sleep(0.05)


class AnInstance(unittest.TestCase):
    own: str

    @classmethod
    def setUpClass(cls) -> None:
        cls.own = inbox.create_inbox(name="Python client")["address"]
        cls.addClassCleanup(inbox.delete_inbox, cls.own)

    def test_a_message_goes_from_one_inbox_to_another_with_its_code_and_its_file(self) -> None:
        sent = inbox.send(
            "Your verification code is 482913.",
            inbox=OPEN,
            to=[self.own],
            subject="Your code",
            attachments=[attachment("note.txt", b"hello", "text/plain")],
        )
        self.assertIn(sent["status"], {"queued", "sending", "sent"})
        since = datetime.now(UTC) - timedelta(minutes=1)
        answer = inbox.wait(self.own, from_=OPEN, subject="code", since=since, timeout=30)
        self.assertFalse(answer["timed_out"])
        message = answer["message"]
        self.assertEqual(message["codes"], ["482913"])
        self.assertEqual(inbox.attachment(message["id"], 0), b"hello")
        self.assertEqual(inbox.history(message["id"])[0]["kind"], "received")
        self.assertEqual(inbox.message(sent["id"], wait=30)["status"], "sent")
        self.assertEqual(inbox.thread(message["thread_id"])["data"][0]["id"], message["id"])
        self.assertTrue(inbox.wait(self.own, after=answer["cursor"], timeout=1)["timed_out"])
        service = OPEN.partition("@")[2]
        code = inbox.wait_for_code(self.own, service, timeout=30)
        self.assertEqual((code["code"]["codes"], code["code"]["message_id"]), (["482913"], message["id"]))
        none = inbox.wait_for_code(self.own, service, after=code["cursor"], timeout=1)
        self.assertTrue(none["timed_out"])
        self.assertIn("nothing with a code", none["detail"])

    def test_watching_gives_each_message_once(self) -> None:
        address = inbox.create_inbox()["address"]
        self.addCleanup(inbox.delete_inbox, address)
        texts = ["one", "two", "three"]

        def write() -> None:
            for text in texts:
                sent = inbox.send(text, inbox=OPEN, to=[address], subject=text)
                inbox.message(sent["id"], wait=30)

        writer = threading.Thread(target=write)
        writer.start()
        came = inbox.watch(address)
        self.assertEqual([next(came)["text"].strip() for _ in texts], texts)
        writer.join()

    def test_a_message_that_needs_approval_waits_and_a_repeated_one_is_the_same(self) -> None:
        key = str(uuid.uuid4())

        def write() -> tuple[str, str]:
            sent = inbox.send("Hi", inbox=self.own, to=["ana@example.com"], subject="Hello", idempotency_key=key)
            return sent["id"], sent["status"]

        first = write()
        self.assertEqual(first[1], "waiting_approval")
        self.assertEqual(write(), first)
        waiting = inbox.messages(inbox=self.own, status="waiting_approval")
        self.assertEqual([one["id"] for one in waiting], [first[0]])

    def test_a_webhook_is_signed_and_a_changed_request_is_refused(self) -> None:
        with serve(Answer(200)) as (url, asked):
            hook = inbox.create_webhook(f"{url}/hook", events=["message.received"], inboxes=[self.own])
            self.addCleanup(inbox.delete_webhook, hook["id"])
            self.assertEqual(inbox.update_webhook(hook["id"], enabled=True)["status"], "on")
            inbox.test_webhook(hook["id"])
            until(lambda: asked)
        _, headers, body = asked[0]
        self.assertEqual(verify_webhook(hook["secret"], headers, body)["type"], "webhook.test")
        with self.assertRaises(WebhookError):
            verify_webhook(hook["secret"], headers, body + b" ")
        other = "whsec_" + base64.b64encode(b"the secret of another webhook").decode()
        with self.assertRaises(WebhookError):
            verify_webhook(other, headers, body)
        with self.assertRaises(ValueError):
            verify_webhook("whsec_", headers, body)

    def test_a_refusal_says_what_is_wrong(self) -> None:
        with self.assertRaises(InboxError) as refused:
            inbox.message("msg_none")
        self.assertEqual((refused.exception.status, refused.exception.code), (404, "not_found"))
        with self.assertRaises(InboxError) as refused:
            Client(key="wrong").me()
        self.assertEqual(refused.exception.code, "unauthorized")
        with self.assertRaises(ValueError):
            Client("inbox.example.com", "k")


class AStandIn(unittest.TestCase):
    def test_a_list_goes_on_past_its_first_page(self) -> None:
        pages = Answer(200, {"data": [{"id": "a"}], "next_cursor": "n"}), Answer(200, {"data": [{"id": "b"}]})
        with serve(*pages) as (url, asked):
            self.assertEqual([one["id"] for one in Client(url, "k").messages(q="x")], ["a", "b"])
        self.assertRegex(asked[1].path, "q=x.*cursor=n")

    def test_what_may_pass_is_tried_again_and_what_does_not_pass_is_not(self) -> None:
        busy = Answer(503), Answer(429, LIMITED, {"Retry-After": "1"}), Answer(200, {"id": "m"})
        with serve(*busy) as (url, asked):
            self.assertEqual(Client(url, "k").send("x")["id"], "m")
        self.assertEqual(len(asked), 3)
        self.assertEqual(len({one.headers["idempotency-key"] for one in asked}), 1)

        with serve(Answer(429, LIMITED, {"Retry-After": "3600"})) as (url, asked):
            with self.assertRaises(InboxError) as refused:
                Client(url, "k").send("x")
            self.assertEqual((refused.exception.code, refused.exception.retry_after), ("daily_limit", 3600))
        self.assertEqual(len(asked), 1)

        with serve(Answer(503)) as (url, asked), self.assertRaises(InboxError):
            Client(url, "k").create_inbox()
        self.assertEqual(len(asked), 1)

    def test_a_redirect_does_not_take_the_key_elsewhere(self) -> None:
        with serve(Answer(200, {})) as (other, asked), serve(Answer(302, None, {"Location": other})) as (url, _):
            with self.assertRaises(InboxError):
                Client(url, "k").me()
            self.assertEqual(asked, [])

    def test_a_watch_goes_on_while_the_instance_is_away_and_fails_when_it_was_never_there(self) -> None:
        one, two = ({"timed_out": False, "cursor": id, "message": {"id": id}} for id in "ab")
        with serve(Answer(200, one), Answer(503), Answer(502), Answer(503), Answer(200, two)) as (url, asked):
            came = Client(url, "k", retries=0).watch("x")
            self.assertEqual([next(came)["id"], next(came)["id"]], ["a", "b"])
        self.assertIn("after=a", asked[4].path)
        with self.assertRaises(OSError):
            next(Client("http://127.0.0.1:9", "k", retries=0).watch("x"))

    def test_one_signature_that_holds_is_enough_and_an_old_request_is_refused(self) -> None:
        key = b"a secret for this test alone"
        secret = "whsec_" + base64.b64encode(key).decode()
        body = json.dumps({"type": "message.received", "data": {"text": "caf\xe9"}}, ensure_ascii=False)

        def signed(at: int) -> dict[str, str]:
            signature = base64.b64encode(hmac.digest(key, f"evt_1.{at}.{body}".encode(), hashlib.sha256)).decode()
            return {
                "Webhook-Id": "evt_1",
                "Webhook-Timestamp": str(at),
                "Webhook-Signature": f"v1,AAAA v2,x v1,{signature}",
            }

        now = int(time.time())
        self.assertEqual(verify_webhook(secret, signed(now), body)["type"], "message.received")
        with self.assertRaises(WebhookError):
            verify_webhook(secret, signed(now - 400), body)
        with self.assertRaises(WebhookError):
            verify_webhook(secret, signed(now) | {"Webhook-Signature": ""}, body)
