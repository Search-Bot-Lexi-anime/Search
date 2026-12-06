"""Durable Vercel Queue consumer for Telegram bot updates."""

import asyncio
import logging
from datetime import datetime, timezone

from vercel.queue import RetryAfter, asgi_app, subscribe

from Root.main import (
    Update,
    bot,
    dp,
    claim_telegram_webhook_update,
    webhook_updates_collection,
)

log = logging.getLogger("telegram-updates")


@subscribe(topic="telegram-updates", consumer_group="api/telegram_updates_queue.py")
async def handle_telegram_update(message: dict):
    update_data = (message or {}).get("update")
    if not isinstance(update_data, dict):
        raise ValueError("Queue message does not contain a Telegram update")

    try:
        update_id = int(update_data.get("update_id"))
    except (TypeError, ValueError) as exc:
        raise ValueError("Telegram update_id is missing or invalid") from exc

    claimed = await asyncio.to_thread(claim_telegram_webhook_update, update_id)
    if not claimed:
        existing = await asyncio.to_thread(
            webhook_updates_collection.find_one, {"_id": update_id}
        ) or {}
        if existing.get("status") == "processed":
            return
        # Another delivery is processing this update; retry rather than ack it.
        raise RetryAfter(5)

    try:
        update = Update.model_validate(update_data, context={"bot": bot})
        await dp.feed_update(bot, update)
        await asyncio.to_thread(
            webhook_updates_collection.update_one,
            {"_id": update_id},
            {
                "$set": {
                    "status": "processed",
                    "processed_at": datetime.now(timezone.utc),
                },
                "$unset": {"lease_until": "", "last_error": ""},
            },
        )
    except Exception as exc:
        await asyncio.to_thread(
            webhook_updates_collection.update_one,
            {"_id": update_id},
            {
                "$set": {
                    "status": "failed",
                    "last_error": str(exc)[:500],
                    "lease_until": datetime.now(timezone.utc),
                }
            },
        )
        log.exception("Telegram queue update failed id=%s", update_id)
        raise


app = asgi_app()
