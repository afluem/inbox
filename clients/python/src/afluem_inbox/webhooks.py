"""Checks that a request to a webhook came from the instance."""

import base64
import binascii
import hashlib
import hmac
import json
import time
from collections.abc import Mapping

from .types import HeldEvent, MessageEvent

TOLERANCE = 5 * 60


class WebhookError(Exception):
    """The request did not come from the instance, or came too late. Answer it with 400."""


def verify_webhook(secret: str, headers: Mapping[str, str], body: bytes | str) -> MessageEvent | HeldEvent:
    """Answers the event of a webhook once its signature holds (Standard Webhooks).

    body is the request as it came: a body that was parsed and written again has another signature. An event
    can come more than once, always with the same webhook-id. A test event has the type webhook.test.
    """
    sent = {name.lower(): value for name, value in headers.items()}
    for name in ("webhook-id", "webhook-timestamp", "webhook-signature"):
        if not sent.get(name):
            raise WebhookError(f"the request has no {name}")
    moment = sent["webhook-timestamp"]
    if not (moment.isascii() and moment.isdigit()) or abs(time.time() - int(moment)) > TOLERANCE:
        raise WebhookError("the request was not signed in the last five minutes")
    try:
        key = base64.b64decode(secret.removeprefix("whsec_"), validate=True)
    except binascii.Error:
        key = b""
    if len(key) < 16:
        raise ValueError("secret is not the secret of a webhook")
    raw = body.encode() if isinstance(body, str) else body
    signed = f"{sent['webhook-id']}.{moment}.".encode() + raw
    want = "v1," + base64.b64encode(hmac.new(key, signed, hashlib.sha256).digest()).decode()
    if not any(hmac.compare_digest(want.encode(), one.encode()) for one in sent["webhook-signature"].split(" ")):
        raise WebhookError("no signature of the request holds")
    return json.loads(raw)
