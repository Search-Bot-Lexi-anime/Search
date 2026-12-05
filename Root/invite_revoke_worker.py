import json
import logging
import os
import urllib.error
import urllib.request
from datetime import datetime, timezone

from pymongo import MongoClient
from vercel.queue import RetryAfter, subscribe

log = logging.getLogger("search-bot-invite-revoke")
log.setLevel(logging.INFO)

_mongo_client = None


def _active_links_collection():
    global _mongo_client
    if _mongo_client is None:
        mongo_uri = os.getenv("MONGODB_URI")
        if not mongo_uri:
            raise RuntimeError("Missing MONGODB_URI for invite revoke worker")
        _mongo_client = MongoClient(
            mongo_uri,
            serverSelectionTimeoutMS=10000,
            connectTimeoutMS=10000,
            socketTimeoutMS=15000,
        )
    database_name = os.getenv("DATABASE_NAME", "Search")
    return _mongo_client[database_name]["web_active_links"]


def _telegram_revoke(chat_id: int, invite_link: str) -> None:
    bot_token = os.getenv("BOT_TOKEN")
    if not bot_token:
        raise RuntimeError("Missing BOT_TOKEN for invite revoke worker")

    url = f"https://api.telegram.org/bot{bot_token}/revokeChatInviteLink"
    body = json.dumps({"chat_id": chat_id, "invite_link": invite_link}).encode("utf-8")
    request = urllib.request.Request(
        url,
        data=body,
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            result = json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        try:
            error_payload = json.loads(exc.read().decode("utf-8"))
            retry_after = (error_payload.get("parameters") or {}).get("retry_after")
            if exc.code == 429 and retry_after:
                raise RetryAfter(int(retry_after)) from exc
            description = error_payload.get("description") or f"Telegram revoke failed (HTTP {exc.code})"
        except RetryAfter:
            raise
        except Exception:
            description = f"Telegram revoke failed (HTTP {exc.code})"
        raise RuntimeError(description) from exc

    if not result.get("ok"):
        raise RuntimeError(result.get("description") or "Telegram invite revoke failed")


@subscribe(topic="lexi-invite-revoke", retry_after=30)
async def revoke_expired_invite(payload: dict[str, str]) -> None:
    """Revoke a one-use invite after its scheduled 65-second lifetime."""
    invite_link = str(payload.get("invite_link") or "").strip()
    if not invite_link.startswith("https://t.me/"):
        raise ValueError("Queue message has an invalid Telegram invite link")

    collection = _active_links_collection()
    record = collection.find_one({"invite_link": invite_link})
    if not record:
        # A join event may already have revoked and removed this one-use link.
        log.info("Invite revoke skipped; link is no longer active")
        return

    revoke_at = record.get("revoke_at")
    if isinstance(revoke_at, datetime):
        if revoke_at.tzinfo is None:
            revoke_at = revoke_at.replace(tzinfo=timezone.utc)
        remaining = (revoke_at - datetime.now(timezone.utc)).total_seconds()
        if remaining > 0:
            raise RetryAfter(max(1, int(remaining) + 1))

    chat_id = int(record["chat_id"])
    _telegram_revoke(chat_id, invite_link)
    collection.delete_one({"invite_link": invite_link})
    log.info("Durably revoked expired Lexi Anime invite chat_id=%s", chat_id)
