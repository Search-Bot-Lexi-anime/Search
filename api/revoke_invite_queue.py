"""Push-mode Vercel Queue consumer for expiring Telegram invite links."""

import asyncio
import json
import logging
import os
import urllib.error
import urllib.request
from datetime import datetime, timezone

from bson import ObjectId
from pymongo import MongoClient
from vercel.queue import RetryAfter, subscribe

log = logging.getLogger("telegram-invite-revoke")
BOT_TOKEN = (os.getenv("BOT_TOKEN") or "").strip()
MONGODB_URI = (os.getenv("MONGODB_URI") or "").strip()
DATABASE_NAME = os.getenv("DATABASE_NAME", "Search")

if not BOT_TOKEN:
    raise RuntimeError("Missing BOT_TOKEN for the invite revocation worker")
if not MONGODB_URI:
    raise RuntimeError("Missing MONGODB_URI for the invite revocation worker")

mongo = MongoClient(
    MONGODB_URI,
    appname="Search-Bot-Lexi-anime-invite-worker",
    serverSelectionTimeoutMS=8000,
    connectTimeoutMS=8000,
    socketTimeoutMS=15000,
    waitQueueTimeoutMS=5000,
    maxPoolSize=5,
    minPoolSize=0,
    maxIdleTimeMS=45000,
    retryWrites=True,
)
active_links = mongo[DATABASE_NAME]["web_active_links"]


def _utc(value):
    if not isinstance(value, datetime):
        return None
    return value.replace(tzinfo=timezone.utc) if value.tzinfo is None else value.astimezone(timezone.utc)


def _already_inactive(result):
    description = str((result or {}).get("description") or "").lower()
    return any(token in description for token in (
        "invite_hash_expired", "invite_hash_invalid", "invite link has expired",
        "invite link is expired", "already revoked",
    ))


def _revoke_record(record):
    link_id = record["_id"]
    payload = {"chat_id": int(record["chat_id"]), "invite_link": str(record["invite_link"])}
    url = f"https://api.telegram.org/bot{BOT_TOKEN}/revokeChatInviteLink"
    request = urllib.request.Request(
        url,
        data=json.dumps(payload).encode("utf-8"),
        headers={"Content-Type": "application/json", "Accept": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            result = json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        try:
            result = json.loads(exc.read().decode("utf-8"))
        except Exception:
            raise RuntimeError(f"Telegram revoke returned HTTP {exc.code}") from exc
        if not _already_inactive(result):
            raise RuntimeError(
                f"Telegram revoke failed ({result.get('error_code')}): {result.get('description')}"
            ) from exc
    if not result.get("ok") and not _already_inactive(result):
        raise RuntimeError(
            f"Telegram revoke failed ({result.get('error_code')}): {result.get('description')}"
        )
    active_links.delete_one({"_id": link_id})
    log.info("Invite link revoked or already inactive: %s", str(link_id))


@subscribe(topic="telegram-invite-revoke", consumer_group="api/revoke_invite_queue.py")
async def handle_expired_invite(message):
    raw_link_id = str((message or {}).get("link_id") or "").strip()
    try:
        link_id = ObjectId(raw_link_id)
    except Exception as exc:
        raise ValueError("Queue message has an invalid link_id") from exc

    record = await asyncio.to_thread(active_links.find_one, {"_id": link_id})
    if not record:
        return

    revoke_at = _utc(record.get("revoke_at"))
    now = datetime.now(timezone.utc)
    if revoke_at and revoke_at > now:
        delay = max(1, int((revoke_at - now).total_seconds()) + 1)
        raise RetryAfter(delay)

    await asyncio.to_thread(_revoke_record, record)
