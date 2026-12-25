"""A client for the REST API of an inbox instance."""

from .client import Client, InboxError, attachment
from .webhooks import WebhookError, verify_webhook

__all__ = ["Client", "InboxError", "WebhookError", "attachment", "verify_webhook"]
