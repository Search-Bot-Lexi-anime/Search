import asyncio
import hashlib
import io
import zipfile
import hmac
import json
import logging
import math
import os
import re
import signal
import threading
import time
import uuid
import urllib.error
import urllib.request
from datetime import datetime, timedelta, timezone
from html import escape, unescape
from urllib.parse import parse_qsl, urlencode, urlparse, parse_qs, unquote

from aiogram import Bot, Dispatcher, F
from aiogram.client.default import DefaultBotProperties
from aiogram.enums import ParseMode
from aiogram.exceptions import TelegramForbiddenError, TelegramRetryAfter
from aiogram.filters import Command, CommandStart
from aiogram.types import BufferedInputFile, BotCommand, BotCommandScopeChat, BotCommandScopeDefault, CallbackQuery, InlineKeyboardButton, InlineKeyboardMarkup, Message, ReplyParameters, MenuButtonWebApp, WebAppInfo, Update, KeyboardButton, KeyboardButtonRequestChat, ReplyKeyboardMarkup, ReplyKeyboardRemove, ChatAdministratorRights
from flask import Flask, jsonify, request, send_from_directory
from pymongo import MongoClient, ReturnDocument
from pymongo.errors import DuplicateKeyError
from rapidfuzz import fuzz
from about import about_text

logging.basicConfig(level=logging.INFO)
log = logging.getLogger("search-bot")

_poster_export_running = False

BOT_TOKEN = os.getenv("BOT_TOKEN")
WEBHOOK_SECRET = (os.getenv("WEBHOOK_SECRET") or "").strip()
WEB_APP_URL = (os.getenv("WEB_APP_URL") or "").strip().rstrip("/")
DATABASE_NAME = os.getenv("DATABASE_NAME", "Search")
MONGODB_URI = os.getenv("MONGODB_URI")
DATA_CHANNEL_RAW = os.getenv("DATA_CHANNEL")
def load_owner_ids() -> set[str]:
    owner_ids: set[str] = set()
    for key, value in os.environ.items():
        if key in ("OWNER_ID", "OWNER_IDS") or (key.startswith("OWNER_ID_") and key[len("OWNER_ID_"):].isdigit()):
            owner_ids.update(part.strip() for part in value.split(",") if part.strip().isdigit())
    return owner_ids

OWNER_IDS = load_owner_ids()

if not BOT_TOKEN:
    raise RuntimeError("Missing BOT_TOKEN environment variable")
if not MONGODB_URI:
    raise RuntimeError("Missing MONGODB_URI environment variable")
if not DATA_CHANNEL_RAW:
    raise RuntimeError("Missing DATA_CHANNEL environment variable")
if not OWNER_IDS:
    raise RuntimeError("Set OWNER_ID to comma-separated Telegram user IDs")
try:
    DATA_CHANNEL_ID = int(DATA_CHANNEL_RAW)
except ValueError as exc:
    raise RuntimeError("DATA_CHANNEL must be a numeric Telegram channel ID") from exc

mongo = MongoClient(MONGODB_URI, serverSelectionTimeoutMS=10000, connectTimeoutMS=10000, socketTimeoutMS=10000)
db = mongo[DATABASE_NAME]
anime_collection = db["anime"]
users_collection = db["users"]
bot_settings_collection = db["bot_settings"]
owner_ui_collection = db["owner_ui"]
web_catalog_collection = db["web_anime_catalog"]
web_active_links_collection = db["web_active_links"]
web_invite_rate_limits_collection = db["web_invite_rate_limits"]
web_episode_rate_limits_collection = db["web_episode_rate_limits"]
web_episode_locks_collection = db["web_episode_locks"]
web_share_exports_collection = db["web_share_exports"]
webhook_updates_collection = db["telegram_webhook_updates"]
owner_sessions_collection = db["owner_sessions"]

bot = Bot(BOT_TOKEN, default=DefaultBotProperties(parse_mode=ParseMode.HTML))
dp = Dispatcher()
health_app = Flask(__name__)
app = health_app  # Vercel Flask entrypoint
FRONTEND_DIR = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "Frontend"))
runtime_state = {"database": "connecting", "telegram": "starting"}

@health_app.after_request
def disable_web_cache(response):
    # Telegram Mini App clients can retain stale HTML/JS across deployments.
    response.headers["Cache-Control"] = "no-store, no-cache, must-revalidate, max-age=0"
    response.headers["Pragma"] = "no-cache"
    response.headers["Expires"] = "0"
    return response
bot_profile = None

@health_app.get("/sw.js")
def web_image_cache_worker():
    response = send_from_directory(FRONTEND_DIR, "sw.js", mimetype="application/javascript")
    response.headers["Service-Worker-Allowed"] = "/"
    return response

@health_app.get("/")
def web_home():
    return send_from_directory(FRONTEND_DIR, "index.html")

@health_app.get("/manage")
def web_manage_page():
    # Serve the static owner workspace; every data API still validates signed Telegram initData.
    return send_from_directory(FRONTEND_DIR, "admin.html")

def verify_catalog_admin() -> bool:
    """Validate Telegram Mini App initData and restrict catalogue edits to owners."""
    raw = request.headers.get("X-Telegram-Init-Data", "")
    if not raw:
        return False
    try:
        values = dict(parse_qsl(raw, keep_blank_values=True))
        supplied_hash = values.pop("hash", "")
        auth_date = int(values.get("auth_date", "0"))
        if not supplied_hash or abs(time.time() - auth_date) > 86400:
            return False
        check_string = "\n".join(f"{key}={value}" for key, value in sorted(values.items()))
        secret_key = hmac.new(b"WebAppData", BOT_TOKEN.encode(), hashlib.sha256).digest()
        calculated = hmac.new(secret_key, check_string.encode(), hashlib.sha256).hexdigest()
        if not hmac.compare_digest(calculated, supplied_hash):
            return False
        user = json.loads(values.get("user", "{}"))
        return str(user.get("id", "")) in OWNER_IDS
    except Exception:
        return False

def _catalog_list(value, limit=80):
    items = value if isinstance(value, list) else (value.split(",") if isinstance(value, str) else [])
    return list(dict.fromkeys(str(item).strip()[:limit] for item in items if str(item).strip()))


def admin_catalog_payload(payload: dict, existing: dict | None = None) -> dict:
    title = str(payload.get("title", "")).strip()[:160]
    if not title:
        raise ValueError("Catalogue title is required")
    anime_id = re.sub(r"[^a-z0-9]+", "-", str(payload.get("anime_id") or title).lower()).strip("-")[:100]
    if not anime_id:
        raise ValueError("A valid catalogue ID is required")
    genres = _catalog_list(payload.get("genres", []), 40)[:20]
    categories = [x.lower() for x in _catalog_list(payload.get("categories", []), 40)[:20]]
    alt_titles = _catalog_list(payload.get("alt_titles", []), 160)[:30]
    if title not in alt_titles:
        alt_titles.insert(0, title)
    gallery_input = payload.get("gallery", payload.get("gallery_urls", []))
    if isinstance(gallery_input, str):
        try: gallery_input = json.loads(gallery_input)
        except Exception: gallery_input = gallery_input.splitlines()
    gallery = []
    for item in gallery_input if isinstance(gallery_input, list) else []:
        if isinstance(item, str): item = {"url": item}
        if not isinstance(item, dict): continue
        url = str(item.get("url") or item.get("image_url") or "").strip()
        label = str(item.get("label") or item.get("title") or "Artwork").strip()[:120]
        text_value = str(item.get("text") or item.get("description") or "").strip()[:1200]
        if url and not url.startswith(("https://", "http://")): raise ValueError("Gallery image URLs must use http(s)")
        if url or text_value: gallery.append({"url": url, "label": label, "text": text_value})
    details_input = payload.get("details", [])
    if isinstance(details_input, str):
        try: details_input = json.loads(details_input)
        except Exception: details_input = []
    details = [{"label": str(x.get("label") or x.get("key") or "").strip()[:80],
                "value": str(x.get("value") or "").strip()[:500]}
               for x in details_input[:40] if isinstance(x, dict) and str(x.get("label") or x.get("key") or "").strip() and str(x.get("value") or "").strip()] if isinstance(details_input, list) else []
    seasons_input = payload.get("seasons", [])
    if isinstance(seasons_input, str):
        try: seasons_input = json.loads(seasons_input) if seasons_input.strip() else []
        except Exception as exc: raise ValueError("Seasons must be valid JSON") from exc
    if isinstance(seasons_input, list) and seasons_input:
        seasons = []
        for n, season in enumerate(seasons_input[:30], 1):
            if not isinstance(season, dict): continue
            try:
                number = int(season.get("season_no") or n)
                channel = int(season.get("telegram_channel_id") or season.get("channel_id") or 0)
            except (TypeError, ValueError): raise ValueError("Season numbers and Telegram channel IDs must be numeric")
            if number < 1: raise ValueError("Season number must be positive")
            seasons.append({"season_no": number, "label": str(season.get("label") or f"Season {number}")[:80],
                            **({"telegram_channel_id": channel} if channel else {})})
    elif existing and existing.get("seasons"): seasons = existing["seasons"]
    else: seasons = []
    channel_raw = payload.get("channel_id")
    if str(channel_raw or "").strip():
        try: channel = int(channel_raw)
        except (TypeError, ValueError): raise ValueError("Telegram channel ID must be numeric")
        season_one = next((x for x in seasons if int(x.get("season_no", 0)) == 1), None)
        if season_one: season_one["telegram_channel_id"] = channel
        else: seasons.insert(0, {"season_no": 1, "label": str(payload.get("season_label") or "Season 1")[:80], "telegram_channel_id": channel})
    season_label = str(payload.get("season_label") or "").strip()[:80]
    if season_label:
        season_one = next((x for x in seasons if int(x.get("season_no", 0)) == 1), None)
        if season_one:
            season_one["label"] = season_label
        else:
            seasons.insert(0, {"season_no": 1, "label": season_label})
    ongoing = bool(payload.get("is_ongoing"))
    if ongoing and "ongoing" not in categories: categories.append("ongoing")
    status = str(payload.get("status") or (existing or {}).get("status") or "FINISHED")[:40]
    if ongoing: status = "RELEASING"
    def clean_url(key):
        value = str(payload.get(key, (existing or {}).get(key, "")) or "").strip()
        if value and not value.startswith(("https://", "http://")): raise ValueError(f"{key} must be an http(s) URL")
        return value
    try:
        rating = float(payload.get("rating") if payload.get("rating") not in (None, "") else (existing or {}).get("rating") or 0)
        year = int(payload.get("year") if payload.get("year") not in (None, "") else (existing or {}).get("year") or 0)
    except (TypeError, ValueError): raise ValueError("Rating and release year must be valid numbers")
    return {
        "anime_id": anime_id, "title": title, "alt_titles": alt_titles, "is_hub": False,
        "poster_url": clean_url("poster_url"), "banner_url": clean_url("banner_url"),
        "gallery": gallery[:60], "details": details,
        "rating": max(0, min(10, rating)), "year": year,
        "audio": str(payload.get("audio") or "Hindi Dub")[:80], "episodes": str(payload.get("episodes") or "")[:80],
        "studio": str(payload.get("studio") or "")[:120], "status": status,
        "format": str(payload.get("format") or "")[:60], "duration": str(payload.get("duration") or "")[:80],
        "age_rating": str(payload.get("age_rating") or "")[:40], "theme_color": str(payload.get("theme_color") or "")[:20],
        "trailer_url": clean_url("trailer_url"), "is_ongoing": ongoing, "is_trending": bool(payload.get("is_trending")),
        "genres": genres, "categories": categories, "synopsis": str(payload.get("synopsis") or "")[:5000],
        "seasons": seasons, "updated_at": datetime.now(timezone.utc),
    }

@health_app.get("/api/admin/access")
def admin_catalog_access():
    return jsonify({"is_owner": verify_catalog_admin()})

@health_app.get("/api/catalog-selections")
def web_catalog_selections():
    settings = db["web_catalog_settings"].find_one({"_id": "home_sections"}) or {}
    if settings:
        return jsonify({
            "ongoing_ids": settings.get("ongoing_ids", []),
            "trending_ids": settings.get("trending_ids", []),
            "new_anime_ids": settings.get("new_anime_ids", [row["anime_id"] for row in web_catalog_collection.find({"is_hub": {"$ne": True}}, {"_id": 0, "anime_id": 1}).sort([("year", -1), ("title", 1)])]),
            "top_pick_ids": settings.get("top_pick_ids", [row["anime_id"] for row in web_catalog_collection.find({"is_hub": {"$ne": True}}, {"_id": 0, "anime_id": 1}).sort([("rating", -1), ("title", 1)])]),
            "hero_ids": settings.get("hero_ids", []),
            "movie_ids": settings.get("movie_ids", [row["anime_id"] for row in web_catalog_collection.find({"is_hub": {"$ne": True}, "format": "Movie"}, {"_id": 0, "anime_id": 1}).sort("title", 1)]),
            "has_saved": True,
        })
    ongoing_ids = [row["anime_id"] for row in web_catalog_collection.find(
        {"is_hub": {"$ne": True}, "$or": [{"is_ongoing": True}, {"status": "RELEASING"}]},
        {"_id": 0, "anime_id": 1}).sort("title", 1)]
    trending_ids = [row["anime_id"] for row in web_catalog_collection.find(
        {"is_hub": {"$ne": True}, "is_trending": True},
        {"_id": 0, "anime_id": 1}).sort([("rating", -1), ("title", 1)])]
    hero_ids = [row["anime_id"] for row in web_catalog_collection.find(
        {"is_hub": {"$ne": True}, "is_featured": True},
        {"_id": 0, "anime_id": 1}).sort("title", 1).limit(10)]
    if not hero_ids:
        hero_ids = trending_ids[:6]
    new_anime_ids = [row["anime_id"] for row in web_catalog_collection.find(
        {"is_hub": {"$ne": True}}, {"_id": 0, "anime_id": 1}).sort([("year", -1), ("title", 1)])]
    top_pick_ids = [row["anime_id"] for row in web_catalog_collection.find(
        {"is_hub": {"$ne": True}}, {"_id": 0, "anime_id": 1}).sort([("rating", -1), ("title", 1)])]
    movie_ids = [row["anime_id"] for row in web_catalog_collection.find({"is_hub": {"$ne": True}, "format": "Movie"}, {"_id": 0, "anime_id": 1}).sort("title", 1)]
    return jsonify({"ongoing_ids": ongoing_ids, "trending_ids": trending_ids, "new_anime_ids": new_anime_ids, "top_pick_ids": top_pick_ids, "hero_ids": hero_ids, "movie_ids": movie_ids, "has_saved": False})


@health_app.put("/api/admin/catalog-selections")
def admin_catalog_selections_update():
    if not verify_catalog_admin():
        return jsonify({"error": "Owner authentication required"}), 403
    payload = request.get_json(silent=True) or {}
    def clean_ids(key, maximum):
        values = payload.get(key, [])
        if not isinstance(values, list):
            raise ValueError(f"{key} must be a list")
        ids = list(dict.fromkeys(str(value).strip() for value in values if str(value).strip()))
        if len(ids) > maximum:
            raise ValueError(f"{key} supports up to {maximum} selections")
        return ids
    try:
        ongoing_ids = clean_ids("ongoing_ids", 500)
        trending_ids = clean_ids("trending_ids", 500)
        new_anime_ids = clean_ids("new_anime_ids", 500)
        top_pick_ids = clean_ids("top_pick_ids", 500)
        hero_ids = clean_ids("hero_ids", 10)
        movie_ids = clean_ids("movie_ids", 500)
        all_ids = set(ongoing_ids + trending_ids + new_anime_ids + top_pick_ids + hero_ids + movie_ids)
        found = {row["anime_id"] for row in web_catalog_collection.find(
            {"anime_id": {"$in": list(all_ids)}, "is_hub": {"$ne": True}},
            {"_id": 0, "anime_id": 1})}
        missing = sorted(all_ids - found)
        if missing:
            return jsonify({"error": "Some selected anime are no longer in the catalogue: " + ", ".join(missing[:8])}), 400
        db["web_catalog_settings"].update_one(
            {"_id": "home_sections"},
            {"$set": {
                "ongoing_ids": ongoing_ids,
                "trending_ids": trending_ids,
                "new_anime_ids": new_anime_ids,
                "top_pick_ids": top_pick_ids,
                "hero_ids": hero_ids,
                "movie_ids": movie_ids,
                "updated_at": datetime.now(timezone.utc),
            }},
            upsert=True,
        )
        web_catalog_collection.update_many(
            {"is_hub": {"$ne": True}},
            {"$set": {"is_ongoing": False, "is_trending": False, "is_featured": False}},
        )
        if ongoing_ids:
            web_catalog_collection.update_many(
                {"anime_id": {"$in": ongoing_ids}},
                {"$set": {"is_ongoing": True}},
            )
        if trending_ids:
            web_catalog_collection.update_many(
                {"anime_id": {"$in": trending_ids}},
                {"$set": {"is_trending": True}},
            )
        if hero_ids:
            web_catalog_collection.update_many(
                {"anime_id": {"$in": hero_ids}},
                {"$set": {"is_featured": True}},
            )
        return jsonify({"ok": True, "ongoing_ids": ongoing_ids, "trending_ids": trending_ids, "new_anime_ids": new_anime_ids, "top_pick_ids": top_pick_ids, "hero_ids": hero_ids, "movie_ids": movie_ids})
    except ValueError as exc:
        return jsonify({"error": str(exc)}), 400


@health_app.get("/api/admin/catalog")
def admin_catalog_list():
    if not verify_catalog_admin():
        return jsonify({"error": "Owner authentication required"}), 403
    rows = list(web_catalog_collection.find({"is_hub": {"$ne": True}}, {"_id": 0}).sort("title", 1).limit(1000))
    return jsonify(rows)

@health_app.post("/api/admin/catalog")
def admin_catalog_create():
    if not verify_catalog_admin():
        return jsonify({"error": "Owner authentication required"}), 403
    try:
        doc = admin_catalog_payload(request.get_json(silent=True) or {})
        if web_catalog_collection.find_one({"anime_id": doc["anime_id"]}):
            return jsonify({"error": "Anime ID already exists"}), 409
        web_catalog_collection.insert_one(doc)
        return jsonify({"ok": True, "anime_id": doc["anime_id"]}), 201
    except (TypeError, ValueError) as exc:
        return jsonify({"error": str(exc)}), 400

@health_app.put("/api/admin/catalog/<anime_id>")
def admin_catalog_update(anime_id):
    if not verify_catalog_admin():
        return jsonify({"error": "Owner authentication required"}), 403
    try:
        existing = web_catalog_collection.find_one({"anime_id": anime_id})
        if not existing or existing.get("is_hub") is True:
            return jsonify({"error": "Catalogue not found"}), 404
        doc = admin_catalog_payload(request.get_json(silent=True) or {}, existing)
        doc["anime_id"] = anime_id
        result = web_catalog_collection.update_one({"anime_id": anime_id}, {"$set": doc})
        if not result.matched_count:
            return jsonify({"error": "Anime not found"}), 404
        return jsonify({"ok": True, "anime_id": anime_id})
    except (TypeError, ValueError) as exc:
        return jsonify({"error": str(exc)}), 400

@health_app.delete("/api/admin/catalog/<anime_id>")
def admin_catalog_delete(anime_id):
    if not verify_catalog_admin():
        return jsonify({"error": "Owner authentication required"}), 403
    result = web_catalog_collection.delete_one({"anime_id": anime_id, "is_hub": {"$ne": True}})
    if result.deleted_count:
        db["web_catalog_settings"].update_one(
            {"_id": "home_sections"},
            {"$pull": {
                "ongoing_ids": anime_id,
                "trending_ids": anime_id,
                "hero_ids": anime_id,
                "new_anime_ids": anime_id,
                "top_pick_ids": anime_id,
                "movie_ids": anime_id,
            }},
        )
        return jsonify({"ok": True}), 200
    return jsonify({"error": "Anime not found"}), 404

@health_app.get("/health")
def health():
    try:
        mongo.admin.command("ping")
        runtime_state["database"] = "connected"
    except Exception:
        runtime_state["database"] = "unavailable"
        log.exception("Health check MongoDB ping failed")
    menu_button_url = ""
    try:
        webhook_info = telegram_api_call("getWebhookInfo", {})
        expected_url = f"{WEB_APP_URL}/telegram/webhook" if WEB_APP_URL else ""
        webhook_ready = bool(expected_url and webhook_info.get("url") == expected_url)
        expected_menu_url = WEB_APP_URL + "/" if WEB_APP_URL else ""
        menu_button = telegram_api_call("getChatMenuButton", {})
        menu_button_url = (menu_button.get("web_app") or {}).get("url", "")
        if expected_menu_url and menu_button_url != expected_menu_url:
            telegram_api_call("setChatMenuButton", {
                "menu_button": {
                    "type": "web_app",
                    "text": "Index",
                    "web_app": {"url": expected_menu_url},
                }
            })
            menu_button_url = expected_menu_url
        runtime_state["telegram"] = "connected" if webhook_ready else "webhook_not_configured"
    except Exception:
        runtime_state["telegram"] = "unavailable"
        log.exception("Health check Telegram configuration failed")
    ready = runtime_state["database"] == "connected" and runtime_state["telegram"] == "connected"
    return {"status": "ok" if ready else "starting", "bot": "Search", "framework": "aiogram", "website": "Lexi Anime", "menu_button_url": menu_button_url, **runtime_state}, (200 if ready else 503)

def telegram_api_call(method: str, payload: dict) -> dict:
    url = f"https://api.telegram.org/bot{BOT_TOKEN}/{method}"
    body = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(url, data=body, headers={"Content-Type": "application/json"}, method="POST")
    try:
        with urllib.request.urlopen(req, timeout=15) as response:
            result = json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        # Telegram sends useful JSON descriptions (e.g. CHAT_ADMIN_REQUIRED)
        # with HTTP 4xx responses; preserve that reason for server diagnostics.
        try:
            error_payload = json.loads(exc.read().decode("utf-8"))
            description = error_payload.get("description") or f"Telegram {method} failed (HTTP {exc.code})"
        except Exception:
            description = f"Telegram {method} failed (HTTP {exc.code})"
        raise RuntimeError(description) from exc
    if not result.get("ok"):
        raise RuntimeError(result.get("description", f"Telegram {method} failed"))
    return result.get("result") or {}

# Vercel may reuse a Python worker across webhook invocations. Keep one event
# loop alive for the process so aiogram's shared Bot session is never bound to a
# loop that asyncio.run() closes after the first update.
_webhook_loop = None
_webhook_loop_lock = threading.Lock()

def _get_webhook_loop():
    global _webhook_loop
    with _webhook_loop_lock:
        if _webhook_loop is None or not _webhook_loop.is_running():
            _webhook_loop = asyncio.new_event_loop()
            loop = _webhook_loop
            thread = threading.Thread(target=loop.run_forever, name="telegram-webhook-loop", daemon=True)
            thread.start()
        return _webhook_loop


def claim_telegram_webhook_update(update_id: int) -> bool:
    now = datetime.now(timezone.utc)
    lease_until = now + timedelta(seconds=90)
    try:
        webhook_updates_collection.create_index("created_at", expireAfterSeconds=7 * 86400, name="telegram_webhook_updates_ttl")
    except Exception:
        log.debug("Could not ensure webhook idempotency TTL index", exc_info=True)
    try:
        result = webhook_updates_collection.update_one(
            {"_id": update_id},
            {"$setOnInsert": {"status": "processing", "created_at": now, "lease_until": lease_until}},
            upsert=True,
        )
    except DuplicateKeyError:
        result = None
    if result is not None and result.upserted_id is not None:
        return True
    existing = webhook_updates_collection.find_one({"_id": update_id}) or {}
    if existing.get("status") == "processed":
        return False
    lease = existing.get("lease_until")
    if existing.get("status") == "processing" and isinstance(lease, datetime):
        if lease.tzinfo is None:
            lease = lease.replace(tzinfo=timezone.utc)
        if lease > now:
            return False
    result = webhook_updates_collection.update_one(
        {"_id": update_id, "$or": [{"status": "failed"}, {"lease_until": {"$lte": now}}, {"lease_until": {"$exists": False}}]},
        {"$set": {"status": "processing", "lease_until": lease_until, "last_error": None}},
    )
    return result.modified_count == 1


@health_app.post("/telegram/webhook")
def telegram_webhook():
    if not WEBHOOK_SECRET:
        return jsonify({"error": "Telegram webhook secret is not configured"}), 503
    supplied_secret = request.headers.get("X-Telegram-Bot-Api-Secret-Token", "")
    if not hmac.compare_digest(supplied_secret, WEBHOOK_SECRET):
        return jsonify({"error": "Unauthorized"}), 403
    update_data = request.get_json(silent=True)
    if not isinstance(update_data, dict):
        return jsonify({"error": "Invalid Telegram update"}), 400

    try:
        update_id = int(update_data.get("update_id"))
    except (TypeError, ValueError):
        return jsonify({"error": "Telegram update_id is required"}), 400
    try:
        claimed = claim_telegram_webhook_update(update_id)
    except Exception:
        log.exception("Could not claim Telegram webhook update")
        return jsonify({"error": "Webhook idempotency storage unavailable"}), 503
    if not claimed:
        existing_update = webhook_updates_collection.find_one({"_id": update_id}) or {}
        if existing_update.get("status") == "processed":
            return jsonify({"ok": True, "duplicate": True})
        # Do not acknowledge an in-flight update: Telegram must retry if the
        # original serverless invocation dies before marking it processed.
        response = jsonify({"error": "Update is still being processed"})
        response.headers["Retry-After"] = "2"
        return response, 503

    async def dispatch_update():
        try:
            update = Update.model_validate(update_data, context={"bot": bot})
            await dp.feed_update(bot, update)
            await asyncio.to_thread(
                webhook_updates_collection.update_one, {"_id": update_id},
                {"$set": {"status": "processed", "processed_at": datetime.now(timezone.utc)},
                 "$unset": {"lease_until": "", "last_error": ""}},
            )
        except Exception as exc:
            await asyncio.to_thread(
                webhook_updates_collection.update_one, {"_id": update_id},
                {"$set": {"status": "failed", "last_error": str(exc)[:500], "lease_until": datetime.now(timezone.utc)}},
            )
            raise
    try:
        future = asyncio.run_coroutine_threadsafe(dispatch_update(), _get_webhook_loop())
        future.result(timeout=50)
        return jsonify({"ok": True})
    except TimeoutError:
        log.exception("Telegram webhook update exceeded the synchronous request budget")
        return jsonify({"error": "Update processing timed out"}), 504
    except Exception:
        log.exception("Telegram webhook update processing failed")
        return jsonify({"error": "Update processing failed"}), 500


@health_app.post("/api/telegram/configure")
def configure_telegram_webhook():
    supplied_secret = request.headers.get("X-Setup-Secret", "")
    if not WEBHOOK_SECRET or not hmac.compare_digest(supplied_secret, WEBHOOK_SECRET):
        return jsonify({"error": "Unauthorized"}), 403
    if not WEB_APP_URL.startswith("https://"):
        return jsonify({"error": "WEB_APP_URL must be the HTTPS Vercel app URL"}), 500
    if not re.fullmatch(r"[A-Za-z0-9_-]{1,256}", WEBHOOK_SECRET):
        return jsonify({"error": "WEBHOOK_SECRET must contain only A-Z, a-z, 0-9, underscore or hyphen and be 1-256 characters"}), 500

    webhook_url = f"{WEB_APP_URL}/telegram/webhook"
    telegram_api_call("setWebhook", {
        "url": webhook_url,
        "secret_token": WEBHOOK_SECRET,
        "allowed_updates": dp.resolve_used_update_types(),
        "drop_pending_updates": False,
    })
    telegram_api_call("setChatMenuButton", {
        "menu_button": {
            "type": "web_app",
            "text": "Index",
            "web_app": {"url": WEB_APP_URL + "/"},
        }
    })
    default_commands = [{"command": "start", "description": "Start the adventure"}]
    telegram_api_call("setMyCommands", {"commands": default_commands})
    owner_commands = default_commands + [
        {"command": "settings", "description": "Open bot settings"},
        {"command": "add", "description": "Add anime record"},
        {"command": "show", "description": "Show anime records"},
        {"command": "broadcast", "description": "Broadcast a message"},
        {"command": "pbroadcast", "description": "Broadcast and pin a message"},
        {"command": "exportassets", "description": "Export anime images as JPG archives"},
        {"command": "exportposters", "description": "Export catalogue posters in ZIP parts"},
        {"command": "refreshassets", "description": "Refresh verified anime artwork"},
        {"command": "share", "description": "Export saved anime posts to a chat"},
        {"command": "commands", "description": "Open bot settings"},
        {"command": "setstart", "description": "Configure the start message"},
    ]
    for owner_id in OWNER_IDS:
        telegram_api_call("setMyCommands", {
            "commands": owner_commands,
            "scope": {"type": "chat", "chat_id": int(owner_id)},
        })
    log.info("Telegram webhook configured: %s", webhook_url)
    return jsonify({"ok": True, "webhook_url": webhook_url, "menu_button_url": WEB_APP_URL + "/"})


def revoke_web_invite(chat_id: int, invite_link: str):
    try:
        record = web_active_links_collection.find_one({"invite_link": invite_link})
        if not record:
            return
        telegram_api_call("revokeChatInviteLink", {"chat_id": chat_id, "invite_link": invite_link})
        web_active_links_collection.delete_one({"invite_link": invite_link})
    except Exception:
        log.exception("Could not revoke Lexi Anime invite link; it will be retried")




def _visual_http_json(url: str, headers: dict | None = None, timeout: float = 14) -> dict:
    req = urllib.request.Request(url, headers={"User-Agent": "LexiAnimeCatalog/1.0", "Accept": "application/json", **(headers or {})})
    with urllib.request.urlopen(req, timeout=timeout) as response:
        return json.loads(response.read().decode("utf-8"))


def _tmdb_image_url(path: str, width: int) -> str:
    if not path:
        return ""
    source = "https://image.tmdb.org/t/p/original/" + path.lstrip("/")
    # wsrv.nl is an optional delivery/format CDN; it cannot create detail absent from the source.
    return "https://wsrv.nl/?" + urlencode({"url": source, "w": width, "fit": "inside", "output": "webp", "q": 92})


def _refresh_anime_visual_assets(anime: dict) -> dict:
    api_key = (os.getenv("TMDB_API") or "").strip()
    if not api_key:
        raise RuntimeError("TMDB_API is not configured in Vercel")
    # Always search the actual catalogue title first. AniList's romanized
    # query and alternate titles are additional aliases, never replacements.
    primary_title = str(anime.get("title") or anime.get("anilist_query") or "").strip()
    search_titles = list(dict.fromkeys(
        value for value in [
            primary_title,
            str(anime.get("anilist_query") or "").strip(),
            *(str(x).strip() for x in (anime.get("alt_titles") or [])),
        ] if value
    ))
    if not search_titles:
        raise RuntimeError("Anime has no searchable title")
    title = primary_title
    tmdb_root = "https://api.themoviedb.org/3"
    tmdb_headers = {"Authorization": "Bearer " + api_key} if api_key.startswith("eyJ") else {}
    tmdb_auth = {} if tmdb_headers else {"api_key": api_key}
    aliases = [value.casefold() for value in search_titles]
    matches = []

    def anime_match_score(row):
        score, kind, item = row
        candidate = str(item.get("name") or item.get("title") or "").strip().casefold()
        original = str(item.get("original_name") or item.get("original_title") or "").strip().casefold()
        alias_score = max([fuzz.ratio(alias, name) for alias in aliases for name in (candidate, original) if name] or [0])
        genre_ids = set(item.get("genre_ids") or [])
        language = str(item.get("original_language") or "").lower()
        countries = set(item.get("origin_country") or [])
        animation = 16 in genre_ids
        japanese_or_chinese = language in ("ja", "zh") or bool(countries.intersection({"JP", "CN"}))
        return alias_score, animation, japanese_or_chinese, float(item.get("popularity") or 0)

    valid_matches = []
    # Try the canonical title first, then the AniList and alternate titles.
    # Stop as soon as a verified Japanese/Chinese animation match is found.
    for search_title in (search_titles[:6] if not (anime.get("tmdb_id") and str(anime.get("tmdb_media_type") or "").lower() in ("tv", "movie")) else []):
        tmdb_params = urlencode({**tmdb_auth, "query": search_title, "include_adult": "false"})
        for kind in ("tv", "movie"):
            try:
                payload = _visual_http_json(f"{tmdb_root}/search/{kind}?{tmdb_params}", tmdb_headers)
                for item in payload.get("results", [])[:8]:
                    candidate = str(item.get("name") or item.get("title") or "")
                    original = str(item.get("original_name") or item.get("original_title") or "")
                    score = max(
                        fuzz.ratio(search_title.casefold(), candidate.casefold()),
                        fuzz.ratio(search_title.casefold(), original.casefold()),
                    )
                    matches.append((score, kind, item))
            except Exception:
                log.exception("TMDB %s search failed for %s", kind, search_title)
        matches.sort(key=anime_match_score, reverse=True)
        valid_matches = [
            row for row in matches
            if anime_match_score(row)[0] >= 88
            and anime_match_score(row)[1]
            and anime_match_score(row)[2]
        ]
        if valid_matches:
            break
    tmdb_id = None
    tmdb_kind = None
    tmdb_images = {"posters": [], "backdrops": [], "logos": []}
    # A verified TMDB ID is authoritative. This prevents similarly named
    # remakes/adaptations (notably the 2025 Netflix Devil May Cry) from being
    # silently replaced by older titles during an artwork refresh.
    pinned_id = anime.get("tmdb_id")
    pinned_kind = str(anime.get("tmdb_media_type") or "").lower()
    if pinned_id and pinned_kind in ("tv", "movie"):
        tmdb_id = int(pinned_id)
        tmdb_kind = pinned_kind
        try:
            tmdb_images = _visual_http_json(
                f"{tmdb_root}/{tmdb_kind}/{tmdb_id}/images?{urlencode({**tmdb_auth, 'include_image_language': 'en,null'})}", tmdb_headers
            )
        except Exception:
            log.exception("Pinned TMDB images lookup failed for %s (%s/%s)", title, tmdb_kind, tmdb_id)
    elif valid_matches:
        _, tmdb_kind, selected = valid_matches[0]
        tmdb_id = selected.get("id")
        try:
            tmdb_images = _visual_http_json(
                f"{tmdb_root}/{tmdb_kind}/{tmdb_id}/images?{urlencode({**tmdb_auth, 'include_image_language': 'en,null'})}", tmdb_headers
            )
        except Exception:
            log.exception("TMDB images lookup failed for %s", title)

    def best_image(items, preferred_ratio=None):
        valid = [item for item in items if item.get("file_path") and int(item.get("width") or 0) > 0]
        if not valid:
            return None
        def rank(item):
            ratio = float(item.get("aspect_ratio") or 0)
            ratio_score = 0 if preferred_ratio is None else abs(ratio - preferred_ratio)
            return (int(item.get("width") or 0), float(item.get("vote_average") or 0), -ratio_score)
        return max(valid, key=rank)

    posters = tmdb_images.get("posters") or []
    backdrops = tmdb_images.get("backdrops") or []
    logos = tmdb_images.get("logos") or []
    primary_poster = best_image(posters, 2 / 3)
    primary_backdrop = best_image(backdrops, 16 / 9)
    # Never fall back to the first raw search result. It may be a live-action
    # title with a similar name (this caused unrelated K-drama posters to be saved).
    # Only use search-result artwork after the result has passed the anime match gate.
    if valid_matches:
        selected = valid_matches[0][2]
        if not primary_poster and selected.get("poster_path"):
            primary_poster = {"file_path": selected["poster_path"], "width": 1000}
        if not primary_backdrop and selected.get("backdrop_path"):
            primary_backdrop = {"file_path": selected["backdrop_path"], "width": 1920}

    poster_url = _tmdb_image_url(primary_poster.get("file_path"), 2000) if primary_poster else ""
    banner_url = _tmdb_image_url(primary_backdrop.get("file_path"), 3840) if primary_backdrop else ""
    logo = best_image(logos)
    logo_url = _tmdb_image_url(logo.get("file_path"), 2000) if logo else ""

    visuals = []
    seen = set()
    visual_sources = set()
    def add(url, label, source):
        url = str(url or "").strip()
        if url.startswith("https://") and url not in seen:
            seen.add(url)
            visual_sources.add(source)
            visuals.append({"url": url, "label": str(label or "Anime Visual")[:120], "source": source})

    if poster_url:
        add(poster_url, "Official Poster", "tmdb")
    if banner_url:
        add(banner_url, "Official Backdrop", "tmdb")
    for item in sorted(backdrops, key=lambda x: (int(x.get("width") or 0), float(x.get("vote_average") or 0)), reverse=True):
        add(_tmdb_image_url(item.get("file_path"), 3840), "Cinematic Backdrop", "tmdb")
    for item in sorted(posters, key=lambda x: (int(x.get("width") or 0), float(x.get("vote_average") or 0)), reverse=True):
        add(_tmdb_image_url(item.get("file_path"), 2000), "Official Poster", "tmdb")
    if logo_url:
        add(logo_url, "Title Logo", "tmdb")

    # Kitsu and Jikan are strict fallbacks: never mix their artwork into a
    # TMDB-complete gallery. Use them only to fill a genuine TMDB shortfall.
    if len(visuals) < 10:
        try:
            kitsu_url = "https://kitsu.io/api/edge/anime?" + urlencode({"filter[text]": title, "page[limit]": 5})
            kitsu_data = _visual_http_json(kitsu_url, {"Accept": "application/vnd.api+json"})
            kitsu_items = kitsu_data.get("data") or []
            def kitsu_score(item):
                attrs = item.get("attributes") or {}
                titles = attrs.get("titles") or {}
                names = [attrs.get("canonicalTitle") or "", *titles.values()]
                return max([fuzz.ratio(alias, str(name).casefold()) for alias in aliases for name in names if name] or [0])
            kitsu_items = sorted(kitsu_items, key=kitsu_score, reverse=True)
            kitsu_items = [item for item in kitsu_items if kitsu_score(item) >= 88]
            if kitsu_items:
                attrs = kitsu_items[0].get("attributes") or {}
                poster = attrs.get("posterImage") or {}
                cover = attrs.get("coverImage") or {}
                kitsu_poster = poster.get("original") or poster.get("large") or poster.get("medium")
                kitsu_cover = cover.get("original") or cover.get("large") or cover.get("small")
                add(kitsu_poster, "Official Poster", "kitsu")
                add(kitsu_cover, "Wide Anime Visual", "kitsu")
                if not poster_url and kitsu_poster:
                    poster_url = kitsu_poster
                if not banner_url and kitsu_cover:
                    banner_url = kitsu_cover
        except Exception:
            log.info("Kitsu fallback unavailable for %s", title, exc_info=True)

        if len(visuals) < 10:
            try:
                jikan_search = _visual_http_json("https://api.jikan.moe/v4/anime?" + urlencode({"q": title, "limit": 5}))
                jikan_items = jikan_search.get("data") or []
                if jikan_items:
                    def jikan_score(item):
                        names = [item.get("title"), item.get("title_english"), item.get("title_japanese"), *(item.get("titles") or [])]
                        return max([fuzz.ratio(alias, str(name.get("title") if isinstance(name, dict) else name).casefold()) for alias in aliases for name in names if name] or [0])
                    best = max(jikan_items, key=jikan_score)
                    mal_id = best.get("mal_id") if jikan_score(best) >= 88 else None
                    if mal_id:
                        pictures = _visual_http_json(f"https://api.jikan.moe/v4/anime/{int(mal_id)}/pictures").get("data") or []
                        for picture in pictures:
                            image = picture.get("webp") or picture.get("jpg") or {}
                            jikan_image = image.get("large_image_url") or image.get("image_url")
                            add(jikan_image, "Anime Key Visual", "jikan")
                            if not poster_url and jikan_image:
                                poster_url = jikan_image
            except Exception:
                log.info("Jikan fallback unavailable for %s", title, exc_info=True)


    # Save every verified asset even when a title has fewer than 10 source images.
    # A hard minimum here previously discarded otherwise valid TMDB posters/backdrops,
    # leaving the old low-resolution artwork in MongoDB and the UI placeholder visible.
    return {
        # Do not retain a previously mismatched poster/banner when no verified
        # provider result exists. Empty values let the UI use its neutral fallback.
        "poster_url": poster_url,
        "banner_url": banner_url,
        "logo_url": logo_url,
        "gallery": visuals[:40],
        "visual_count": len(visuals[:40]),
        "visual_target_met": len(visuals) >= 10,
        "visual_source": "+".join(source for source in ("tmdb", "kitsu", "jikan") if source in visual_sources) or "none",
        "tmdb_id": tmdb_id,
        "tmdb_media_type": tmdb_kind,
        "visuals_updated_at": datetime.now(timezone.utc),
    }


@health_app.post("/api/admin/catalog/<anime_id>/refresh-visuals")
def admin_catalog_refresh_visuals(anime_id):
    if not verify_catalog_admin():
        return jsonify({"error": "Owner authentication required"}), 403
    anime = web_catalog_collection.find_one({"anime_id": anime_id, "is_hub": {"$ne": True}})
    if not anime:
        return jsonify({"error": "Anime not found"}), 404
    try:
        assets = _refresh_anime_visual_assets(anime)
        web_catalog_collection.update_one({"anime_id": anime_id}, {"$set": assets})
        return jsonify({"ok": True, "anime_id": anime_id, "poster_url": assets["poster_url"],
                        "banner_url": assets["banner_url"], "logo_url": assets["logo_url"], "visual_count": len(assets["gallery"]), "gallery": assets["gallery"],
                        "source": assets["visual_source"], "tmdb_id": assets["tmdb_id"]})
    except ValueError as exc:
        return jsonify({"ok": False, "error": str(exc), "anime_id": anime_id}), 422
    except Exception as exc:
        log.exception("High-quality visual refresh failed for %s", anime_id)
        return jsonify({"ok": False, "error": "Image provider request failed", "detail": str(exc)[:240]}), 502


@health_app.put("/api/admin/catalog/<anime_id>/visuals")
def admin_catalog_visuals_update(anime_id):
    if not verify_catalog_admin():
        return jsonify({"error": "Owner authentication required"}), 403
    payload = request.get_json(silent=True) or {}
    raw_gallery = payload.get("gallery", [])
    if not isinstance(raw_gallery, list):
        return jsonify({"error": "gallery must be a list"}), 400
    visuals = []
    seen = set()
    for item in raw_gallery[:40]:
        if isinstance(item, str): item = {"url": item, "label": "Anime Visual"}
        if not isinstance(item, dict): continue
        url = str(item.get("url") or item.get("image_url") or "").strip()
        if not url.startswith(("https://", "http://")) or url in seen: continue
        seen.add(url)
        visuals.append({"url": url, "label": str(item.get("label") or "Anime Visual")[:120], "source": str(item.get("source") or "catalog-visual")[:80]})
    if len(visuals) < 10:
        return jsonify({"error": "At least 10 unique image URLs are required", "visual_count": len(visuals)}), 422
    result = web_catalog_collection.update_one(
        {"anime_id": anime_id, "is_hub": {"$ne": True}},
        {"$set": {"gallery": visuals, "visuals_updated_at": datetime.now(timezone.utc)}}
    )
    if not result.matched_count:
        return jsonify({"error": "Anime not found"}), 404
    return jsonify({"ok": True, "anime_id": anime_id, "visual_count": len(visuals)})


@health_app.get("/api/animes/<anime_id>/episodes")
def web_get_anime_episodes(anime_id):
    episode_deadline = time.monotonic() + 24

    def _episode_http_json(url, headers=None):
        remaining = episode_deadline - time.monotonic()
        if remaining <= 0.25:
            raise TimeoutError("Episode provider time budget exhausted")
        return _visual_http_json(url, headers, timeout=max(1, min(4, remaining)))

    anime = web_catalog_collection.find_one({"anime_id": anime_id, "is_hub": {"$ne": True}})
    if not anime:
        return jsonify({"error": "Anime not found"}), 404

    cached = anime.get("episode_seasons")
    cached_at = anime.get("episode_guide_updated_at")
    if isinstance(cached, list) and isinstance(cached_at, datetime) and anime.get("episode_stills_enriched_v3") is True:
        if cached_at.tzinfo is None:
            cached_at = cached_at.replace(tzinfo=timezone.utc)
        if (datetime.now(timezone.utc) - cached_at).total_seconds() < 30 * 86400:
            return jsonify({"ok": True, "anime_id": anime_id, "seasons": cached,
                            "message": anime.get("episode_guide_message", "")})

    try:
        web_episode_rate_limits_collection.create_index(
            "expires_at", expireAfterSeconds=0, name="web_episode_rate_limit_ttl"
        )
    except Exception:
        log.debug("Could not ensure episode rate-limit TTL index", exc_info=True)
    allowed, retry_after = check_web_episode_rate_limit()
    if not allowed:
        response = jsonify({"error": "Too many episode-guide requests. Please wait before retrying."})
        response.headers["Retry-After"] = str(retry_after)
        return response, 429

    api_key = (os.getenv("TMDB_API") or "").strip()
    if not api_key:
        return jsonify({"error": "Episode image provider is not configured"}), 503
    episode_lock_token = uuid.uuid4().hex
    if not _acquire_episode_lookup_lock(anime_id, episode_lock_token):
        response = jsonify({"error": "Episode guide is already being refreshed. Please retry shortly."})
        response.headers["Retry-After"] = "5"
        return response, 503
    # Another worker may have populated the cache while this request waited for the lock.
    anime = web_catalog_collection.find_one({"anime_id": anime_id, "is_hub": {"$ne": True}})
    cached = (anime or {}).get("episode_seasons")
    cached_at = (anime or {}).get("episode_guide_updated_at")
    if isinstance(cached, list) and isinstance(cached_at, datetime) and (anime or {}).get("episode_stills_enriched_v3") is True:
        if cached_at.tzinfo is None:
            cached_at = cached_at.replace(tzinfo=timezone.utc)
        if (datetime.now(timezone.utc) - cached_at).total_seconds() < 30 * 86400:
            web_episode_locks_collection.delete_one({"_id": anime_id, "token": episode_lock_token})
            return jsonify({"ok": True, "anime_id": anime_id, "seasons": cached,
                            "message": (anime or {}).get("episode_guide_message", "")})
    tmdb_headers = {"Authorization": "Bearer " + api_key} if api_key.startswith("eyJ") else {}
    tmdb_auth = {} if tmdb_headers else {"api_key": api_key}
    tmdb_id = anime.get("tmdb_id") if anime.get("tmdb_media_type") == "tv" else None

    try:
        if not tmdb_id:
            primary_title = str(anime.get("title") or "").strip()
            search_titles = list(dict.fromkeys(
                value for value in [primary_title, str(anime.get("anilist_query") or "").strip(),
                                    *(str(x).strip() for x in (anime.get("alt_titles") or []))]
                if value
            ))
            matches = []
            for search_title in search_titles[:3]:
                params = urlencode({**tmdb_auth, "query": search_title, "include_adult": "false"})
                result = _episode_http_json("https://api.themoviedb.org/3/search/tv?" + params, tmdb_headers)
                for item in result.get("results", [])[:10]:
                    names = [item.get("name"), item.get("original_name")]
                    score = max([fuzz.ratio(search_title.casefold(), str(name).casefold())
                                 for name in names if name] or [0])
                    if score >= 88 and 16 in (item.get("genre_ids") or []):
                        matches.append((score, float(item.get("popularity") or 0), item))
                if matches:
                    break
            if matches:
                matches.sort(key=lambda row: (row[0], row[1]), reverse=True)
                tmdb_id = matches[0][2].get("id")

        seasons = []
        message = ""
        if tmdb_id:
            details = _episode_http_json(
                "https://api.themoviedb.org/3/tv/" + str(int(tmdb_id)) + "?" + urlencode(tmdb_auth),
                tmdb_headers
            )
            for season_meta in details.get("seasons", [])[:10]:
                if time.monotonic() >= episode_deadline:
                    break
                season_no = int(season_meta.get("season_number") or 0)
                if season_no < 1:
                    continue
                season_data = _episode_http_json(
                    "https://api.themoviedb.org/3/tv/" + str(int(tmdb_id)) + "/season/" +
                    str(season_no) + "?" + urlencode(tmdb_auth),
                    tmdb_headers
                )
                episodes = []
                alternate_image_budget = 6
                for episode in (season_data.get("episodes") or [])[:100]:
                    episode_no = int(episode.get("episode_number") or 0)
                    if episode_no < 1:
                        continue
                    still_path = str(episode.get("still_path") or "").strip()
                    # Some TMDB episode records have no primary still_path even though
                    # alternate episode stills are available in the episode-images endpoint.
                    if not still_path and alternate_image_budget > 0 and time.monotonic() < episode_deadline:
                        alternate_image_budget -= 1
                        try:
                            image_params = urlencode({**tmdb_auth, "include_image_language": "en,null"})
                            image_data = _episode_http_json(
                                "https://api.themoviedb.org/3/tv/" + str(int(tmdb_id)) +
                                "/season/" + str(season_no) + "/episode/" + str(episode_no) +
                                "/images?" + image_params,
                                tmdb_headers
                            )
                            alternatives = image_data.get("stills") or []
                            if alternatives:
                                alternatives.sort(
                                    key=lambda item: (
                                        float(item.get("vote_average") or 0),
                                        int(item.get("width") or 0),
                                        int(item.get("height") or 0)
                                    ),
                                    reverse=True
                                )
                                still_path = str(alternatives[0].get("file_path") or "").strip()
                        except Exception:
                            log.debug(
                                "No alternate episode still returned by TMDB anime=%s S%sE%s",
                                anime_id, season_no, episode_no
                            )
                    episodes.append({
                        "episode_no": episode_no,
                        "title": str(episode.get("name") or ("Episode " + str(episode_no)))[:180],
                        "air_date": str(episode.get("air_date") or "")[:10],
                        "still_url": ("https://image.tmdb.org/t/p/w1280/" + still_path.lstrip("/")) if still_path else "",
                        "image_source": "TMDB" if still_path else "",
                    })
                if episodes:
                    seasons.append({
                        "season_no": season_no,
                        "label": str(season_meta.get("name") or ("Season " + str(season_no)))[:80],
                        "episodes": episodes,
                    })
            # Fill remaining gaps from TVmaze's episode-specific still archive.
            # Match the show title conservatively, then map by season + episode number.
            missing_stills = any(not episode.get("still_url") for season in seasons for episode in season.get("episodes", []))
            if missing_stills and tmdb_id:
                title_candidates = list(dict.fromkeys(
                    value for value in [str(anime.get("title") or "").strip(),
                                        str(anime.get("anilist_query") or "").strip(),
                                        *(str(x).strip() for x in (anime.get("alt_titles") or []))]
                    if value
                ))
                tvmaze_match = None
                for candidate in title_candidates[:3]:
                    try:
                        tvmaze_results = _episode_http_json(
                            "https://api.tvmaze.com/search/shows?" + urlencode({"q": candidate})
                        )
                    except Exception:
                        continue
                    ranked = []
                    for row in (tvmaze_results[:10] if isinstance(tvmaze_results, list) else []):
                        show = row.get("show") or {}
                        names = [show.get("name"), show.get("originalName")]
                        score = max([fuzz.ratio(candidate.casefold(), str(name).casefold())
                                     for name in names if name] or [0])
                        if score < 90 or not show.get("id"):
                            continue
                        anime_year = str(anime.get("year") or "")[:4]
                        show_year = str(show.get("premiered") or "")[:4]
                        if anime_year.isdigit() and show_year.isdigit() and abs(int(anime_year) - int(show_year)) > 3:
                            continue
                        ranked.append((score, show))
                    if ranked:
                        ranked.sort(key=lambda item: item[0], reverse=True)
                        tvmaze_match = ranked[0][1]
                        break
                if tvmaze_match:
                    try:
                        tvmaze_episodes = _episode_http_json(
                            "https://api.tvmaze.com/shows/" + str(int(tvmaze_match["id"])) + "/episodes?specials=0"
                        )
                        still_map = {}
                        for tv_episode in (tvmaze_episodes if isinstance(tvmaze_episodes, list) else []):
                            season_no = int(tv_episode.get("season") or 0)
                            episode_no = int(tv_episode.get("number") or 0)
                            image_data = tv_episode.get("image") or {}
                            still = str(image_data.get("original") or image_data.get("medium") or "").strip()
                            if season_no > 0 and episode_no > 0 and still.startswith("https://"):
                                still_map[(season_no, episode_no)] = still
                        for season in seasons:
                            season_no = int(season.get("season_no") or 0)
                            for episode in season.get("episodes", []):
                                if not episode.get("still_url"):
                                    episode["still_url"] = still_map.get((season_no, int(episode.get("episode_no") or 0)), "")
                    except Exception:
                        log.debug("TVmaze episode still fallback failed for anime=%s", anime_id, exc_info=True)
            if not seasons:
                message = "Episode stills are not available from the image providers for this title yet."
        else:
            message = "No verified animated TV match was found for episode metadata."

        # Last-resort episode still providers: Kitsu thumbnails and AniZip's
        # episode-specific TVDB image mappings. Search by title and require a
        # conservative match; never substitute posters or unrelated episode art.
        missing_stills = [
            (season, episode)
            for season in seasons
            for episode in (season.get("episodes") or [])
            if not episode.get("still_url")
        ]
        if missing_stills:
            def _episode_key(value):
                return re.sub(r"[^a-z0-9]+", "", str(value or "").casefold())

            def _kitsu_search(query):
                try:
                    params = urlencode({"filter[text]": query, "page[limit]": "10"})
                    data = _episode_http_json(
                        "https://kitsu.io/api/edge/anime?" + params,
                        {"Accept": "application/vnd.api+json"}
                    )
                    return data.get("data") or []
                except Exception:
                    log.debug("Kitsu title lookup failed for %s", anime_id, exc_info=True)
                    return []

            title_candidates = list(dict.fromkeys(
                value for value in [
                    str(anime.get("title") or "").strip(),
                    str(anime.get("anilist_query") or "").strip(),
                    *(str(x).strip() for x in (anime.get("alt_titles") or []))
                ] if value
            ))
            provider_cache = {}

            def _kitsu_candidate(query, expected_names, season_no):
                rows = _kitsu_search(query)
                best = None
                best_score = 0
                for row in rows:
                    attrs = row.get("attributes") or {}
                    names = [attrs.get("canonicalTitle")] + list((attrs.get("titles") or {}).values())
                    score = max(
                        [fuzz.ratio(_episode_key(expected), _episode_key(name))
                         for expected in expected_names if expected
                         for name in names if name] or [0]
                    )
                    if season_no > 1:
                        joined = " ".join(_episode_key(name) for name in names if name)
                        markers = (
                            f"season{season_no}", f"{season_no}ndseason",
                            f"{season_no}rdseason", f"{season_no}thseason",
                            f"part{season_no}"
                        )
                        if not any(marker in joined for marker in markers):
                            continue
                    if score > best_score:
                        best, best_score = row, score
                threshold = 84 if season_no == 1 else 68
                if best and best_score >= threshold:
                    return best
                return None

            for season in seasons[:3]:
                season_no = int(season.get("season_no") or 1)
                expected_names = title_candidates
                if season_no == 1:
                    search_queries = title_candidates[:3]
                else:
                    base_title = title_candidates[0] if title_candidates else str(anime.get("title") or "")
                    suffixes = [f"Season {season_no}"]
                    if season_no == 2:
                        suffixes.append("2nd Season")
                    elif season_no == 3:
                        suffixes.append("3rd Season")
                    else:
                        suffixes.append(f"{season_no}th Season")
                    suffixes.append(f"Part {season_no}")
                    search_queries = [base_title + " " + suffix for suffix in suffixes]

                candidate = None
                for query in search_queries[:2]:
                    expected = title_candidates if season_no == 1 else [query]
                    candidate = _kitsu_candidate(query, expected, season_no)
                    if candidate:
                        break
                # A sequel may be represented as another Kitsu entry, while a
                # multi-season show may keep every season under its base entry.
                if not candidate and season_no > 1:
                    candidate = _kitsu_candidate(
                        title_candidates[0] if title_candidates else str(anime.get("title") or ""),
                        title_candidates, 1
                    )
                if not candidate:
                    continue
                candidate_is_season_specific = season_no > 1
                if season_no > 1 and candidate:
                    attrs = candidate.get("attributes") or {}
                    names = [attrs.get("canonicalTitle")] + list((attrs.get("titles") or {}).values())
                    normalized_names = " ".join(_episode_key(name) for name in names if name)
                    markers = (
                        f"season{season_no}", f"{season_no}ndseason",
                        f"{season_no}rdseason", f"{season_no}thseason",
                        f"part{season_no}"
                    )
                    candidate_is_season_specific = any(marker in normalized_names for marker in markers)

                kitsu_id = str(candidate.get("id") or "").strip()
                if not kitsu_id:
                    continue
                if kitsu_id not in provider_cache:
                    az_map = {}
                    kitsu_by_number = {}
                    kitsu_by_season_number = {}
                    kitsu_by_date = {}
                    try:
                        ani_zip = _episode_http_json(
                            "https://api.ani.zip/mappings?kitsu_id=" + urlencode({"id": kitsu_id}).split("=", 1)[1]
                        )
                        for item in (ani_zip.get("episodes") or {}).values():
                            image_url = str(item.get("image") or "").strip()
                            if not image_url.startswith("https://"):
                                continue
                            episode_no = int(item.get("episodeNumber") or 0)
                            provider_season = int(item.get("seasonNumber") or 0)
                            air_date = str(item.get("airDate") or "")[:10]
                            if episode_no:
                                az_map[(provider_season, episode_no)] = image_url
                            if air_date:
                                kitsu_by_date[air_date] = image_url
                    except Exception:
                        log.debug("AniZip fallback failed for anime=%s kitsu_id=%s", anime_id, kitsu_id, exc_info=True)

                    # Kitsu itself sometimes has a thumbnail where the mapped
                    # TVDB image is absent. Read only as many pages as needed.
                    try:
                        next_url = (
                            "https://kitsu.io/api/edge/anime/" + kitsu_id +
                            "/episodes?page%5Blimit%5D=20&page%5Boffset%5D=0"
                        )
                        max_needed = max(
                            int(ep.get("episode_no") or 0)
                            for _, ep in missing_stills
                        )
                        pages = 0
                        while next_url and pages < 4:
                            page_data = _episode_http_json(
                                next_url, {"Accept": "application/vnd.api+json"}
                            )
                            rows = page_data.get("data") or []
                            for row in rows:
                                attrs = row.get("attributes") or {}
                                thumb = (attrs.get("thumbnail") or {}).get("original")
                                if not thumb or not str(thumb).startswith("https://"):
                                    continue
                                number = int(attrs.get("number") or 0)
                                air_date = str(attrs.get("airdate") or "")[:10]
                                if number:
                                    kitsu_by_number[number] = str(thumb)
                                    season_value = int(attrs.get("seasonNumber") or 0)
                                    if season_value:
                                        kitsu_by_season_number[(season_value, number)] = str(thumb)
                                if air_date:
                                    kitsu_by_date[air_date] = str(thumb)
                            next_url = (page_data.get("links") or {}).get("next")
                            pages += 1
                            if not rows:
                                break
                            if max_needed and max(
                                [int((row.get("attributes") or {}).get("number") or 0) for row in rows] or [0]
                            ) >= max_needed and not next_url:
                                break
                    except Exception:
                        log.debug("Kitsu episode thumbnails failed for anime=%s", anime_id, exc_info=True)

                    provider_cache[kitsu_id] = {
                        "ani_zip": az_map,
                        "kitsu_number": kitsu_by_number,
                        "kitsu_season_number": kitsu_by_season_number,
                        "by_date": kitsu_by_date,
                    }

                assets = provider_cache[kitsu_id]
                candidate = dict(candidate)
                candidate["season_specific"] = candidate_is_season_specific
                for episode in (season.get("episodes") or []):
                    if episode.get("still_url"):
                        continue
                    episode_no = int(episode.get("episode_no") or 0)
                    air_date = str(episode.get("air_date") or "")[:10]
                    still = ""
                    source = ""

                    # For standalone sequel entries, providers restart numbering
                    # at episode 1. For combined seasons, use their explicit
                    # season/episode mapping or the exact broadcast date.
                    if season_no == 1:
                        still = assets["ani_zip"].get((1, episode_no), "")
                    else:
                        still = assets["ani_zip"].get((season_no, episode_no), "")
                        if candidate.get("season_specific"):
                            still = still or assets["ani_zip"].get((1, episode_no), "")
                    if still:
                        source = "AniZip"
                    if not still and air_date:
                        still = assets["by_date"].get(air_date, "")
                        if still:
                            source = "AniZip/Kitsu"
                    if not still and episode_no:
                        still = assets["kitsu_season_number"].get((season_no, episode_no), "")
                        if not still and (season_no == 1 or candidate.get("season_specific")):
                            still = assets["kitsu_number"].get(episode_no, "")
                        if still:
                            source = "Kitsu"
                    if still:
                        episode["still_url"] = still
                        episode["image_source"] = source

        update = {
            "episode_seasons": seasons,
            "episode_guide_message": message,
            "episode_guide_updated_at": datetime.now(timezone.utc),
            "episode_stills_enriched": True,
            "episode_stills_enriched_v2": True,
            "episode_stills_enriched_v3": True,
        }
        if tmdb_id:
            update["tmdb_id"] = int(tmdb_id)
            update["tmdb_media_type"] = "tv"
        web_catalog_collection.update_one({"anime_id": anime_id}, {"$set": update})
        return jsonify({"ok": True, "anime_id": anime_id, "seasons": seasons, "message": message})
    except Exception:
        log.exception("Episode guide lookup failed for %s", anime_id)
        return jsonify({"error": "Episode guide provider request failed"}), 502
    finally:
        web_episode_locks_collection.delete_one({"_id": anime_id, "token": episode_lock_token})


@health_app.get("/api/animes")
def web_get_animes():
    query = (request.args.get("q") or "").strip()
    category = (request.args.get("category") or "").strip().lower()
    mongo_filter = {}
    if query:
        safe_query = re.escape(query[:80])
        mongo_filter["$or"] = [
            {"title": {"$regex": safe_query, "$options": "i"}},
            {"alt_titles": {"$regex": safe_query, "$options": "i"}},
        ]
    if category and category != "all":
        mongo_filter["categories"] = category
    try:
        page = max(1, min(100000, int(request.args.get("page", "1"))))
        page_size = max(1, min(200, int(request.args.get("limit", "100"))))
    except (TypeError, ValueError):
        return jsonify({"error": "page and limit must be valid positive integers"}), 400
    projection = {"_id": 0, "seasons.telegram_channel_id": 0, "seasons.chat_id": 0, "chat_id": 0}
    total = web_catalog_collection.count_documents(mongo_filter)
    cursor = web_catalog_collection.find(mongo_filter, projection).sort("title", 1).skip((page - 1) * page_size).limit(page_size)
    records = list(cursor)
    response = jsonify(records)
    response.headers["Cache-Control"] = "no-store"
    response.headers["X-Total-Count"] = str(total)
    response.headers["X-Page"] = str(page)
    response.headers["X-Page-Size"] = str(page_size)
    if page * page_size < total:
        response.headers["X-Next-Page"] = str(page + 1)
    return response


def _telegram_init_data_user_id(raw: str) -> str | None:
    if not raw:
        return None
    try:
        values = dict(parse_qsl(raw, keep_blank_values=True))
        supplied_hash = values.pop("hash", "")
        auth_date = int(values.get("auth_date", "0"))
        now = int(time.time())
        if not supplied_hash or auth_date > now + 60 or now - auth_date > 86400:
            return None
        check_string = "\n".join(f"{key}={value}" for key, value in sorted(values.items()))
        secret_key = hmac.new(b"WebAppData", BOT_TOKEN.encode(), hashlib.sha256).digest()
        calculated = hmac.new(secret_key, check_string.encode(), hashlib.sha256).hexdigest()
        if not hmac.compare_digest(calculated, supplied_hash):
            return None
        user_id = str(json.loads(values.get("user", "{}")).get("id", "")).strip()
        return user_id if user_id.isdigit() else None
    except Exception:
        return None


def check_web_episode_rate_limit(max_requests: int = 8) -> tuple[bool, int]:
    """Bound expensive uncached provider lookups per verified Mini App user or client IP."""
    telegram_user = _telegram_init_data_user_id(request.headers.get("X-Telegram-Init-Data", ""))
    client_ip = (request.headers.get("X-Real-IP") or request.remote_addr or "unknown").strip()[:128]
    identity = "telegram:" + telegram_user if telegram_user else "ip:" + client_ip
    now = time.time()
    window = int(now // 60)
    bucket_id = hashlib.sha256(f"{identity}:{window}".encode()).hexdigest()
    expires_at = datetime.fromtimestamp((window + 2) * 60, timezone.utc)
    try:
        web_episode_rate_limits_collection.update_one(
            {"_id": bucket_id}, {"$inc": {"count": 1}, "$setOnInsert": {"expires_at": expires_at}}, upsert=True
        )
    except DuplicateKeyError:
        web_episode_rate_limits_collection.update_one({"_id": bucket_id}, {"$inc": {"count": 1}}, upsert=False)
    count_doc = web_episode_rate_limits_collection.find_one({"_id": bucket_id}, {"count": 1})
    return int((count_doc or {}).get("count", 0)) <= max_requests, max(1, int((window + 1) * 60 - now))


def _acquire_episode_lookup_lock(anime_id: str, token: str) -> bool:
    now = datetime.now(timezone.utc)
    try:
        lock = web_episode_locks_collection.find_one_and_update(
            {"_id": anime_id, "$or": [{"lease_until": {"$lte": now}}, {"lease_until": {"$exists": False}}]},
            {"$set": {"token": token, "lease_until": now + timedelta(seconds=40)}},
            upsert=True,
            return_document=ReturnDocument.AFTER,
        )
        return bool(lock and lock.get("token") == token)
    except DuplicateKeyError:
        return False


def check_web_invite_rate_limit(max_requests: int = 30) -> tuple[bool, int]:
    telegram_user = _telegram_init_data_user_id(request.headers.get("X-Telegram-Init-Data", ""))
    client_ip = (request.headers.get("X-Real-IP") or request.remote_addr or "unknown").strip()[:128]
    identity = "telegram:" + telegram_user if telegram_user else "ip:" + client_ip
    now = time.time()
    window = int(now // 60)
    bucket_id = hashlib.sha256(f"{identity}:{window}".encode()).hexdigest()
    expires_at = datetime.fromtimestamp((window + 2) * 60, timezone.utc)
    try:
        web_invite_rate_limits_collection.update_one(
            {"_id": bucket_id}, {"$inc": {"count": 1}, "$setOnInsert": {"expires_at": expires_at}}, upsert=True
        )
    except DuplicateKeyError:
        web_invite_rate_limits_collection.update_one({"_id": bucket_id}, {"$inc": {"count": 1}}, upsert=False)
    count_doc = web_invite_rate_limits_collection.find_one({"_id": bucket_id}, {"count": 1})
    return int((count_doc or {}).get("count", 0)) <= max_requests, max(1, int((window + 1) * 60 - now))


@health_app.post("/api/get-channel-link")
def web_create_channel_link():
    payload = request.get_json(silent=True) or {}
    anime_id = str(payload.get("anime_id") or "").strip()
    log.info("Mini App invite request received: anime_id=%s", anime_id or "<missing>")
    try:
        season_no = int(payload.get("season_no", 1))
    except (TypeError, ValueError):
        return jsonify({"error": "Invalid season number"}), 400
    if not anime_id:
        return jsonify({"error": "Anime ID is required"}), 400

    try:
        web_invite_rate_limits_collection.create_index("expires_at", expireAfterSeconds=0, name="web_invite_rate_limit_ttl")
    except Exception:
        log.debug("Could not ensure invite rate-limit TTL index", exc_info=True)
    allowed, retry_after = check_web_invite_rate_limit()
    if not allowed:
        response = jsonify({"error": "Too many invite requests. Please wait before trying again.", "retry_after": retry_after})
        response.headers["Retry-After"] = str(retry_after)
        return response, 429

    anime = web_catalog_collection.find_one({"anime_id": anime_id})
    if not anime:
        log.warning("Mini App invite rejected: anime_id=%s reason=not_found", anime_id)
        return jsonify({"error": "Anime not found"}), 404
    season = next((item for item in anime.get("seasons", []) if int(item.get("season_no", 0)) == season_no), None)
    if not season or not season.get("telegram_channel_id"):
        log.warning("Mini App invite rejected: anime_id=%s season_no=%s reason=channel_not_configured", anime_id, season_no)
        return jsonify({"error": "Channel is not configured for this anime"}), 404

    # MongoDB rate limiting uses verified Mini App user IDs; browser fallback
    # is scoped by client IP.
    chat_id = int(season["telegram_channel_id"])
    try:
        # Public and private chats use the same normal single-use invite.
        # Do not call getChat or write chat_type on every tap: this added a
        # second Telegram round-trip and an unnecessary MongoDB write.
        # Telegram enforces the 60-second validity; our worker explicitly revokes
        # the invite at +65 seconds (and the expiry sweeper covers restarts).
        created_at_dt = datetime.now(timezone.utc)
        created_at = created_at_dt.timestamp()
        # Telegram requires an integer Unix timestamp; ceil prevents an early expiry.
        telegram_expires_at = math.ceil(created_at + 60)
        revoke_at = created_at + 65
        invite_payload = {"chat_id": chat_id, "name": f"Lexi_{anime_id[:15]}_S{season_no}"[:32], "expire_date": telegram_expires_at}
        # Use a single-use invite for both public and private channels so
        # Start Watching opens the channel directly instead of leaving users
        # waiting in a join-request approval flow.
        invite_payload["member_limit"] = 1
        invite = telegram_api_call("createChatInviteLink", invite_payload)
        invite_link = str(invite.get("invite_link") or "").strip()
        if not invite_link.startswith("https://t.me/"):
            raise RuntimeError("Telegram did not return a valid invite URL")
        link_record = web_active_links_collection.insert_one({
            "invite_link": invite_link,
            "chat_id": chat_id,
            "anime_id": anime_id,
            "season_no": season_no,
            "created_at": created_at_dt,
            "revoke_at": datetime.fromtimestamp(revoke_at, timezone.utc),
            "expires_at": datetime.fromtimestamp(revoke_at + 7 * 86400, timezone.utc),
        })
        try:
            from vercel.queue import send as vercel_queue_send
            asyncio.run(vercel_queue_send(
                "telegram-invite-revoke",
                {"link_id": str(link_record.inserted_id)},
                idempotency_key=f"revoke-invite-{link_record.inserted_id}",
                retention=timedelta(days=7),
                delay=timedelta(seconds=max(0, int(revoke_at - time.time()))),
            ))
        except Exception:
            log.exception("Durable invite revocation queue could not accept the job")
            revoke_web_invite(chat_id, invite_link)
            return jsonify({"error": "Invite scheduling is temporarily unavailable. Please retry."}), 503
        log.info(
            "Mini App invite generated: anime_id=%s season_no=%s elapsed_ms=%s",
            anime_id, season_no, int((time.time() - created_at) * 1000)
        )
        return jsonify({"invite_link": invite_link, "expires_in": 60, "revoke_after": 65})
    except Exception as exc:
        log.exception("Could not create Lexi Anime invite link for %s", anime_id)
        # Return a concise actionable reason to the Mini App without exposing secrets.
        return jsonify({
            "error": "Invite link could not be generated.",
            "detail": str(exc)[:240],
        }), 502

def run_health_server():
    health_app.run(host="0.0.0.0", port=int(os.getenv("PORT", "10000")), use_reloader=False)

def is_owner(user_id: int) -> bool:
    return str(user_id) in OWNER_IDS

def content_protection(chat_id: int) -> bool:
    # Owners' private chats remain unrestricted; all other bot deliveries are protected.
    return not is_owner(chat_id)

def is_private_chat(chat) -> bool:
    return bool(chat and chat.type == "private")

async def delete_command_message(message: Message):
    try:
        await bot.delete_message(chat_id=message.chat.id, message_id=message.message_id)
    except Exception:
        log.debug("Could not delete group management command")

def ui(value: str) -> str:
    # Italicize only plain text. Preserve every message that already contains formatting.
    if re.search(r"</?(?:b|strong|i|em|u|s|strike|code|pre|a|blockquote|tg-spoiler)(?:\s|>)", value, re.I):
        return value
    return f"<i>{value}</i>"

def small_caps(value: str) -> str:
    table = str.maketrans({
        "a":"ᴀ","b":"ʙ","c":"ᴄ","d":"ᴅ","e":"ᴇ","f":"ғ","g":"ɢ","h":"ʜ",
        "i":"ɪ","j":"ᴊ","k":"ᴋ","l":"ʟ","m":"ᴍ","n":"ɴ","o":"ᴏ","p":"ᴘ",
        "q":"ǫ","r":"ʀ","s":"s","t":"ᴛ","u":"ᴜ","v":"ᴠ","w":"ᴡ","x":"x",
        "y":"ʏ","z":"ᴢ"
    })
    return value.lower().translate(table)

def clean_query(value: str) -> str:
    value = value.casefold()
    value = re.sub(r"[^\w\s]", " ", value, flags=re.UNICODE)
    return " ".join(value.split())

def parse_names(value: str) -> list[str]:
    names, seen = [], set()
    for item in re.split(r"[,;\n]+", value):
        name = item.strip()
        normalized = clean_query(name)
        if normalized and normalized not in seen:
            names.append(name)
            seen.add(normalized)
    return names

def register_user(user_id: int):
    # Store new registrations individually; continue reading the legacy all_users record.
    users_collection.update_one(
        {"_id": f"user:{user_id}"},
        {"$set": {"active": True}},
        upsert=True,
    )

def migrate_legacy_users():
    legacy = users_collection.find_one({"_id": "all_users"}, {"id": 1}) or {}
    legacy_ids = [value for value in legacy.get("id", "").split(",") if value.isdigit()]
    for value in legacy_ids:
        users_collection.update_one(
            {"_id": f"user:{value}"},
            {"$setOnInsert": {"active": True}},
            upsert=True,
        )
    if legacy.get("id"):
        users_collection.update_one({"_id": "all_users"}, {"$unset": {"id": ""}})


def get_user_ids() -> list[int]:
    legacy = users_collection.find_one({"_id": "all_users"}, {"id": 1}) or {}
    ids = {int(value) for value in legacy.get("id", "").split(",") if value.isdigit()}
    active_docs = list(users_collection.find(
        {"_id": {"$regex": "^user:"}, "active": True}, {"_id": 1}
    ))
    inactive_docs = list(users_collection.find(
        {"_id": {"$regex": "^user:"}, "active": False}, {"_id": 1}
    ))
    ids.update(
        int(doc["_id"].split(":", 1)[1])
        for doc in active_docs
        if doc.get("_id", "").split(":")[-1].isdigit()
    )
    inactive = {
        int(doc["_id"].split(":", 1)[1])
        for doc in inactive_docs
        if doc.get("_id", "").split(":")[-1].isdigit()
    }
    return sorted(ids - inactive)

def deactivate_user(user_id: int):
    users_collection.update_one(
        {"_id": f"user:{user_id}"},
        {"$set": {"active": False}},
        upsert=True,
    )

# Cache the matching catalogue briefly: every message must not repeat a full
# MongoDB aggregation. The short TTL keeps owner edits visible quickly while
# avoiding a database round-trip for each search request.
_SEARCH_CATALOG_CACHE_TTL = 20.0
_search_catalog_cache_lock = threading.Lock()
_search_catalog_cache = {"expires_at": 0.0, "value": None}


def invalidate_search_catalog_cache():
    with _search_catalog_cache_lock:
        _search_catalog_cache["expires_at"] = 0.0
        _search_catalog_cache["value"] = None


def load_search_catalog() -> list[dict]:
    now = time.monotonic()
    with _search_catalog_cache_lock:
        cached = _search_catalog_cache["value"]
        if cached is not None and now < _search_catalog_cache["expires_at"]:
            return cached

        # One MongoDB aggregation fetches anime links and the shared custom-button config.
        catalog = list(anime_collection.aggregate([
            {"$lookup": {
                "from": "bot_settings",
                "pipeline": [
                    {"$match": {"_id": RESULT_BUTTONS_ID}},
                    {"$project": {
                        "_id": 0,
                        "fixed_button_text": 1,
                        "custom_enabled": 1,
                        "custom_button_text": 1,
                        "custom_button_url": 1,
                    }},
                ],
                "as": "_result_cfg",
            }},
            {"$set": {
                "_result_cfg": {
                    "$ifNull": [{"$arrayElemAt": ["$_result_cfg", 0]}, {}]
                }
            }},
            {"$project": {"key": 1, "id": 1, "link": 1, "_result_cfg": 1}},
        ]))
        _search_catalog_cache["value"] = catalog
        _search_catalog_cache["expires_at"] = time.monotonic() + _SEARCH_CATALOG_CACHE_TTL
        return catalog


def match_anime(query: str, catalog: list[dict]):
    """Match exact aliases first; use conservative fuzzy matching as a fallback.

    Partial-string and token-set scores are intentionally excluded: they can make
    unrelated titles (for example, "Ramparts of Ice" and "Ranma") look alike.
    """
    q = clean_query(query)
    if not q:
        return None

    q_words = [word for word in q.split() if len(word) >= 3]
    best_doc, best_score, best_coverage = None, -1, 0.0

    for doc in catalog:
        for alias in doc.get("key", "").split(","):
            candidate = clean_query(alias)
            if not candidate:
                continue
            if candidate == q:
                return doc

            c_words = [word for word in candidate.split() if len(word) >= 3]
            if not c_words or not q_words:
                continue

            matched_words = sum(
                1 for q_word in q_words
                if any(
                    q_word == c_word
                    or (min(len(q_word), len(c_word)) >= 4 and fuzz.ratio(q_word, c_word) >= 88)
                    for c_word in c_words
                )
            )
            coverage = matched_words / len(q_words)
            score = max(
                fuzz.WRatio(q, candidate),
                fuzz.ratio(q, candidate),
                fuzz.token_sort_ratio(q, candidate),
            )

            if len(q_words) == 1:
                if len(q_words[0]) < 4 or coverage < 1.0 or score < 90:
                    continue
            elif coverage < 0.67 or score < 82:
                continue

            if (coverage, score) > (best_coverage, best_score):
                best_doc, best_score, best_coverage = doc, score, coverage

    return best_doc


async def find_anime(query: str):
    catalog = await asyncio.to_thread(load_search_catalog)
    return match_anime(query, catalog)


async def find_animes(queries: list[str]) -> dict[str, dict | None]:
    # All alias duplicate checks share one database round trip off the event loop.
    catalog = await asyncio.to_thread(load_search_catalog)
    return {query: match_anime(query, catalog) for query in queries}

START_SETTINGS_ID = "start_message"
RESULT_BUTTONS_ID = "result_buttons"
DEFAULT_FIXED_BUTTON_TEXT = os.getenv("FIXED_BUTTON_TEXT", "· ᴡᴀᴛᴄʜ ɴᴏᴡ ·")

def get_result_button_settings() -> dict:
    saved = bot_settings_collection.find_one({"_id": RESULT_BUTTONS_ID}) or {}
    return {"fixed_button_text": DEFAULT_FIXED_BUTTON_TEXT, "custom_enabled": False,
            "custom_button_text": "", "custom_button_url": "", **saved}

def button_label_text(value: str) -> str:
    # Telegram inline keyboard labels are plain text and cannot render HTML.
    plain = unescape(str(value or ""))
    plain = re.sub(r"<[^>]*>", "", plain)
    return plain.strip()[:64]

def result_keyboard_for_anime(anime: dict) -> InlineKeyboardMarkup | None:
    cfg = anime.get("_result_cfg") or {}
    rows = []
    fixed_url = (anime.get("link") or "").strip()
    fixed_label = button_label_text(cfg.get("fixed_button_text") or DEFAULT_FIXED_BUTTON_TEXT)
    if fixed_label and re.fullmatch(r"https?://[^\s]+", fixed_url, re.I):
        rows.append([InlineKeyboardButton(text=fixed_label, url=fixed_url)])

    # The optional custom button is global and occupies its own second row.
    if cfg.get("custom_enabled"):
        custom_label = button_label_text(cfg.get("custom_button_text"))
        custom_url = (cfg.get("custom_button_url") or "").strip()
        if custom_label and re.fullmatch(r"https?://[^\s]+", custom_url, re.I):
            rows.append([InlineKeyboardButton(text=custom_label, url=custom_url)])
    return InlineKeyboardMarkup(inline_keyboard=rows) if rows else None

async def clear_owner_interaction_messages(session: dict, input_message: Message | None = None):
    chat_id = session.get("settings_chat_id") or (input_message.chat.id if input_message else None)
    ids = list(session.get("input_message_ids", [])) + list(session.get("prompt_message_ids", []))
    ids += [session.get("prompt_message_id"), session.get("last_input_message_id")]
    if input_message is not None:
        ids.append(input_message.message_id)
    for message_id in {x for x in ids if x}:
        try:
            await bot.delete_message(chat_id=chat_id, message_id=message_id)
        except Exception:
            log.debug("Could not delete owner interaction message")
    session["input_message_ids"], session["prompt_message_ids"] = [], []
    session.pop("prompt_message_id", None)
    session.pop("last_input_message_id", None)

async def edit_owner_panel(session: dict, text: str, reply_markup=None) -> Message:
    markup = reply_markup or InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
    ])
    return await bot.edit_message_text(
        chat_id=session["settings_chat_id"],
        message_id=session["settings_message_id"],
        text=ui(text),
        reply_markup=markup,
        link_preview_options={"is_disabled": True},
    )

async def send_owner_prompt(user_id: int, session: dict, text: str) -> Message:
    if session.get("settings_message_id"):
        return await edit_owner_panel(session, text)
    prompt = await bot.send_message(
        chat_id=session["settings_chat_id"], text=ui(text),
        protect_content=content_protection(session["settings_chat_id"]),
    )
    session["settings_message_id"] = prompt.message_id
    session.setdefault("prompt_message_ids", []).clear()
    await track_owner_ui(user_id, prompt, "panel")
    return prompt

async def delete_pending_data_post(session: dict):
    if session.get("committing"):
        return
    message_id = session.get("new_id")
    if not message_id:
        return
    session.pop("new_id", None)
    try:
        await bot.delete_message(chat_id=DATA_CHANNEL_ID, message_id=int(message_id))
    except Exception:
        log.debug("Could not delete cancelled temporary data-channel post")


async def clear_pending_for_panel(user_id: int, panel_message_id: int):
    session = pending.get(user_id)
    broadcast = pending_broadcast.get(user_id)
    pending_matches = bool(session and session.get("settings_message_id") == panel_message_id)
    broadcast_matches = bool(broadcast and broadcast.get("panel_message_id") == panel_message_id)
    if pending_matches or broadcast_matches:
        await cancel_owner_process(user_id)
DEFAULT_START = {
    "_id": START_SETTINGS_ID,
    "text": "<b><i>Welcome, {mention}!</i></b>\n<i>I'm {bot_name}, your anime search companion. Search an anime name to find it if it is available.</i>\n\n<i>Made for <a href=\"https://t.me/lexianime\">Lexi Anime</a> fans ✨</i>",
    "media_type": None, "media_file_id": None,
    **{f"button{i}_{field}": "" for i in range(1, 5) for field in ("text", "url")},
}
DEFAULT_CAPTION = DEFAULT_START["text"]
DEFAULT_START["caption_custom"] = False

def get_start_settings() -> dict:
    saved = bot_settings_collection.find_one({"_id": START_SETTINGS_ID}) or {}
    return {**DEFAULT_START, **saved}
async def render_start_text(template: str, user) -> str:
    global bot_profile
    if bot_profile is None:
        bot_profile = await bot.get_me()
    me = bot_profile
    user_name = escape(user.full_name if user else "there")
    user_id = user.id if user else 0
    mention = f'<a href="tg://user?id={user_id}">{user_name}</a>' if user_id else user_name
    bot_name = escape(me.full_name)
    anime = '<a href="https://t.me/lexianime">Lexi Anime</a>'
    for key, value in {
        "{bot_name}": bot_name, "{bot_mention}": bot_name,
        "{user_name}": user_name, "{mention}": mention, "{anime}": anime,
    }.items():
        template = template.replace(key, value)
    return template

def caption_variables_help() -> str:
    variables = ("{bot_name}", "{user_name}", "{mention}", "{anime}")
    return "<i>Available variables (tap to copy):</i>\n" + "\n".join(
        f"<code>{escape(item)}</code>" for item in variables
    )

def start_keyboard(cfg: dict) -> InlineKeyboardMarkup:
    rows = []
    for first, second in ((1, 2), (3, 4)):
        row = []
        for idx in (first, second):
            label = (cfg.get(f"button{idx}_text") or "").strip()
            url = (cfg.get(f"button{idx}_url") or "").strip()
            if label and re.fullmatch(r"https?://[^\s]+", url, re.I):
                row.append(InlineKeyboardButton(text=label[:64], url=url))
        if row:
            rows.append(row)
    if cfg.get("about_enabled", True):
        rows.append([InlineKeyboardButton(text=small_caps("about"), callback_data="start:about")])
    return InlineKeyboardMarkup(inline_keyboard=rows)

def start_settings_keyboard(cfg: dict) -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=small_caps("caption"), callback_data="startcfg:caption"),
         InlineKeyboardButton(text=small_caps("media"), callback_data="startcfg:media")],
        [InlineKeyboardButton(text=small_caps("buttons"), callback_data="startcfg:buttons"),
         InlineKeyboardButton(text=small_caps("about"), callback_data="startcfg:about_toggle")],
        [InlineKeyboardButton(text=small_caps("custom button"), callback_data="resultcfg:home")],
        [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="startcfg:settings_home")],
    ])

def start_buttons_keyboard(cfg: dict) -> InlineKeyboardMarkup:
    def button(idx: int) -> InlineKeyboardButton:
        enabled = bool((cfg.get(f"button{idx}_text") or "").strip() and (cfg.get(f"button{idx}_url") or "").strip())
        return InlineKeyboardButton(
            text=small_caps(f"{idx} {'ON ✅' if enabled else 'OFF ❌'}"),
            callback_data=f"startcfg:button:{idx}",
        )
    return InlineKeyboardMarkup(inline_keyboard=[
        [button(1), button(2)],
        [button(3), button(4)],
        [InlineKeyboardButton(text="❮❮ " + small_caps("back"), callback_data="startcfg:home")],
    ])

def start_buttons_text(cfg: dict) -> str:
    statuses = "\n".join(
        f"<i>Button {idx}: {'ON ✅' if cfg.get(f'button{idx}_text') and cfg.get(f'button{idx}_url') else 'OFF ❌'}</i>"
        for idx in range(1, 5)
    )
    return ui("<b><u>START BUTTONS</u></b>\n\n<i>Customize buttons shown with your start message.</i>\n\n" + statuses)

def result_buttons_text(cfg: dict) -> str:
    custom_state = "Enabled ✅" if cfg.get("custom_enabled") else "Disabled ❌"
    label = escape(button_label_text(cfg.get("fixed_button_text") or DEFAULT_FIXED_BUTTON_TEXT))
    return ("<b><u>BUTTONS</u></b>\n\n"
            "<i>Customize Results Post Button Using the buttons below.</i>\n\n"
            f"<i>Fixed Button: </i>{label}\n"
            f"<i>Custom Button: {custom_state}</i>")

def fixed_button_text(cfg: dict) -> str:
    label = escape(button_label_text(cfg.get("fixed_button_text") or DEFAULT_FIXED_BUTTON_TEXT))
    return ("<b><u>FIXED BUTTON</u></b>\n\n"
            "<i>Customize Fixed Button Label Text As You Want.</i>\n\n"
            f"<i>Current Text: {label}</i>")

def result_buttons_keyboard(cfg: dict) -> InlineKeyboardMarkup:
    custom_status = "custom button " + ("✅" if cfg.get("custom_enabled") else "❌")
    return InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=small_caps("fixed button"), callback_data="resultcfg:fixed"),
         InlineKeyboardButton(text=small_caps(custom_status), callback_data="resultcfg:custom_toggle")],
        [InlineKeyboardButton(text="❮❮ " + small_caps("back"), callback_data="resultcfg:back")],
    ])

def fixed_button_keyboard() -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=small_caps("edit"), callback_data="resultcfg:fixed_edit"),
         InlineKeyboardButton(text=small_caps("see"), callback_data="resultcfg:fixed_see")],
        [InlineKeyboardButton(text=small_caps("default"), callback_data="resultcfg:fixed_default")],
        [InlineKeyboardButton(text="❮❮ " + small_caps("back"), callback_data="resultcfg:home")],
    ])

def bot_mention_text() -> str:
    # bot_profile is populated during startup before owner settings can be opened.
    if bot_profile and bot_profile.username:
        return f'<a href="tg://resolve?domain={escape(bot_profile.username)}">{escape(bot_profile.full_name)}</a>'
    return escape(bot_profile.full_name) if bot_profile else "Bot"


def settings_home_text() -> str:
    return ("<b><u>SETTINGS</u></b>\n\n"
            f"<i>✰ Name: {bot_mention_text()}</i>\n\n"
            "<i>Access/Manage Bot using the following options below.</i>")
def settings_home_keyboard() -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text="✚ " + small_caps("add"), callback_data="settings:add"),
         InlineKeyboardButton(text=small_caps("added"), callback_data="settings:show")],
        [InlineKeyboardButton(text=small_caps("start"), callback_data="settings:start"),
         InlineKeyboardButton(text=small_caps("buttons"), callback_data="settings:results")],
        [InlineKeyboardButton(text=small_caps("broadcast"), callback_data="settings:broadcast"),
         InlineKeyboardButton(text=small_caps("p-broadcast"), callback_data="settings:pbroadcast")],
    ])

def start_settings_text(cfg: dict) -> str:
    caption_state = "Added ✅" if cfg.get("caption_custom") else "Default ✨"
    media_state = "Added ✅" if cfg.get("media_type") and cfg.get("media_file_id") else "None ❌"
    about_state = "Enabled ✅" if cfg.get("about_enabled", True) else "Disabled ❌"
    return ("<b><u>SETTINGS</u></b>\n\n"
            "<i>Customize start message using the following options below.</i>\n\n"
            f"<i>Caption: {caption_state}</i>\n"
            f"<i>Media: {media_state}</i>\n"
            f"<i>About: {about_state}</i>")
def caption_settings_keyboard(has_caption: bool) -> InlineKeyboardMarkup:
    rows = [[
        InlineKeyboardButton(
            text=small_caps("edit") if has_caption else "✚ " + small_caps("add"),
            callback_data="startcfg:caption_edit",
        ),
        InlineKeyboardButton(text=small_caps("show"), callback_data="startcfg:caption_show"),
    ]]
    rows.extend([
        [InlineKeyboardButton(text=small_caps("default"), callback_data="startcfg:caption_default")],
        [InlineKeyboardButton(text="❮❮ " + small_caps("back"), callback_data="startcfg:home")],
    ])
    return InlineKeyboardMarkup(inline_keyboard=rows)

def media_settings_keyboard(has_media: bool) -> InlineKeyboardMarkup:
    if has_media:
        rows = [[
            InlineKeyboardButton(text=small_caps("edit"), callback_data="startcfg:media_edit"),
            InlineKeyboardButton(text=small_caps("remove"), callback_data="startcfg:media_remove"),
        ]]
    else:
        rows = [[InlineKeyboardButton(text="✚ " + small_caps("add"), callback_data="startcfg:media_edit")]]
    rows.append([InlineKeyboardButton(text="❮❮ " + small_caps("back"), callback_data="startcfg:home")])
    return InlineKeyboardMarkup(inline_keyboard=rows)

async def send_start_page(message: Message):
    cfg = await asyncio.to_thread(get_start_settings)
    body = await render_start_text(cfg.get("text") or DEFAULT_START["text"], message.from_user)
    markup = start_keyboard(cfg)
    media_type, media_id = cfg.get("media_type"), cfg.get("media_file_id")
    if media_type == "photo" and media_id:
        return await bot.send_photo(
            chat_id=message.chat.id, photo=media_id, caption=body,
            reply_markup=markup, parse_mode=ParseMode.HTML,
            protect_content=content_protection(message.chat.id),
        )
    elif media_type == "animation" and media_id:
        return await bot.send_animation(
            chat_id=message.chat.id, animation=media_id, caption=body,
            reply_markup=markup, parse_mode=ParseMode.HTML,
            protect_content=content_protection(message.chat.id),
        )
    return await bot.send_message(
        chat_id=message.chat.id, text=body, reply_markup=markup, parse_mode=ParseMode.HTML,
        link_preview_options={"is_disabled": True},
        protect_content=content_protection(message.chat.id),
    )



class PersistentSessionMap(dict):
    """Per-owner interaction sessions survive stateless webhook invocations."""
    def __init__(self, namespace: str):
        super().__init__()
        self.namespace = namespace
        try:
            owner_sessions_collection.create_index(
                "expires_at", expireAfterSeconds=0, name="owner_sessions_expiry_ttl"
            )
        except Exception:
            log.debug("Could not ensure owner-session TTL index", exc_info=True)

    def _doc_id(self, key):
        return f"{self.namespace}:{key}"

    def _restore(self, data):
        value = dict(data or {})
        if self.namespace == "share" and isinstance(value.get("request_ids"), list):
            value["request_ids"] = set(value["request_ids"])
        return value

    def _clean(self, value):
        if isinstance(value, dict):
            return {str(k): self._clean(v) for k, v in value.items()
                    if k != "task" and not isinstance(v, asyncio.Task)}
        if isinstance(value, (list, tuple, set)):
            return [self._clean(v) for v in value]
        if value is None or isinstance(value, (str, int, float, bool, datetime)):
            return value
        return None

    def _save(self, key, value):
        now = datetime.now(timezone.utc)
        expires_at = value.get("expires_at")
        if not isinstance(expires_at, datetime):
            expires_at = now + timedelta(hours=24)
            value["expires_at"] = expires_at
        owner_sessions_collection.update_one(
            {"_id": self._doc_id(key)},
            {"$set": {"data": self._clean(value), "expires_at": expires_at, "updated_at": now}},
            upsert=True,
        )

    def __getitem__(self, key):
        if not dict.__contains__(self, key):
            doc = owner_sessions_collection.find_one({"_id": self._doc_id(key)})
            if not doc:
                raise KeyError(key)
            dict.__setitem__(self, key, self._restore(doc.get("data")))
        value = dict.__getitem__(self, key)
        expires_at = value.get("expires_at")
        if isinstance(expires_at, datetime):
            if expires_at.tzinfo is None:
                expires_at = expires_at.replace(tzinfo=timezone.utc)
            if expires_at <= datetime.now(timezone.utc):
                dict.pop(self, key, None)
                owner_sessions_collection.delete_one({"_id": self._doc_id(key)})
                raise KeyError(key)
        return value

    def __contains__(self, key):
        if not dict.__contains__(self, key):
            doc = owner_sessions_collection.find_one({"_id": self._doc_id(key)})
            if not doc:
                return False
            dict.__setitem__(self, key, self._restore(doc.get("data")))
        try:
            self[key]
            return True
        except KeyError:
            return False

    def get(self, key, default=None):
        return self[key] if key in self else default

    def setdefault(self, key, default=None):
        if key in self:
            return self[key]
        value = {} if default is None else default
        self[key] = value
        return value

    def __setitem__(self, key, value):
        dict.__setitem__(self, key, value)
        self._save(key, value)

    def pop(self, key, default=None):
        try:
            value = self[key]
        except KeyError:
            return default
        dict.pop(self, key, None)
        owner_sessions_collection.delete_one({"_id": self._doc_id(key)})
        return value

    def clear_key(self, key):
        dict.pop(self, key, None)

    def flush_key(self, key):
        if dict.__contains__(self, key):
            self._save(key, dict.__getitem__(self, key))


pending: dict[int, dict] = PersistentSessionMap("pending")
pending_broadcast: dict[int, dict] = PersistentSessionMap("broadcast")
pending_share: dict[int, dict] = PersistentSessionMap("share")
owner_ui_state: dict[int, dict] = PersistentSessionMap("ui")

_owner_session_locks: dict[int, asyncio.Lock] = {}


def _update_owner_id(event) -> int | None:
    for field in ("message", "edited_message", "callback_query", "chat_member",
                  "chat_join_request", "my_chat_member", "inline_query", "chosen_inline_result"):
        item = getattr(event, field, None)
        user = getattr(item, "from_user", None) if item else None
        if user and getattr(user, "id", None):
            return int(user.id)
    return None


async def persist_owner_sessions_middleware(handler, event, data):
    user_id = _update_owner_id(event)
    if user_id is None:
        return await handler(event, data)
    lock = _owner_session_locks.setdefault(user_id, asyncio.Lock())
    async with lock:
        for store in (pending, pending_broadcast, pending_share, owner_ui_state):
            store.clear_key(user_id)
        try:
            return await handler(event, data)
        finally:
            for store in (pending, pending_broadcast, pending_share, owner_ui_state):
                await asyncio.to_thread(store.flush_key, user_id)


dp.update.outer_middleware.register(persist_owner_sessions_middleware)

async def cancel_broadcast_wait(user_id: int, notify: bool = False):
    session = pending_broadcast.pop(user_id, None)
    if session:
        task = session.get("task")
        if task and task is not asyncio.current_task():
            task.cancel()
        if notify and session.get("panel_message_id"):
            try:
                await bot.edit_message_text(
                    chat_id=session["chat_id"],
                    message_id=session["panel_message_id"],
                    text=ui("❌ Broadcast cancelled."),
                    reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                        [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
                    ]),
                    link_preview_options={"is_disabled": True},
                )
            except Exception:
                log.debug("Could not update cancelled broadcast panel")

async def cancel_owner_process(user_id: int, notify_broadcast: bool = False):
    session = pending.pop(user_id, None)
    if session:
        await delete_pending_data_post(session)
        await clear_owner_interaction_messages(session)
    await cancel_broadcast_wait(user_id, notify=notify_broadcast)

async def begin_owner_command(user_id: int):
    session = pending.get(user_id)
    await cancel_owner_process(user_id)
    return session

async def finish_owner_command(user_id: int, previous_session: dict | None, keep: tuple[int, int]):
    if previous_session:
        await clear_owner_interaction_messages(previous_session)
    await cleanup_owner_ui(user_id, keep=keep)

async def track_owner_ui(user_id: int, message: Message, kind: str = "prompt"):
    state = owner_ui_state.setdefault(user_id, {"prompts": [], "panels": []})
    ref = {"chat_id": message.chat.id, "message_id": message.message_id}
    doc_id = str(user_id)
    saved = await asyncio.to_thread(owner_ui_collection.find_one, {"_id": doc_id}) or {}
    if kind == "panel":
        previous = saved.get("panel")
        stale = list(saved.get("previous_panels", []))
        if previous and previous != ref and previous not in stale:
            stale.append(previous)
        await asyncio.to_thread(
            owner_ui_collection.update_one,
            {"_id": doc_id},
            {"$set": {"panel": ref, "previous_panels": stale}},
            upsert=True,
        )
        state["panels"] = [(message.chat.id, message.message_id)]
    else:
        prompts = list(saved.get("prompts", []))
        if ref not in prompts:
            prompts.append(ref)
        await asyncio.to_thread(
            owner_ui_collection.update_one,
            {"_id": doc_id},
            {"$set": {"prompts": prompts}},
            upsert=True,
        )
        state["prompts"] = [(item["chat_id"], item["message_id"]) for item in prompts]


async def open_owner_panel(
    user_id: int,
    chat_id: int,
    text: str,
    reply_markup=None,
    reply_to_message_id: int | None = None,
    force_new: bool = False,
) -> Message:
    state = owner_ui_state.setdefault(user_id, {"prompts": [], "panels": []})
    saved = await asyncio.to_thread(owner_ui_collection.find_one, {"_id": str(user_id)}) or {}
    panel_ref = saved.get("panel")
    if not panel_ref and state.get("panels"):
        old_chat_id, old_message_id = state["panels"][-1]
        panel_ref = {"chat_id": old_chat_id, "message_id": old_message_id}
    if not force_new and reply_to_message_id is None and panel_ref and panel_ref.get("chat_id") == chat_id:
        try:
            panel = await bot.edit_message_text(
                chat_id=chat_id,
                message_id=panel_ref["message_id"],
                text=text,
                reply_markup=reply_markup,
                link_preview_options={"is_disabled": True},
            )
            await track_owner_ui(user_id, panel, "panel")
            return panel
        except Exception:
            log.debug("Could not edit the current owner panel; creating a fresh one")
    send_kwargs = {
        "chat_id": chat_id,
        "text": text,
        "reply_markup": reply_markup,
        "link_preview_options": {"is_disabled": True},
        "protect_content": content_protection(chat_id),
    }
    if reply_to_message_id is not None:
        send_kwargs["reply_parameters"] = ReplyParameters(
            message_id=reply_to_message_id,
            allow_sending_without_reply=True,
        )
    panel = await bot.send_message(**send_kwargs)
    await track_owner_ui(user_id, panel, "panel")
    return panel

async def cleanup_owner_ui(user_id: int, keep: tuple[int, int] | None = None):
    state = owner_ui_state.setdefault(user_id, {"prompts": [], "panels": []})
    saved = await asyncio.to_thread(owner_ui_collection.find_one, {"_id": str(user_id)}) or {}
    refs = []
    refs.extend(saved.get("prompts", []))
    refs.extend(saved.get("previous_panels", []))
    if saved.get("panel"):
        refs.append(saved["panel"])
    refs.extend(
        {"chat_id": chat_id, "message_id": message_id}
        for chat_id, message_id in state.get("prompts", []) + state.get("panels", [])
    )
    unique, seen = [], set()
    for ref in refs:
        key = (ref.get("chat_id"), ref.get("message_id"))
        if key[0] is not None and key[1] is not None and key not in seen:
            seen.add(key)
            unique.append(ref)

    failed_prompts, failed_panels = [], []
    kept_panel = None
    saved_prompts = saved.get("prompts", [])
    for ref in unique:
        key = (ref["chat_id"], ref["message_id"])
        if keep == key:
            kept_panel = ref
            continue
        try:
            await bot.delete_message(chat_id=key[0], message_id=key[1])
        except Exception:
            log.debug("Could not delete previous owner prompt/panel")
            (failed_prompts if ref in saved_prompts else failed_panels).append(ref)

    await asyncio.to_thread(
        owner_ui_collection.update_one,
        {"_id": str(user_id)},
        {"$set": {
            "panel": kept_panel,
            "prompts": failed_prompts,
            "previous_panels": failed_panels,
        }},
        upsert=True,
    )
    state["prompts"] = [(item["chat_id"], item["message_id"]) for item in failed_prompts]
    state["panels"] = [(kept_panel["chat_id"], kept_panel["message_id"])] if kept_panel else []

async def start_broadcast_wait(user_id: int, chat_id: int, pin: bool, panel_message_id: int):
    await cancel_owner_process(user_id)
    session = {"chat_id": chat_id, "pin": pin, "panel_message_id": panel_message_id,
               "expires_at": datetime.now(timezone.utc) + timedelta(seconds=30)}
    pending_broadcast[user_id] = session

    async def expire():
        try:
            await asyncio.sleep(30)
            current_session = pending_broadcast.get(user_id)
            if not current_session or current_session.get("panel_message_id") == panel_message_id:
                pending_broadcast.pop(user_id, None)
                try:
                    await bot.edit_message_text(
                        chat_id=chat_id,
                        message_id=panel_message_id,
                        text=ui("❌ Broadcast cancelled due to 30 seconds of inactivity."),
                        reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                            [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
                        ]),
                        link_preview_options={"is_disabled": True},
                    )
                except Exception:
                    log.debug("Could not update expired broadcast panel")
        except asyncio.CancelledError:
            pass

    session["task"] = asyncio.create_task(expire())

async def ensure_canonical_fixed_buttons():
    migration_id = "canonical_fixed_buttons_migrated"
    migration = await asyncio.to_thread(bot_settings_collection.find_one, {"_id": migration_id})
    if migration and migration.get("done"):
        return

    docs = await asyncio.to_thread(
        lambda: list(anime_collection.find({}, {"id": 1, "link": 1}))
    )
    cfg = await asyncio.to_thread(get_result_button_settings)
    label = button_label_text(cfg.get("fixed_button_text") or DEFAULT_FIXED_BUTTON_TEXT)
    failed = False
    for doc in docs:
        url = (doc.get("link") or "").strip()
        if not url or not re.fullmatch(r"https?://[^\s]+", url, re.I):
            continue
        try:
            await bot.edit_message_reply_markup(
                chat_id=DATA_CHANNEL_ID,
                message_id=int(doc["id"]),
                reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                    [InlineKeyboardButton(text=label, url=url)]
                ]),
            )
        except Exception:
            failed = True
            log.warning("Could not migrate fixed button on data-channel post %s", doc.get("id"), exc_info=True)

    if not failed:
        await asyncio.to_thread(
            bot_settings_collection.update_one,
            {"_id": migration_id},
            {"$set": {"done": True}},
            upsert=True,
        )


async def deliver_saved(chat_id: int, anime: dict, reply_to: Message | None = None):
    # One Telegram copy request attaches the anime's fixed link and optional custom button.
    kwargs = {
        "chat_id": chat_id,
        "from_chat_id": DATA_CHANNEL_ID,
        "message_id": int(anime["id"]),
        "protect_content": content_protection(chat_id),
    }
    keyboard = result_keyboard_for_anime(anime)
    if keyboard is not None:
        kwargs["reply_markup"] = keyboard
    if reply_to is not None:
        kwargs["reply_parameters"] = ReplyParameters(
            message_id=reply_to.message_id,
            allow_sending_without_reply=True,
        )
    return await bot.copy_message(**kwargs)

def anime_list_markup(docs: list[dict], page: int) -> InlineKeyboardMarkup:
    start = page * 10
    rows = [[InlineKeyboardButton(
        text=small_caps(doc.get("key", "anime").split(",")[0].strip())[:64],
        callback_data=f"anime:{doc['id']}:{page}",
    )] for doc in docs[start:start + 10]]
    nav = []
    if page > 0:
        nav.append(InlineKeyboardButton(text=small_caps("previous"), callback_data=f"page:{page-1}"))
    if start + 10 < len(docs):
        nav.append(InlineKeyboardButton(text=small_caps("next"), callback_data=f"page:{page+1}"))
    if nav:
        rows.append(nav)
    rows.append([InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")])
    return InlineKeyboardMarkup(inline_keyboard=rows)

@dp.message(CommandStart())
async def start_handler(message: Message):
    if not is_private_chat(message.chat):
        return
    owner_id = message.from_user.id if (
        message.from_user and is_owner(message.from_user.id) and is_private_chat(message.chat)
    ) else None
    previous_session = None
    if message.from_user:
        if owner_id is not None:
            previous_session = await begin_owner_command(owner_id)
        elif not is_owner(message.from_user.id):
            await cancel_broadcast_wait(message.from_user.id, notify=True)
        if is_private_chat(message.chat):
            await asyncio.to_thread(register_user, message.from_user.id)
    panel = await send_start_page(message)
    if owner_id is not None:
        await track_owner_ui(owner_id, panel, "panel")
        await finish_owner_command(owner_id, previous_session, (panel.chat.id, panel.message_id))
        try:
            await bot.delete_message(chat_id=message.chat.id, message_id=message.message_id)
        except Exception:
            log.debug("Could not delete /start request")

def _original_asset_url(asset_url: str) -> str:
    """Unwrap wsrv.nl proxies so exports download the original provider image."""
    value = str(asset_url or "").strip()
    if not value:
        return ""
    parsed = urlparse(value)
    if parsed.netloc.lower().endswith("wsrv.nl"):
        wrapped = parse_qs(parsed.query).get("url", [""])[0]
        if wrapped:
            value = unquote(wrapped)
    return value


def _download_asset_as_jpeg(asset_url: str) -> bytes:
    """Download an image at source quality and encode a real JPEG file."""
    from PIL import Image
    source_url = _original_asset_url(asset_url)
    if not source_url.startswith(("https://", "http://")):
        raise ValueError("Unsupported image URL")
    req = urllib.request.Request(source_url, headers={"User-Agent": "LexiAnimeAssetExporter/1.0"})
    with urllib.request.urlopen(req, timeout=30) as response:
        raw = response.read(30 * 1024 * 1024 + 1)
    if len(raw) > 30 * 1024 * 1024:
        raise ValueError("Image exceeds 30 MB export limit")
    with Image.open(io.BytesIO(raw)) as image:
        if image.mode not in ("RGB", "L"):
            if "A" in image.getbands():
                background = Image.new("RGB", image.size, "white")
                background.paste(image.convert("RGBA"), mask=image.convert("RGBA").getchannel("A"))
                image = background
            else:
                image = image.convert("RGB")
        elif image.mode == "L":
            image = image.convert("RGB")
        output = io.BytesIO()
        image.save(output, format="JPEG", quality=100, subsampling=0, optimize=False)
        return output.getvalue()


@dp.message(Command("refreshassets"))
async def refresh_assets_handler(message: Message):
    if not is_private_chat(message.chat) or not message.from_user or not is_owner(message.from_user.id):
        return
    status = await message.answer("Starting title-verified artwork refresh for the anime catalogue. This may take several minutes.")
    records = await asyncio.to_thread(lambda: list(web_catalog_collection.find(
        {"is_hub": {"$ne": True}}, {"_id": 0, "anime_id": 1, "title": 1, "anilist_query": 1, "alt_titles": 1, "year": 1}
    ).sort("title", 1)))
    updated = 0
    failed = []
    under_target = []
    for index, anime in enumerate(records, start=1):
        anime_id = str(anime.get("anime_id") or "")
        try:
            assets = await asyncio.to_thread(_refresh_anime_visual_assets, anime)
            await asyncio.to_thread(web_catalog_collection.update_one, {"anime_id": anime_id}, {"$set": assets})
            updated += 1
            if len(assets.get("gallery") or []) < 10:
                under_target.append(f"{anime.get('title', anime_id)} ({len(assets.get('gallery') or [])})")
        except Exception as exc:
            failed.append(f"{anime.get('title', anime_id)}: {str(exc)[:100]}")
            log.exception("Artwork refresh failed for %s", anime_id)
        if index % 5 == 0 or index == len(records):
            try:
                await status.edit_text(f"Artwork refresh: {index}/{len(records)} checked · {updated} updated · {len(failed)} failed")
            except Exception:
                pass
        await asyncio.sleep(0.35)
    summary = f"Artwork refresh finished: {updated}/{len(records)} updated; {len(failed)} failed; {len(under_target)} still have fewer than 10 verified images."
    if under_target:
        summary += "\nBelow 10: " + "; ".join(under_target[:25])
    if failed:
        summary += "\nFailed: " + "; ".join(failed[:15])
    await status.edit_text(summary[:4000])


@dp.message(Command("exportposters"))
async def export_posters_handler(message: Message):
    """Export each unique catalogue poster exactly once across sequential, size-limited ZIP parts."""
    global _poster_export_running
    if not is_private_chat(message.chat) or not message.from_user or not is_owner(message.from_user.id):
        return
    if _poster_export_running:
        await message.answer("Poster export is already running. Please wait for it to finish before starting another one.")
        return

    _poster_export_running = True
    status = None
    bundle = None
    sent_parts = 0
    downloaded = 0
    duplicates = 0
    skipped = []
    processed = 0
    try:
        status = await message.answer("Poster export starting. Preparing separate ZIP parts (maximum 45 MiB each).")
        records = await asyncio.to_thread(lambda: list(web_catalog_collection.find(
            {"is_hub": {"$ne": True}},
            {"_id": 0, "anime_id": 1, "title": 1, "poster_url": 1}
        ).sort("title", 1)))
        total = len(records)
        if not records:
            await status.edit_text("Poster export: 00/00. No catalogue posters were found.")
            return

        # 45 MiB stays safely below Telegram's 50 MB document upload ceiling.
        part_limit = 45 * 1024 * 1024
        max_part_size = 49 * 1024 * 1024
        archive = io.BytesIO()
        bundle = zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_STORED)
        part_files = 0
        part_number = 0
        seen_urls = set()
        seen_hashes = set()
        used_names = set()

        def download_original_poster(asset_url):
            from PIL import Image
            source_url = _original_asset_url(str(asset_url or "").strip())
            if not source_url.startswith(("https://", "http://")):
                raise ValueError("Unsupported poster URL")
            source_url = re.sub(r"(/t/p/)(?:w[0-9]+|h[0-9]+|original)(/)", r"\1original\2", source_url)
            request = urllib.request.Request(
                source_url,
                headers={"User-Agent": "LexiAnimePosterExporter/1.0", "Accept": "image/*"}
            )
            with urllib.request.urlopen(request, timeout=25) as response:
                raw = response.read(30 * 1024 * 1024 + 1)
                content_type = (response.headers.get("Content-Type") or "").split(";", 1)[0].lower()
            if len(raw) > 30 * 1024 * 1024:
                raise ValueError("Poster exceeds 30 MiB")
            if not raw or not content_type.startswith("image/"):
                raise ValueError("URL did not return an image")
            with Image.open(io.BytesIO(raw)) as image:
                image.verify()
                image_format = (image.format or "").upper()
            extensions = {
                "JPEG": ".jpg", "JPG": ".jpg", "PNG": ".png", "WEBP": ".webp",
                "GIF": ".gif", "AVIF": ".avif", "BMP": ".bmp", "TIFF": ".tiff"
            }
            extension = extensions.get(image_format) or {
                "image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp",
                "image/gif": ".gif", "image/avif": ".avif", "image/bmp": ".bmp",
                "image/tiff": ".tiff"
            }.get(content_type)
            if not extension:
                raise ValueError("Unsupported image format")
            return source_url, raw, extension

        async def send_current_part():
            nonlocal archive, bundle, part_files, part_number, sent_parts
            if not part_files:
                return
            bundle.close()
            part_size = archive.getbuffer().nbytes
            if part_size > max_part_size:
                raise RuntimeError(
                    f"ZIP part would be too large ({part_size / (1024 * 1024):.1f} MiB); refusing upload"
                )
            part_number += 1
            await bot.send_document(
                chat_id=message.chat.id,
                document=BufferedInputFile(
                    archive.getvalue(),
                    filename=f"Anime_Catalogue_Posters_Part_{part_number:02d}.zip"
                ),
                caption=f"Catalogue posters · Part {part_number} · {part_size / (1024 * 1024):.1f} MiB"
            )
            sent_parts += 1
            await asyncio.sleep(0.4)
            # Release the previous part immediately; never retain all ZIPs in RAM.
            archive = io.BytesIO()
            bundle = zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_STORED)
            part_files = 0

        for index, anime in enumerate(records, start=1):
            title = str(anime.get("title") or anime.get("anime_id") or f"Anime_{index}")
            poster_url = str(anime.get("poster_url") or "").strip()
            try:
                if not poster_url:
                    raise ValueError("No poster URL in catalogue")
                source_key = _original_asset_url(poster_url)
                if source_key in seen_urls:
                    duplicates += 1
                else:
                    seen_urls.add(source_key)
                    _, image_bytes, extension = await asyncio.to_thread(
                        download_original_poster, poster_url
                    )
                    digest = hashlib.sha256(image_bytes).hexdigest()
                    if digest in seen_hashes:
                        duplicates += 1
                    else:
                        safe_title = re.sub(r"[^\w.-]+", "_", title, flags=re.UNICODE).strip("._")
                        safe_title = safe_title[:110] or f"Anime_{index:03d}"
                        filename = f"{safe_title}_Poster{extension}"
                        if filename.casefold() in used_names:
                            suffix = re.sub(
                                r"[^\w.-]+", "_", str(anime.get("anime_id") or index)
                            ).strip("._")
                            filename = f"{safe_title}_{suffix}_Poster{extension}"
                        if filename.casefold() in used_names:
                            filename = f"{safe_title}_{index:03d}_Poster{extension}"

                        estimated_size = len(image_bytes) + len(filename.encode("utf-8")) * 2 + 128
                        if part_files and archive.tell() + estimated_size > part_limit:
                            await send_current_part()
                        bundle.writestr(filename, image_bytes)
                        part_files += 1
                        seen_hashes.add(digest)
                        used_names.add(filename.casefold())
                        downloaded += 1
            except Exception as exc:
                skipped.append(f"{title}: {str(exc)[:100]}")
                log.warning("Poster export skipped %s: %s", anime.get("anime_id"), exc)

            processed = index
            try:
                await status.edit_text(
                    f"Poster export processing: {processed:02d}/{total:02d}\n"
                    f"Downloaded: {downloaded} · Duplicate: {duplicates} · Skipped: {len(skipped)}\n"
                    f"ZIP parts sent: {sent_parts} · Current part posters: {part_files}"
                )
            except Exception:
                log.debug("Could not update poster export progress")

        await send_current_part()
        if not downloaded:
            summary = f"Poster export finished: 00/{total:02d}. No valid unique poster images could be downloaded."
        else:
            summary = (
                f"Poster export complete: {processed:02d}/{total:02d} processed. "
                f"Sent {sent_parts} separate ZIP parts (each below 50 MB) containing "
                f"{downloaded} unique posters. No poster is repeated across parts; "
                f"{duplicates} duplicates skipped; {len(skipped)} unavailable/invalid posters skipped."
            )
        if skipped:
            summary += "\nSkipped: " + "; ".join(skipped[:12])
        await status.edit_text(summary[:3900])
    except Exception as exc:
        log.exception("Catalogue poster export failed")
        if status:
            try:
                await status.edit_text(
                    f"Poster export stopped after {sent_parts} ZIP part(s) were sent. "
                    f"Processed {processed} records; {downloaded} unique posters included. "
                    f"Error: {str(exc)[:250]}"
                )
            except Exception:
                pass
    finally:
        if bundle is not None:
            try:
                bundle.close()
            except Exception:
                pass
        _poster_export_running = False


@dp.message(Command("exportassets"))
async def export_assets_handler(message: Message):
    if not is_private_chat(message.chat) or not message.from_user or not is_owner(message.from_user.id):
        return
    status = await message.answer("Preparing original-quality anime assets. I’ll send one ZIP per anime.")
    records = await asyncio.to_thread(lambda: list(web_catalog_collection.find(
        {}, {"_id": 0, "anime_id": 1, "title": 1, "poster_url": 1, "banner_url": 1, "logo_url": 1, "gallery": 1}
    ).sort("title", 1)))
    if not records:
        await status.edit_text("No anime assets were found in the catalogue.")
        return
    sent = 0
    failed = []
    for index, anime in enumerate(records, start=1):
        title = str(anime.get("title") or anime.get("anime_id") or f"Anime {index}")
        safe_name = re.sub(r"[^A-Za-z0-9._ -]+", "", title).strip(" .")[:70] or f"Anime_{index:03d}"
        archive = io.BytesIO()
        manifest = []
        used_urls = set()
        with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_STORED) as bundle:
            assets = [
                ("Poster", anime.get("poster_url")),
                ("Banner", anime.get("banner_url")),
                ("Logo", anime.get("logo_url")),
            ]
            visuals = []
            for item in anime.get("gallery") or []:
                if isinstance(item, dict):
                    visuals.append((str(item.get("label") or "Visual"), item.get("url")))
                elif isinstance(item, str):
                    visuals.append(("Visual", item))
            visual_index = 0
            for label, asset_url in assets + [(label, url) for label, url in visuals]:
                if not asset_url:
                    continue
                source = _original_asset_url(str(asset_url))
                if source in used_urls:
                    continue
                used_urls.add(source)
                try:
                    jpg = await asyncio.to_thread(_download_asset_as_jpeg, str(asset_url))
                    if label == "Poster":
                        path = "Poster.jpg"
                    elif label == "Banner":
                        path = "Banner.jpg"
                    else:
                        visual_index += 1
                        path = f"Visuals/Visual_{visual_index:02d}.jpg"
                    bundle.writestr(path, jpg)
                    manifest.append(f"{path}\t{label}\t{source}")
                except Exception as exc:
                    manifest.append(f"SKIPPED\t{label}\t{source}\t{str(exc)[:160]}")
            bundle.writestr("ASSET_MANIFEST.txt", "\n".join(manifest) or "No downloadable image assets found.")
        archive.seek(0)
        try:
            await bot.send_document(                chat_id=message.chat.id,
                document=BufferedInputFile(archive.getvalue(), filename=f"{safe_name}.zip"),
                caption=f"{title} — original-quality JPG assets ({index}/{len(records)})",
            )
            sent += 1
            await asyncio.sleep(0.6)
        except Exception:
            failed.append(title)
            log.exception("Could not send asset export for %s", title)
    summary = f"Asset export finished. Sent {sent}/{len(records)} anime ZIP files."
    if failed:
        summary += "\nFailed: " + ", ".join(failed[:20])
    await status.edit_text(summary)


@dp.message(Command("settings"))
@dp.message(Command("commands"))
async def commands_handler(message: Message):
    if not is_private_chat(message.chat):
        return
    if not message.from_user or not is_owner(message.from_user.id):
        return
    if not is_private_chat(message.chat):
        await delete_command_message(message)
        return
    owner_id = message.from_user.id
    previous_session = await begin_owner_command(owner_id)
    # Send the fresh panel first; only after it exists, remove the previous panel and command.
    # Use send_message directly: never inherit/reuse the incoming command as a reply target.
    new_panel = await bot.send_message(
        chat_id=message.chat.id,        text=settings_home_text(),
        reply_markup=settings_home_keyboard(),
        link_preview_options={"is_disabled": True},
        protect_content=content_protection(message.chat.id),
    )

    await track_owner_ui(owner_id, new_panel, "panel")
    await finish_owner_command(owner_id, previous_session, (new_panel.chat.id, new_panel.message_id))

    # The fresh panel is already visible. Now clean up the command and previous panel.
    try:
        await bot.delete_message(chat_id=message.chat.id, message_id=message.message_id)
    except Exception:
        log.debug("Could not delete /commands request")


@dp.message(Command("setstart"))
async def setstart_handler(message: Message):
    if not is_private_chat(message.chat):
        return
    if not message.from_user or not is_owner(message.from_user.id):
        return
    if not is_private_chat(message.chat):
        await delete_command_message(message)
        return
    user_id = message.from_user.id
    previous_session = await begin_owner_command(user_id)
    cfg = await asyncio.to_thread(get_start_settings)
    panel = await open_owner_panel(
        user_id,
        message.chat.id,
        start_settings_text(cfg),
        start_settings_keyboard(cfg),
    )
    await finish_owner_command(user_id, previous_session, (panel.chat.id, panel.message_id))
    await delete_command_message(message)

async def refresh_start_settings_message(chat_id: int, message_id: int):
    cfg = await asyncio.to_thread(get_start_settings)
    await bot.edit_message_text(
        start_settings_text(cfg),
        chat_id=chat_id,
        message_id=message_id,
        reply_markup=start_settings_keyboard(cfg),
        link_preview_options={"is_disabled": True},
    )

async def refresh_start_settings(callback: CallbackQuery):
    await refresh_start_settings_message(callback.message.chat.id, callback.message.message_id)
    await callback.answer()

@dp.callback_query(F.data.startswith("settings:"))
async def settings_callback(callback: CallbackQuery):
    if not callback.from_user or not is_owner(callback.from_user.id):
        return await callback.answer("Owner only.", show_alert=True)
    if not is_private_chat(callback.message.chat):
        return await callback.answer("Settings are available only in the owner's private chat.", show_alert=True)

    action = callback.data.split(":", 1)[1]
    chat_id, panel_id = callback.message.chat.id, callback.message.message_id
    await clear_pending_for_panel(callback.from_user.id, panel_id)
    await cleanup_owner_ui(callback.from_user.id, keep=(chat_id, panel_id))

    if action == "home":
        await callback.message.edit_text(
            settings_home_text(), reply_markup=settings_home_keyboard(),
            link_preview_options={"is_disabled": True},
        )
        return await callback.answer()

    if action == "start":
        cfg = await asyncio.to_thread(get_start_settings)
        await callback.message.edit_text(
            start_settings_text(cfg), reply_markup=start_settings_keyboard(cfg),
            link_preview_options={"is_disabled": True},
        )
        return await callback.answer()

    if action == "results":
        cfg = await asyncio.to_thread(get_result_button_settings)
        await callback.message.edit_text(result_buttons_text(cfg), reply_markup=result_buttons_keyboard(cfg))
        return await callback.answer()

    if action == "add":
        pending[callback.from_user.id] = {
            "stage": "names", "settings_chat_id": chat_id, "settings_message_id": panel_id,
            "input_message_ids": [], "prompt_message_ids": [],
        }
        await callback.answer()
        await send_owner_prompt(
            callback.from_user.id, pending[callback.from_user.id],
            "<b><i>ADD ANIME</i></b>\n\n<i>Send all alternate anime names, separated by commas or new lines. Matching will connect every alias to the saved post.</i>",
        )
        return

    if action == "show":
        docs = await asyncio.to_thread(lambda: list(anime_collection.find({}, {"key": 1, "id": 1}).sort("key", 1)))
        if not docs:
            await callback.message.edit_text(
                ui("<b><i>SAVED ANIME</i></b>\n\n<i>No anime records have been added yet.</i>"),
                reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                    [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
                ]),
            )
            return await callback.answer()
        total_pages = max(1, (len(docs) + 9) // 10)
        await callback.message.edit_text(
            ui(f"<b><i>SAVED ANIME</i></b> — {len(docs)} records\n<i>Page 1 of {total_pages} · Showing 1–{min(10, len(docs))}</i>\n<i>Select a title to view its details.</i>"),
            reply_markup=anime_list_markup(docs, 0),
        )
        return await callback.answer()

    if action in ("broadcast", "pbroadcast"):
        pin = action == "pbroadcast"
        await start_broadcast_wait(callback.from_user.id, chat_id, pin=pin, panel_message_id=panel_id)
        await callback.message.edit_text(
            ui("<b><i>PIN BROADCAST</i></b>\n\n<i>Send the message to broadcast and pin. You have 30 seconds.</i>" if pin
               else "<b><i>BROADCAST</i></b>\n\n<i>Send the message to broadcast. You have 30 seconds.</i>"),
            reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
            ]),
        )
        return await callback.answer()

    await callback.answer("Unknown setting.", show_alert=True)


@dp.callback_query(F.data.startswith("startcfg:"))
async def startcfg_callback(callback: CallbackQuery):
    if not callback.from_user or not is_owner(callback.from_user.id):
        return await callback.answer("Owner only.", show_alert=True)
    if not is_private_chat(callback.message.chat):
        return await callback.answer("Settings are available only in the owner's private chat.", show_alert=True)
    action = callback.data.split(":", 1)[1]
    cfg = await asyncio.to_thread(get_start_settings)

    await clear_pending_for_panel(callback.from_user.id, callback.message.message_id)
    await cleanup_owner_ui(callback.from_user.id, keep=(callback.message.chat.id, callback.message.message_id))

    if action == "settings_home":
        await callback.message.edit_text(
            settings_home_text(), reply_markup=settings_home_keyboard(),
            link_preview_options={"is_disabled": True},
        )
        return await callback.answer()

    if action in ("back", "home"):
        return await refresh_start_settings(callback)

    if action == "about_toggle":
        await asyncio.to_thread(
            bot_settings_collection.update_one,
            {"_id": START_SETTINGS_ID},
            {"$set": {"about_enabled": not cfg.get("about_enabled", True)}},
            upsert=True,
        )
        await refresh_start_settings_message(callback.message.chat.id, callback.message.message_id)
        return await callback.answer("✨ About setting updated.")

    if action == "buttons":
        await callback.message.edit_text(start_buttons_text(cfg), reply_markup=start_buttons_keyboard(cfg))
        return await callback.answer()

    if action == "caption":
        await callback.message.edit_text(
            ui("<b><u>CAPTION</u></b>\n\n<i>Customize your bot's start message Caption.</i>"),
            reply_markup=caption_settings_keyboard(bool(cfg.get("caption_custom")))
        )
        return await callback.answer()

    if action == "caption_show":
        caption = cfg.get("text") or DEFAULT_CAPTION
        return await callback.answer(re.sub(r"<[^>]*>", "", unescape(caption))[:190], show_alert=True)

    if action == "caption_default":
        await asyncio.to_thread(
            bot_settings_collection.update_one,
            {"_id": START_SETTINGS_ID}, {"$unset": {"text": "", "caption_custom": ""}}
        )
        await refresh_start_settings_message(callback.message.chat.id, callback.message.message_id)
        return await callback.answer("✨ Successfully Restored to default.", show_alert=True)

    if action == "caption_edit":
        pending[callback.from_user.id] = {"stage": "start_caption", "settings_chat_id": callback.message.chat.id, "settings_message_id": callback.message.message_id, "input_message_ids": [], "prompt_message_ids": []}
        await callback.answer()
        await cleanup_owner_ui(callback.from_user.id, keep=(callback.message.chat.id, callback.message.message_id))
        await send_owner_prompt(callback.from_user.id, pending[callback.from_user.id],
                                "<i>Send The New Caption text.</i>\n\n" + caption_variables_help())
        return

    if action == "media":
        has_media = bool(cfg.get("media_type") and cfg.get("media_file_id"))
        await callback.message.edit_text(
            ui("<b><u>MEDIA</u></b>\n\n<i>Include an image or GIF with your start message.</i>"),
            reply_markup=media_settings_keyboard(has_media)
        )
        return await callback.answer()

    if action == "media_edit":
        pending[callback.from_user.id] = {"stage": "start_media", "settings_chat_id": callback.message.chat.id, "settings_message_id": callback.message.message_id, "input_message_ids": [], "prompt_message_ids": []}
        await callback.answer()
        await cleanup_owner_ui(callback.from_user.id, keep=(callback.message.chat.id, callback.message.message_id))
        await send_owner_prompt(callback.from_user.id, pending[callback.from_user.id],
                                "<i>Only GIFs and images are supported. Send the new start media here.</i>")
        return

    if action == "media_remove":
        await asyncio.to_thread(
            bot_settings_collection.update_one,
            {"_id": START_SETTINGS_ID},
            {"$unset": {"media_type": "", "media_file_id": ""}},
        )
        await refresh_start_settings_message(callback.message.chat.id, callback.message.message_id)
        return await callback.answer("✨ Successfully removed your bot start poster.", show_alert=True)

    if action.startswith("button:"):
        idx = int(action.split(":", 1)[1])
        if idx not in (1, 2, 3, 4):
            return await callback.answer("Invalid button.", show_alert=True)
        label = (cfg.get(f"button{idx}_text") or "").strip()
        url = (cfg.get(f"button{idx}_url") or "").strip()
        if label and url:
            await asyncio.to_thread(
                bot_settings_collection.update_one,
                {"_id": START_SETTINGS_ID},
                {"$unset": {f"button{idx}_text": "", f"button{idx}_url": ""}},
            )
            cfg_now = await asyncio.to_thread(get_start_settings)
            await callback.message.edit_text(start_buttons_text(cfg_now), reply_markup=start_buttons_keyboard(cfg_now))
            return await callback.answer(f"✨ Button {idx} disabled.")
        pending[callback.from_user.id] = {"stage": "start_button_text", "button": idx, "settings_page": "buttons", "settings_chat_id": callback.message.chat.id, "settings_message_id": callback.message.message_id, "input_message_ids": [], "prompt_message_ids": []}
        await callback.answer()
        await cleanup_owner_ui(callback.from_user.id, keep=(callback.message.chat.id, callback.message.message_id))
        await send_owner_prompt(callback.from_user.id, pending[callback.from_user.id],
                                f"<i>Send text for Start Message Button {idx}.</i>")
        return

    await callback.answer("Unknown setting.", show_alert=True)

@dp.callback_query(F.data.startswith("resultcfg:"))
async def resultcfg_callback(callback: CallbackQuery):
    if not callback.from_user or not is_owner(callback.from_user.id):
        return await callback.answer("Owner only.", show_alert=True)
    if not is_private_chat(callback.message.chat):
        return await callback.answer("Settings are available only in the owner's private chat.", show_alert=True)
    await clear_pending_for_panel(callback.from_user.id, callback.message.message_id)
    await cleanup_owner_ui(callback.from_user.id, keep=(callback.message.chat.id, callback.message.message_id))
    action = callback.data.split(":", 1)[1]
    cfg = await asyncio.to_thread(get_result_button_settings)

    if action == "home":
        await callback.message.edit_text(result_buttons_text(cfg), reply_markup=result_buttons_keyboard(cfg))
        return await callback.answer()
    if action == "back":
        await callback.message.edit_text(
            settings_home_text(), reply_markup=settings_home_keyboard(),
            link_preview_options={"is_disabled": True},
        )
        return await callback.answer()
    if action == "fixed":
        await callback.message.edit_text(fixed_button_text(cfg), reply_markup=fixed_button_keyboard())
        return await callback.answer()
    if action == "fixed_see":
        label = button_label_text(cfg.get("fixed_button_text") or DEFAULT_FIXED_BUTTON_TEXT)
        return await callback.answer(label[:190], show_alert=True)
    if action == "fixed_default":
        await asyncio.to_thread(
            bot_settings_collection.update_one,
            {"_id": RESULT_BUTTONS_ID}, {"$unset": {"fixed_button_text": ""}}, upsert=True
        )
        cfg = await asyncio.to_thread(get_result_button_settings)
        await callback.message.edit_text(fixed_button_text(cfg), reply_markup=fixed_button_keyboard())
        return await callback.answer("Successfully Restored to default ♻️", show_alert=True)
    if action == "fixed_edit":
        pending[callback.from_user.id] = {
            "stage": "fixed_button_text",
            "settings_chat_id": callback.message.chat.id,
            "settings_message_id": callback.message.message_id,
            "input_message_ids": [],
            "prompt_message_ids": [],
        }
        await callback.answer()
        await send_owner_prompt(callback.from_user.id, pending[callback.from_user.id],
                                "Send The New Fixed Button text.")
        return
    if action == "custom_toggle":
        if cfg.get("custom_enabled"):
            await asyncio.to_thread(
                bot_settings_collection.update_one,
                {"_id": RESULT_BUTTONS_ID}, {"$set": {"custom_enabled": False}}, upsert=True
            )
            cfg = await asyncio.to_thread(get_result_button_settings)
            await callback.message.edit_text(result_buttons_text(cfg), reply_markup=result_buttons_keyboard(cfg))
            return await callback.answer("✨ Custom Button Disabled.")
        pending[callback.from_user.id] = {
            "stage": "custom_button_text",
            "settings_chat_id": callback.message.chat.id,
            "settings_message_id": callback.message.message_id,
            "input_message_ids": [],
            "prompt_message_ids": [],
        }
        await callback.answer()
        await send_owner_prompt(callback.from_user.id, pending[callback.from_user.id],
                                "Send text for Custom Button.")
        return
    await callback.answer("Unknown setting.", show_alert=True)

@dp.callback_query(F.data == "start:about")
async def start_about_callback(callback: CallbackQuery):
    if callback.from_user and is_owner(callback.from_user.id):
        await cancel_owner_process(callback.from_user.id)
    cfg = await asyncio.to_thread(get_start_settings)
    if not cfg.get("about_enabled", True):
        return await callback.answer("About is disabled.", show_alert=True)
    await callback.answer()
    global bot_profile
    if bot_profile is None:
        bot_profile = await bot.get_me()
    body = about_text(bot_profile)
    markup = InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=small_caps("back"), callback_data="start:back")]
    ])
    if callback.message.photo or callback.message.animation:
        await callback.message.edit_caption(caption=body, reply_markup=markup, parse_mode=ParseMode.HTML)
    else:
        await callback.message.edit_text(body, reply_markup=markup, parse_mode=ParseMode.HTML,
                                         link_preview_options={"is_disabled": True})

@dp.callback_query(F.data == "start:back")
async def start_back_callback(callback: CallbackQuery):
    if callback.from_user and is_owner(callback.from_user.id):
        await cancel_owner_process(callback.from_user.id)
    await callback.answer()
    cfg = await asyncio.to_thread(get_start_settings)
    body = await render_start_text(cfg.get("text") or DEFAULT_START["text"], callback.from_user)
    markup = start_keyboard(cfg)
    if callback.message.photo or callback.message.animation:
        await callback.message.edit_caption(caption=body, reply_markup=markup, parse_mode=ParseMode.HTML)
    else:
        await callback.message.edit_text(body, reply_markup=markup, parse_mode=ParseMode.HTML,
                                         link_preview_options={"is_disabled": True})

@dp.message(Command("add"))
async def add_handler(message: Message):
    if not is_private_chat(message.chat):
        return
    if not message.from_user or not is_owner(message.from_user.id):
        return await bot.send_message(
            chat_id=message.chat.id,
            text=ui("This command is available to owners only."),
            protect_content=content_protection(message.chat.id),
        )
    if not is_private_chat(message.chat):
        await delete_command_message(message)
        return
    previous_session = await begin_owner_command(message.from_user.id)
    panel = await open_owner_panel(
        message.from_user.id,
        message.chat.id,
        "<b><i>ADD ANIME</i></b>\n\n<i>Send all alternate anime names, separated by commas or new lines. Matching will connect every alias to the saved post.</i>",
        InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
        ]),
    )
    pending[message.from_user.id] = {
        "stage": "names",
        "settings_chat_id": message.chat.id,
        "settings_message_id": panel.message_id,
        "input_message_ids": [],
        "prompt_message_ids": [],
    }
    await track_owner_ui(message.from_user.id, panel, "panel")
    await finish_owner_command(message.from_user.id, previous_session, (panel.chat.id, panel.message_id))
    try:
        await bot.delete_message(message.chat.id, message.message_id)
    except Exception:
        log.debug("Could not delete /add command")

@dp.message(Command("show"))
async def show_handler(message: Message):
    if not is_private_chat(message.chat):
        return
    if not message.from_user or not is_owner(message.from_user.id):
        return await bot.send_message(
            chat_id=message.chat.id,
            text=ui("This command is available to owners only."),
            protect_content=content_protection(message.chat.id),
        )
    if not is_private_chat(message.chat):
        await delete_command_message(message)
        return
    previous_session = await begin_owner_command(message.from_user.id)
    docs = await asyncio.to_thread(lambda: list(anime_collection.find({}, {"key": 1, "id": 1}).sort("key", 1)))
    if not docs:
        prompt = await open_owner_panel(
            message.from_user.id,
            message.chat.id,
            ui("<b><i>SAVED ANIME</i></b>\n\n<i>No anime records have been added yet.</i>"),
            InlineKeyboardMarkup(inline_keyboard=[
                [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
            ]),
        )
        await finish_owner_command(message.from_user.id, previous_session, (prompt.chat.id, prompt.message_id))
        try:
            await bot.delete_message(message.chat.id, message.message_id)
        except Exception:
            log.debug("Could not delete /show command")
        return
    total_pages = max(1, (len(docs) + 9) // 10)
    panel = await open_owner_panel(
        message.from_user.id,
        message.chat.id,
        ui(f"<b><i>SAVED ANIME</i></b> — {len(docs)} records\n<i>Page 1 of {total_pages} · Showing 1–{min(10, len(docs))}</i>\n<i>Select a title to view its details.</i>"),
        anime_list_markup(docs, 0),
    )
    await finish_owner_command(message.from_user.id, previous_session, (panel.chat.id, panel.message_id))
    try:
        await bot.delete_message(message.chat.id, message.message_id)
    except Exception:
        log.debug("Could not delete /show command")

@dp.callback_query(F.data.startswith("page:"))
async def page_callback(callback: CallbackQuery):
    if not callback.from_user or not is_owner(callback.from_user.id):
        return await callback.answer("Owner only.", show_alert=True)
    if not is_private_chat(callback.message.chat):
        return await callback.answer("Settings are available only in the owner's private chat.", show_alert=True)
    await clear_pending_for_panel(callback.from_user.id, callback.message.message_id)
    await cleanup_owner_ui(callback.from_user.id, keep=(callback.message.chat.id, callback.message.message_id))
    page = int(callback.data.split(":", 1)[1])
    docs = await asyncio.to_thread(lambda: list(anime_collection.find({}, {"key": 1, "id": 1}).sort("key", 1)))
    total_pages = max(1, (len(docs) + 9) // 10)
    page = max(0, min(page, total_pages - 1))
    start = page * 10
    end = min(start + 10, len(docs))
    await callback.message.edit_text(
        ui(f"<b><i>SAVED ANIME</i></b> — {len(docs)} records\n<i>Page {page + 1} of {total_pages} · Showing {start + 1 if docs else 0}–{end}</i>\nSelect a title to view its details."),
        reply_markup=anime_list_markup(docs, page),
    )
    await callback.answer()

@dp.callback_query(F.data.startswith("anime:"))
async def anime_detail_callback(callback: CallbackQuery):
    if not callback.from_user or not is_owner(callback.from_user.id):
        return await callback.answer("Owner only.", show_alert=True)
    if not is_private_chat(callback.message.chat):
        return await callback.answer("Settings are available only in the owner's private chat.", show_alert=True)
    await clear_pending_for_panel(callback.from_user.id, callback.message.message_id)
    await cleanup_owner_ui(callback.from_user.id, keep=(callback.message.chat.id, callback.message.message_id))
    _, message_id, page_raw = callback.data.split(":", 2)
    page = int(page_raw)
    doc = await asyncio.to_thread(anime_collection.find_one, {"id": message_id}, {"key": 1, "id": 1, "link": 1})
    if not doc:
        return await callback.answer("Record not found.", show_alert=True)
    link_state = "Saved ✅" if doc.get("link") else "Missing ❌"
    keyboard = InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=small_caps("edit fixed link"), callback_data=f"anime_link_edit:{message_id}:{page}")],
        [InlineKeyboardButton(text=small_caps("replace"), callback_data=f"replace:{message_id}")],
        [InlineKeyboardButton(text="❮❮ " + small_caps("back"), callback_data=f"page:{page}")],
    ])
    await callback.message.edit_text(
        ui(f"<b><i>ANIME NAMES</i></b>\n{escape(doc['key'])}\n\n<b><i>FIXED LINK</i></b>\n<i>{link_state}</i>"),
        reply_markup=keyboard,
    )
    await callback.answer()

@dp.callback_query(F.data.startswith("anime_link_edit:"))
async def anime_link_edit_callback(callback: CallbackQuery):
    if not callback.from_user or not is_owner(callback.from_user.id):
        return await callback.answer("Owner only.", show_alert=True)
    if not is_private_chat(callback.message.chat):
        return await callback.answer("Settings are available only in the owner's private chat.", show_alert=True)
    _, anime_id, page_raw = callback.data.split(":", 2)
    if not await asyncio.to_thread(anime_collection.find_one, {"id": anime_id}, {"_id": 1}):
        return await callback.answer("Record not found.", show_alert=True)
    previous_session = await begin_owner_command(callback.from_user.id)
    session = {
        "stage": "anime_link",
        "anime_id": anime_id,
        "page": int(page_raw),
        "settings_chat_id": callback.message.chat.id,
        "settings_message_id": callback.message.message_id,
        "input_message_ids": [],
        "prompt_message_ids": [],
    }
    pending[callback.from_user.id] = session
    await send_owner_prompt(callback.from_user.id, session, "Send the Fixed Button URL for this anime.")
    await finish_owner_command(
        callback.from_user.id, previous_session,
        (callback.message.chat.id, callback.message.message_id),
    )
    await callback.answer()


@dp.callback_query(F.data.startswith("replace:"))
async def replace_callback(callback: CallbackQuery):
    if not callback.from_user or not is_owner(callback.from_user.id):
        return await callback.answer("Owner only.", show_alert=True)
    if not is_private_chat(callback.message.chat):
        return await callback.answer("Settings are available only in the owner's private chat.", show_alert=True)
    previous_session = await begin_owner_command(callback.from_user.id)
    old_id = callback.data.split(":", 1)[1]
    doc = await asyncio.to_thread(anime_collection.find_one, {"id": old_id}, {"key": 1, "id": 1})
    if not doc:
        return await callback.answer("Record not found.", show_alert=True)
    pending[callback.from_user.id] = {
        "stage": "replace_post", "anime_id": old_id,
        "settings_chat_id": callback.message.chat.id,
        "settings_message_id": callback.message.message_id,
        "input_message_ids": [], "prompt_message_ids": [],
    }
    await clear_owner_interaction_messages(pending[callback.from_user.id])
    await send_owner_prompt(callback.from_user.id, pending[callback.from_user.id],
                            "Send the replacement anime post. The old record stays active until the new fixed link is saved.")
    await finish_owner_command(callback.from_user.id, previous_session,
                               (callback.message.chat.id, callback.message.message_id))
    await callback.answer()

@dp.message(Command("broadcast"))
async def broadcast_handler(message: Message):
    if not is_private_chat(message.chat):
        return
    if not message.from_user or not is_owner(message.from_user.id):
        return await bot.send_message(
            chat_id=message.chat.id,
            text=ui("This command is available to owners only."),
            protect_content=content_protection(message.chat.id),
        )
    if not is_private_chat(message.chat):
        await delete_command_message(message)
        return
    previous_session = await begin_owner_command(message.from_user.id)
    panel = await open_owner_panel(
        message.from_user.id,
        message.chat.id,
        ui("<b><i>BROADCAST</i></b>\n\n" + ("Broadcasting replied message..." if message.reply_to_message else "Send the message to broadcast. Its media, formatting and inline buttons will be copied. You have 30 seconds.")),
        InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
        ]),
    )
    await finish_owner_command(message.from_user.id, previous_session, (panel.chat.id, panel.message_id))
    try:
        await bot.delete_message(message.chat.id, message.message_id)
    except Exception:
        log.debug("Could not delete /broadcast command")
    if message.reply_to_message:
        delivered, failed, _, _ = await broadcast_message(message.reply_to_message)
        await bot.edit_message_text(
            chat_id=panel.chat.id, message_id=panel.message_id,
            text=ui(f"✨ Broadcast complete. Delivered: {delivered}. Failed: {failed}."),
            reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
            ]),
            link_preview_options={"is_disabled": True},
        )
        return
    await start_broadcast_wait(message.from_user.id, message.chat.id, pin=False, panel_message_id=panel.message_id)

@dp.message(Command("pbroadcast"))
async def pin_broadcast_handler(message: Message):
    if not is_private_chat(message.chat):
        return
    if not message.from_user or not is_owner(message.from_user.id):
        return await bot.send_message(
            chat_id=message.chat.id,
            text=ui("This command is available to owners only."),
            protect_content=content_protection(message.chat.id),
        )
    if not is_private_chat(message.chat):
        await delete_command_message(message)
        return
    previous_session = await begin_owner_command(message.from_user.id)
    panel = await open_owner_panel(
        message.from_user.id,
        message.chat.id,
        ui("<b><i>PIN BROADCAST</i></b>\n\n" + ("Broadcasting and pinning replied message..." if message.reply_to_message else "Send the message to broadcast and pin. Its media, formatting and inline buttons will be copied. You have 30 seconds.")),
        InlineKeyboardMarkup(inline_keyboard=[
            [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
        ]),
    )
    await finish_owner_command(message.from_user.id, previous_session, (panel.chat.id, panel.message_id))
    try:
        await bot.delete_message(message.chat.id, message.message_id)
    except Exception:
        log.debug("Could not delete /pbroadcast command")
    if message.reply_to_message:
        delivered, failed, pinned, pin_failed = await broadcast_message(message.reply_to_message, pin=True)
        await bot.edit_message_text(
            chat_id=panel.chat.id, message_id=panel.message_id,
            text=ui(f"✨ Pin broadcast complete. Delivered: {delivered}. Delivery failed: {failed}. Pinned: {pinned}. Pin failed: {pin_failed}."),
            reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
            ]),
            link_preview_options={"is_disabled": True},
        )
        return
    await start_broadcast_wait(message.from_user.id, message.chat.id, pin=True, panel_message_id=panel.message_id)

async def broadcast_message(source: Message, pin: bool = False) -> tuple[int, int, int, int]:
    delivered = failed = pinned = pin_failed = 0
    for user_id in await asyncio.to_thread(get_user_ids):
        copied = None
        for attempt in range(4):
            try:
                copied = await bot.copy_message(
                    chat_id=user_id,
                    from_chat_id=source.chat.id,
                    message_id=source.message_id,
                    reply_markup=source.reply_markup,
                    protect_content=content_protection(user_id),
                )
                delivered += 1
                break
            except TelegramRetryAfter as exc:
                if attempt < 3:
                    await asyncio.sleep(float(exc.retry_after) + 0.5)
                    continue
                failed += 1
                log.warning("Broadcast rate limit retries exhausted for Telegram user %s", user_id)
            except TelegramForbiddenError:
                failed += 1
                await asyncio.to_thread(deactivate_user, user_id)
                log.info("Deactivated blocked Telegram user %s", user_id)
                break
            except Exception:
                failed += 1
                log.exception("Broadcast failed for Telegram user %s", user_id)
                break
        if copied is None:
            continue

        if pin:
            for pin_attempt in range(3):
                try:
                    await bot.pin_chat_message(
                        chat_id=user_id,
                        message_id=copied.message_id,
                        disable_notification=True,
                    )
                    pinned += 1
                    break
                except TelegramRetryAfter as exc:
                    if pin_attempt < 2:
                        await asyncio.sleep(float(exc.retry_after) + 0.5)
                        continue
                    pin_failed += 1
                    log.warning("Pin retries exhausted for Telegram user %s", user_id)
                except TelegramForbiddenError:
                    pin_failed += 1
                    await asyncio.to_thread(deactivate_user, user_id)
                    log.info("Deactivated blocked Telegram user %s after pin failure", user_id)
                    break
                except Exception:
                    pin_failed += 1
                    log.warning("Broadcast delivered but pin failed for Telegram user %s", user_id, exc_info=True)
                    break

    return delivered, failed, pinned, pin_failed


@dp.message(Command("share"))
async def share_handler(message: Message):
    if not is_private_chat(message.chat) or not message.from_user or not is_owner(message.from_user.id):
        return

    user_id = message.from_user.id
    # Telegram retries webhook updates when a handler raises after sending a message.
    # Claim each /share command atomically before sending anything, so a retry
    # cannot create another export panel.
    command_claim = f"share_command:{message.chat.id}:{message.message_id}"
    try:
        claim = await asyncio.to_thread(
            bot_settings_collection.update_one,
            {"_id": command_claim},
            {"$setOnInsert": {"created_at": time.time(), "user_id": user_id}},
            upsert=True,
        )
        if claim.upserted_id is None:
            log.info("Ignoring duplicate /share update chat=%s message=%s",
                     message.chat.id, message.message_id)
            return
    except Exception:
        log.exception("Could not claim /share command idempotency key")
        # Fail closed: never send a potentially duplicated panel if deduplication
        # storage is unavailable.
        return

    old_session = pending_share.pop(user_id, None)
    if old_session and old_session.get("task") and not old_session["task"].done():
        old_session["task"].cancel()

    request_base = (message.message_id * 2 + (user_id % 100000)) % 2_000_000_000
    channel_request_id = request_base + 1
    group_request_id = request_base + 2
    panel = await bot.send_message(
        chat_id=message.chat.id,
        text="<b>Export All Saved Anime Search Results</b> <i>In any selected chats:</i>",
        protect_content=content_protection(message.chat.id),
    )

    # Save state before opening the keyboard. If Telegram rejects request_chat
    # (for example due to an old Bot API server), report it on the existing panel
    # instead of throwing and causing Telegram to redeliver /share repeatedly.
    pending_share[user_id] = {
        "owner_id": user_id,
        "chat_id": message.chat.id,
        "panel_message_id": panel.message_id,
        "picker_message_id": None,
        "request_ids": {channel_request_id, group_request_id},
        "stage": "opening_picker",
        "expires_at": datetime.now(timezone.utc) + timedelta(minutes=15),
    }
    try:
        picker = await bot.send_message(
            chat_id=message.chat.id,
            text="<i>Select a chat Below.👇</i>",
            reply_markup=ReplyKeyboardMarkup(keyboard=[[
                KeyboardButton(text=small_caps("Channel"), request_chat=KeyboardButtonRequestChat(
                    request_id=channel_request_id,
                    chat_is_channel=True,
                    user_administrator_rights=ChatAdministratorRights(
                        is_anonymous=False,
                        can_manage_chat=True,
                        can_delete_messages=False,
                        can_manage_video_chats=False,
                        can_restrict_members=False,
                        can_promote_members=False,
                        can_change_info=False,
                        can_invite_users=False,
                        can_post_stories=False,
                        can_edit_stories=False,
                        can_delete_stories=False,
                        can_send_welcome_messages=False,
                        can_post_messages=False,
                        can_edit_messages=False,
                        can_pin_messages=False,
                        can_manage_topics=False,
                        can_manage_direct_messages=False,
                        can_manage_tags=False,
                    ),
                )),
                KeyboardButton(text=small_caps("Group"), request_chat=KeyboardButtonRequestChat(
                    request_id=group_request_id,
                    chat_is_channel=False,
                    user_administrator_rights=ChatAdministratorRights(
                        is_anonymous=False,
                        can_manage_chat=True,
                        can_delete_messages=False,
                        can_manage_video_chats=False,
                        can_restrict_members=False,
                        can_promote_members=False,
                        can_change_info=False,
                        can_invite_users=False,
                        can_post_stories=False,
                        can_edit_stories=False,
                        can_delete_stories=False,
                        can_send_welcome_messages=False,
                        can_post_messages=False,
                        can_edit_messages=False,
                        can_pin_messages=False,
                        can_manage_topics=False,
                        can_manage_direct_messages=False,
                        can_manage_tags=False,
                    ),
                )),
            ]], resize_keyboard=True, one_time_keyboard=True,
                input_field_placeholder="Select a destination chat"),
        )
        pending_share[user_id]["picker_message_id"] = picker.message_id
        pending_share[user_id]["stage"] = "selecting"
    except Exception as exc:
        log.exception("Could not open /share destination picker")
        pending_share.pop(user_id, None)
        try:
            await bot.edit_message_text(
                chat_id=message.chat.id,
                message_id=panel.message_id,
                text="<b>Export All Saved Anime Search Results</b> <i>In any selected chats:</i>\n\n"
                     "<i>Destination picker could not be opened.</i>\n"
                     f"<code>{escape(str(exc)[:700])}</code>\n"
                     "<i>Requires aiogram 3.3.0+ for Telegram Bot API 7.0 request_chat support. Restart the polling worker after dependency update, then retry /share.</i>",
            )
        except Exception:
            log.exception("Could not report /share picker failure")
        return

    try:
        await bot.delete_message(chat_id=message.chat.id, message_id=message.message_id)
    except Exception:
        log.debug("Could not delete /share command")


async def run_share_export(session: dict, destination_chat_id: int):
    panel_chat_id, panel_message_id = session["chat_id"], session["panel_message_id"]
    owner_id = int(session.get("owner_id") or panel_chat_id)
    job_id = f"{owner_id}:{int(destination_chat_id)}"
    records = await asyncio.to_thread(lambda: list(anime_collection.find(
        {}, {"_id": 0, "id": 1, "link": 1, "key": 1}
    ).sort([("id", 1)])))
    button_cfg = await asyncio.to_thread(get_result_button_settings)
    for record in records:
        record["_result_cfg"] = button_cfg
    total = len(records)
    job = await asyncio.to_thread(web_share_exports_collection.find_one, {"_id": job_id})
    if not job:
        try:
            await asyncio.to_thread(web_share_exports_collection.insert_one, {
                "_id": job_id, "next_index": 0, "total": total, "status": "in_progress",
                "destination_chat_id": int(destination_chat_id), "updated_at": datetime.now(timezone.utc)
            })
        except DuplicateKeyError:
            pass
        job = await asyncio.to_thread(web_share_exports_collection.find_one, {"_id": job_id}) or {}
    elif job.get("status") == "completed":
        await asyncio.to_thread(web_share_exports_collection.update_one, {"_id": job_id}, {"$set": {
            "next_index": 0, "total": total, "status": "in_progress", "updated_at": datetime.now(timezone.utc)
        }})
        job = {"next_index": 0}
    index = max(0, min(total, int(job.get("next_index", 0))))
    sent, last_sent_at = index, 0.0
    await asyncio.to_thread(web_share_exports_collection.update_one, {"_id": job_id}, {"$set": {
        "total": total, "status": "in_progress", "updated_at": datetime.now(timezone.utc)
    }})
    def status_text(status, count):
        return ("<b>Export All Saved Anime Search Results</b> <i>In any selected chats:</i>\n\n"
                f"<b><i>{status}</i></b>\n<i>{count} / {total} sent</i>")
    await bot.edit_message_text(chat_id=panel_chat_id, message_id=panel_message_id,
                                text=status_text("Resuming..." if index else "Processing...", sent))
    while index < total:
        record = records[index]
        try:
            delay = 3.1 - (time.monotonic() - last_sent_at)
            if sent and delay > 0:
                await asyncio.sleep(delay)
            await bot.copy_message(
                chat_id=destination_chat_id, from_chat_id=DATA_CHANNEL_ID,
                message_id=int(record["id"]),
                reply_markup=result_keyboard_for_anime(record),
                protect_content=content_protection(destination_chat_id))
            last_sent_at = time.monotonic()
            sent += 1
            index += 1
            await asyncio.to_thread(web_share_exports_collection.update_one, {"_id": job_id}, {"$set": {
                "next_index": index, "total": total, "status": "in_progress",
                "updated_at": datetime.now(timezone.utc)
            }})
            if sent % 10 == 0 or sent == total:
                await bot.edit_message_text(chat_id=panel_chat_id, message_id=panel_message_id,
                                            text=status_text("Processing...", sent))
        except TelegramRetryAfter as exc:
            wait_seconds = max(1.0, float(exc.retry_after))
            log.warning("Share export rate limited; waiting %.2f seconds at record %s/%s",
                        wait_seconds, index + 1, total)
            await asyncio.sleep(wait_seconds)
        except asyncio.CancelledError:
            raise
        except Exception:
            log.exception("Share export stopped at record %s/%s id=%s",
                          index + 1, total, record.get("id"))
            await asyncio.to_thread(web_share_exports_collection.update_one, {"_id": job_id}, {"$set": {
                "next_index": index, "total": total, "status": "paused",
                "updated_at": datetime.now(timezone.utc)
            }})
            await bot.edit_message_text(
                chat_id=panel_chat_id, message_id=panel_message_id,
                text=status_text("Export paused — no records skipped. Fix destination and retry /share.", sent)
                     + f"\n<i>Failed record ID: {escape(str(record.get('id')))}</i>")
            return
    await asyncio.to_thread(web_share_exports_collection.update_one, {"_id": job_id}, {"$set": {
        "next_index": total, "total": total, "status": "completed",        "updated_at": datetime.now(timezone.utc)
    }})
    await bot.edit_message_text(chat_id=panel_chat_id, message_id=panel_message_id,
                                text=status_text("Completed successfully.", sent))


@dp.channel_post()
@dp.message()
async def all_messages_handler(message: Message):
    # Channel posts have no from_user; treat them as search-only requests.
    if message.chat.type == "channel":
        query = (message.text or message.caption or "").strip()
        if query and not query.startswith("/"):
            match = await find_anime(query)
            if match:
                try:
                    await deliver_saved(chat_id=message.chat.id, anime=match)
                except Exception:
                    log.exception("Could not deliver saved anime result to channel")
        return
    if not message.from_user or message.from_user.is_bot:
        return
    user_id = message.from_user.id

    share_session = pending_share.get(user_id)
    if share_session and message.chat_shared:
        shared = message.chat_shared
        if shared.request_id not in share_session["request_ids"]:
            return
        for mid in (message.message_id, share_session.get("picker_message_id")):
            if mid:
                try:
                    await bot.delete_message(chat_id=message.chat.id, message_id=mid)
                except Exception:
                    log.debug("Could not remove /share picker notification")
        try:
            await bot.send_message(message.chat.id, "‎", reply_markup=ReplyKeyboardRemove())
        except Exception:
            log.debug("Could not remove /share reply keyboard")
        try:
            owner_member = await bot.get_chat_member(shared.chat_id, user_id)
            if getattr(owner_member, "status", "") not in {"administrator", "creator"} or (getattr(owner_member, "status", "") != "creator" and not getattr(owner_member, "can_manage_chat", False)):
                await bot.send_message(message.chat.id, "<i>You must be an administrator with can_manage_chat permission in that destination. Run /share again.</i>")
                pending_share.pop(user_id, None)
                return
            current_bot = bot_profile or await bot.get_me()
            bot_member = await bot.get_chat_member(shared.chat_id, current_bot.id)
            bot_status = getattr(bot_member, "status", "")
            can_post = getattr(bot_member, "can_post_messages", None)
            can_send = getattr(bot_member, "can_send_messages", None)
            if bot_status not in {"administrator", "creator"} or (
                shared.chat_id < 0 and can_post is False and can_send is False
            ):
                await bot.send_message(message.chat.id, "<i>Please make the bot an administrator with permission to post messages in the selected destination, then use /share again.</i>")
                pending_share.pop(user_id, None)
                return
        except Exception:
            log.exception("Could not validate shared destination chat permissions")
            await bot.send_message(message.chat.id, "<i>Could not verify destination permissions. Check admin permissions and try again.</i>")
            pending_share.pop(user_id, None)
            return
        share_session["stage"] = "exporting"
        try:
            await run_share_export(share_session, shared.chat_id)
        finally:
            if pending_share.get(user_id) is share_session:
                pending_share.pop(user_id, None)
        return

    # A new command cancels an active input flow before the command can be mistaken for user input.
    if is_owner(user_id) and message.text and message.text.startswith("/") and (
        (user_id in pending and pending[user_id].get("settings_chat_id") == message.chat.id) or
        (user_id in pending_broadcast and pending_broadcast[user_id].get("chat_id") == message.chat.id)
    ):
        active_session = pending.get(user_id)
        broadcast_session = pending_broadcast.get(user_id)
        if active_session and active_session.get("settings_message_id"):
            panel_ref = (active_session.get("settings_chat_id", message.chat.id), active_session["settings_message_id"])
        elif broadcast_session and broadcast_session.get("panel_message_id"):
            panel_ref = (broadcast_session.get("chat_id", message.chat.id), broadcast_session["panel_message_id"])
        else:
            panels = owner_ui_state.get(user_id, {}).get("panels", [])
            panel_ref = panels[-1] if panels else None
        await cancel_owner_process(user_id, notify_broadcast=False)
        await cleanup_owner_ui(user_id, keep=panel_ref)
        if panel_ref:
            try:
                await bot.edit_message_text(
                    chat_id=panel_ref[0],
                    message_id=panel_ref[1],
                    text=settings_home_text(),
                    reply_markup=settings_home_keyboard(),
                    link_preview_options={"is_disabled": True},
                )
            except Exception:
                log.debug("Could not restore the owner panel after cancelling an input")
        return

    async def clear_setup_messages(session, input_message: Message | None = None):
        input_ids = list(session.get("input_message_ids", []))
        if input_message is not None and input_message.message_id not in input_ids:
            input_ids.append(input_message.message_id)
        prompt_ids = list(session.get("prompt_message_ids", []))
        if session.get("prompt_message_id") and session["prompt_message_id"] not in prompt_ids:
            prompt_ids.append(session["prompt_message_id"])
        for message_id in input_ids + prompt_ids:
            try:
                await bot.delete_message(session["settings_chat_id"], message_id)
            except Exception:
                log.debug("Could not clear previous /setstart interaction message")

    async def refresh_start_panel(session):
        try:
            if session.get("settings_page") == "buttons":
                cfg_now = await asyncio.to_thread(get_start_settings)
                await bot.edit_message_text(start_buttons_text(cfg_now), chat_id=session["settings_chat_id"],
                    message_id=session["settings_message_id"], reply_markup=start_buttons_keyboard(cfg_now))
            else:
                await refresh_start_settings_message(session["settings_chat_id"], session["settings_message_id"])
        except Exception:
            log.exception("Could not refresh /setstart panel after saving")
    if is_owner(user_id) and user_id in pending and pending[user_id].get("settings_chat_id") == message.chat.id and pending[user_id].get("stage") in (
        "start_caption", "start_media", "start_button_text", "start_button_url"
    ):
        session = pending[user_id]
        session["last_input_message_id"] = message.message_id
        session.setdefault("input_message_ids", []).append(message.message_id)
        stage = session["stage"]
        if stage == "start_caption":
            # Serialize Telegram entities back to HTML so formatting survives MongoDB storage.
            value = message.html_text or message.html_caption
            if not value:
                return await send_owner_prompt(user_id, session, "<b>INVALID CAPTION</b>\nSend text only.")
            try:
                await asyncio.to_thread(
                    bot_settings_collection.update_one,
                    {"_id": START_SETTINGS_ID}, {"$set": {"text": value, "caption_custom": True}}, upsert=True
                )
            except Exception:
                log.exception("Start caption save failed")
                return await send_owner_prompt(user_id, session, "<b>SAVE FAILED</b>\nCaption could not be saved. Please try again.")
            pending.pop(user_id, None)
            await clear_setup_messages(session, message)
            await refresh_start_panel(session)
            return

        if stage == "start_media":
            if message.photo:
                media_type, media_id = "photo", message.photo[-1].file_id
            elif message.animation:
                media_type, media_id = "animation", message.animation.file_id
            else:
                return await send_owner_prompt(user_id, session, "<b>INVALID MEDIA</b>\nPlease send a photo or GIF.")
            await asyncio.to_thread(
                bot_settings_collection.update_one,
                {"_id": START_SETTINGS_ID},
                {"$set": {"media_type": media_type, "media_file_id": media_id}},
                upsert=True
            )
            pending.pop(user_id, None)
            await clear_setup_messages(session, message)
            await refresh_start_panel(session)
            return

        if stage == "start_button_text":
            label = (message.text or "").strip()
            if not label or len(label) > 64:
                return await send_owner_prompt(user_id, session, "<b>INVALID BUTTON TEXT</b>\nSend a label between 1 and 64 characters.")
            session["label"] = label
            session["stage"] = "start_button_url"
            await clear_setup_messages(session, message)
            await send_owner_prompt(user_id, session, f"<i>Now send the URL for Start Message Button {session['button']}.</i>")
            return

        if stage == "start_button_url":
            url = (message.text or "").strip()
            if not re.fullmatch(r"https?://[^\s]+", url, re.I):
                return await send_owner_prompt(user_id, session, "<b>INVALID LINK</b>\nSend a valid http:// or https:// URL.")
            idx, label = session["button"], session["label"]
            await asyncio.to_thread(
                bot_settings_collection.update_one,
                {"_id": START_SETTINGS_ID},
                {"$set": {f"button{idx}_text": label, f"button{idx}_url": url}},
                upsert=True
            )
            pending.pop(user_id, None)
            await clear_setup_messages(session, message)
            await refresh_start_panel(session)
            return


    if is_owner(user_id) and user_id in pending and pending[user_id].get("settings_chat_id") == message.chat.id:
        session = pending[user_id]
        session["last_input_message_id"] = message.message_id
        session.setdefault("input_message_ids", []).append(message.message_id)
        stage = session["stage"]

        if stage == "fixed_button_text":
            label = (message.text or "").strip()
            if not label or len(label) > 64:
                return await send_owner_prompt(user_id, session, "<i>Send a button label between 1 and 64 characters.</i>")
            await asyncio.to_thread(
                bot_settings_collection.update_one,
                {"_id": RESULT_BUTTONS_ID}, {"$set": {"fixed_button_text": label}}, upsert=True
            )
            await clear_owner_interaction_messages(session, message)
            pending.pop(user_id, None)
            cfg = await asyncio.to_thread(get_result_button_settings)
            await edit_owner_panel(session, fixed_button_text(cfg), fixed_button_keyboard())
            return

        if stage == "custom_button_text":
            label = (message.text or "").strip()
            if not label or len(label) > 64:
                return await send_owner_prompt(user_id, session, "<i>Send a custom button label between 1 and 64 characters.</i>")
            session["custom_label"] = label
            session["stage"] = "custom_button_url"
            await clear_owner_interaction_messages(session, message)
            await send_owner_prompt(user_id, session, "Now Send Link For Custom Button.")
            return

        if stage == "custom_button_url":
            url = (message.text or "").strip()
            if not re.fullmatch(r"https?://[^\s]+", url, re.I):
                return await send_owner_prompt(user_id, session, "<i>Send a valid http:// or https:// link.</i>")
            await asyncio.to_thread(
                bot_settings_collection.update_one,
                {"_id": RESULT_BUTTONS_ID},
                {"$set": {
                    "custom_enabled": True,
                    "custom_button_text": session["custom_label"],
                    "custom_button_url": url,
                }},
                upsert=True,
            )
            await clear_owner_interaction_messages(session, message)
            pending.pop(user_id, None)
            cfg = await asyncio.to_thread(get_result_button_settings)
            await edit_owner_panel(session, result_buttons_text(cfg), result_buttons_keyboard(cfg))
            return

        if stage == "anime_link":
            url = (message.text or "").strip()
            if not re.fullmatch(r"https?://[^\s]+", url, re.I):
                return await send_owner_prompt(user_id, session, "<i>Send a valid http:// or https:// link.</i>")
            old_doc = await asyncio.to_thread(
                anime_collection.find_one,
                {"id": session["anime_id"]},
                {"_id": 0, "link": 1},
            )
            if not old_doc:
                return await send_owner_prompt(user_id, session, "<i>Anime record not found. Please reopen its details.</i>")
            old_url = (old_doc.get("link") or "").strip()
            fixed_cfg = await asyncio.to_thread(get_result_button_settings)
            label = button_label_text(fixed_cfg.get("fixed_button_text") or DEFAULT_FIXED_BUTTON_TEXT)
            try:
                await bot.edit_message_reply_markup(
                    chat_id=DATA_CHANNEL_ID,
                    message_id=int(session["anime_id"]),
                    reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                        [InlineKeyboardButton(text=label, url=url)]
                    ]),
                )
                result = await asyncio.to_thread(
                    anime_collection.update_one,
                    {"id": session["anime_id"]},
                    {"$set": {"link": url}},
                )
                if not result.matched_count:
                    raise RuntimeError("Anime record not found during fixed-link update")
                invalidate_search_catalog_cache()
            except Exception:
                log.exception("Could not update anime fixed link")
                try:
                    rollback_markup = (
                        InlineKeyboardMarkup(inline_keyboard=[
                            [InlineKeyboardButton(text=label, url=old_url)]
                        ])
                        if re.fullmatch(r"https?://[^\s]+", old_url, re.I)
                        else None
                    )
                    await bot.edit_message_reply_markup(
                        chat_id=DATA_CHANNEL_ID,
                        message_id=int(session["anime_id"]),
                        reply_markup=rollback_markup,
                    )
                except Exception:
                    log.exception("Could not roll back canonical post keyboard after failed URL update")
                return await send_owner_prompt(user_id, session, "<i>Could not update the Fixed Button link. Please try again.</i>")
            await clear_owner_interaction_messages(session, message)
            pending.pop(user_id, None)
            await edit_owner_panel(
                session,
                "<b><u>FIXED LINK SAVED</u></b>\n\n<i>This anime's Fixed Button URL has been saved.</i>",
                InlineKeyboardMarkup(inline_keyboard=[
                    [InlineKeyboardButton(
                        text="❮❮ " + small_caps("back to anime"),
                        callback_data=f"anime:{session['anime_id']}:{session['page']}",
                    )]
                ]),
            )
            return

        if stage == "names":
            names = parse_names(message.text or message.caption or "")
            if not names:
                return await send_owner_prompt(user_id, session, "<i>Send at least one anime name.</i>")
            session["key"] = ", ".join(names)
            # Use the same fuzzy alias matcher as public search to prevent near-duplicate records.
            matches = await find_animes(names)
            duplicate_docs = {}
            duplicate_names = []
            for name in names:
                matched = matches.get(name)
                if matched:
                    duplicate_names.append(name)
                    duplicate_docs[str(matched.get("id"))] = matched
            if duplicate_docs:
                # Return each already-saved anime once, even if several submitted aliases
                # point to the same canonical record.
                for existing in duplicate_docs.values():
                    try:
                        await deliver_saved(chat_id=message.chat.id, anime=existing)
                    except Exception:
                        log.exception("Could not deliver existing duplicate anime %s", existing.get("id"))
                await clear_owner_interaction_messages(session, message)
                pending.pop(user_id, None)
                names_text = escape(", ".join(duplicate_names))
                await edit_owner_panel(
                    session,
                    f"<b><u>ALREADY EXISTS</u></b>\n\n"
                    f"<i>This anime is already saved: {names_text}</i>\n"
                    "<i>The existing saved post has been sent to you. No duplicate was added.</i>",
                )
                return
            session["stage"] = "post"
            await clear_owner_interaction_messages(session, message)
            await send_owner_prompt(user_id, session, "Now send the original anime post. The bot will add the Fixed Button automatically.")
            return

        if stage in ("post", "replace_post"):
            try:
                new_id = await bot.copy_message(
                    chat_id=DATA_CHANNEL_ID,
                    from_chat_id=message.chat.id,
                    message_id=message.message_id,
                )
                session["new_id"] = new_id.message_id
                session["stage"] = "replace_fixed_url" if stage == "replace_post" else "fixed_url"
                await clear_owner_interaction_messages(session, message)
                await send_owner_prompt(user_id, session, "Now send the link for Fixed Button.")
            except Exception:
                log.exception("Could not copy anime post to data channel")
                await clear_owner_interaction_messages(session, message)
                pending.pop(user_id, None)
                await edit_owner_panel(session, "<i>Could not save the post. Please try again.</i>")
            return

        if stage in ("fixed_url", "replace_fixed_url"):
            url = (message.text or "").strip()
            if not re.fullmatch(r"https?://[^\s]+", url, re.I):
                return await send_owner_prompt(user_id, session, "<i>Send a valid http:// or https:// link for the Fixed Button.</i>")
            new_message_id = int(session["new_id"])
            session["committing"] = True
            try:
                fixed_cfg = await asyncio.to_thread(get_result_button_settings)
                label = button_label_text(fixed_cfg.get("fixed_button_text") or DEFAULT_FIXED_BUTTON_TEXT)
                await bot.edit_message_reply_markup(
                    chat_id=DATA_CHANNEL_ID,
                    message_id=new_message_id,
                    reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                        [InlineKeyboardButton(text=label, url=url)]
                    ]),
                )
                if pending.get(user_id) is not session:
                    session["committing"] = False
                    await delete_pending_data_post(session)
                    return
                if stage == "fixed_url":
                    await asyncio.to_thread(
                        anime_collection.insert_one,
                        {
                            "key": session["key"],
                            "id": str(new_message_id),
                            "link": url,
                        },
                    )
                    invalidate_search_catalog_cache()
                    success_text = "✨ Anime record and Fixed Button link saved successfully."
                else:
                    result = await asyncio.to_thread(
                        anime_collection.update_one,
                        {"id": session["anime_id"]},
                        {"$set": {"id": str(new_message_id), "link": url}},
                    )
                    if not result.matched_count:
                        raise RuntimeError("Anime record to replace was not found")
                    invalidate_search_catalog_cache()
                    success_text = "✨ Replacement saved successfully."
            except Exception:
                session["committing"] = False
                log.exception("Anime post/fixed button save failed before database commit")
                await delete_pending_data_post(session)
                await clear_owner_interaction_messages(session, message)
                if pending.get(user_id) is session:
                    pending.pop(user_id, None)
                    try:
                        await edit_owner_panel(session, "<i>Could not save the post and Fixed Button. The existing record was left unchanged.</i>")
                    except Exception:
                        log.exception("Could not refresh owner panel after failed anime save")
                return

            session["committing"] = False
            # The database now points to the new canonical post. Never delete it because
            # a later UI edit failed or the owner cancelled while the database write ran.
            old_anime_id = session.get("anime_id") if stage == "replace_fixed_url" else None
            session.pop("new_id", None)
            if pending.get(user_id) is not session:
                if old_anime_id:
                    try:
                        await bot.delete_message(DATA_CHANNEL_ID, int(old_anime_id))
                    except Exception:
                        log.debug("Could not delete replaced canonical post after successful replacement")
                return
            pending.pop(user_id, None)
            await clear_owner_interaction_messages(session, message)
            if old_anime_id:
                try:
                    await bot.delete_message(DATA_CHANNEL_ID, int(old_anime_id))
                except Exception:
                    log.debug("Could not delete replaced canonical post after successful replacement")
            try:
                await edit_owner_panel(session, success_text)
            except Exception:
                log.exception("Record saved, but the owner panel could not be refreshed")
            return

    if is_owner(user_id) and message.text and message.text.startswith("/") and (
        (user_id in pending and pending[user_id].get("settings_chat_id") == message.chat.id) or
        (user_id in pending_broadcast and pending_broadcast[user_id].get("chat_id") == message.chat.id)
    ):
        active_session = pending.get(user_id)
        broadcast_session = pending_broadcast.get(user_id)
        panel_ref = None
        if active_session and active_session.get("settings_message_id"):
            panel_ref = (active_session.get("settings_chat_id", message.chat.id), active_session["settings_message_id"])
        elif broadcast_session and broadcast_session.get("panel_message_id"):
            panel_ref = (broadcast_session.get("chat_id", message.chat.id), broadcast_session["panel_message_id"])
        else:
            panels = owner_ui_state.get(user_id, {}).get("panels", [])
            if panels:
                panel_ref = panels[-1]
        await cancel_owner_process(user_id, notify_broadcast=False)
        await cleanup_owner_ui(user_id, keep=panel_ref)
        if panel_ref:
            try:
                await bot.edit_message_text(
                    chat_id=panel_ref[0],
                    message_id=panel_ref[1],
                    text=settings_home_text(),
                    reply_markup=settings_home_keyboard(),
                    link_preview_options={"is_disabled": True},
                )
            except Exception:
                log.debug("Could not restore the owner panel after cancelling an input")
        await delete_command_message(message)
        return

    if is_owner(user_id) and user_id in pending_broadcast and pending_broadcast[user_id].get("chat_id") == message.chat.id and not (message.text or "").startswith("/"):
        session = pending_broadcast.pop(user_id)
        task = session.get("task")
        if task:
            task.cancel()
        delivered, failed, pinned, pin_failed = await broadcast_message(message, pin=session["pin"])
        try:
            await bot.delete_message(chat_id=message.chat.id, message_id=message.message_id)
        except Exception:
            log.debug("Could not delete broadcast input message")
        if session["pin"]:
            result_text = (
                f"✨ Pin broadcast complete. Delivered: {delivered}. Delivery failed: {failed}. "
                f"Pinned: {pinned}. Pin failed: {pin_failed}."
            )
        else:
            result_text = f"✨ Broadcast complete. Delivered: {delivered}. Failed: {failed}."
        await bot.edit_message_text(
            chat_id=session["chat_id"],
            message_id=session["panel_message_id"],
            text=ui(result_text),
            reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
            ]),
            link_preview_options={"is_disabled": True},
        )
        return

    if message.text and not message.text.startswith("/"):
        match = await find_anime(message.text)
        if match:
            if is_owner(user_id) and is_private_chat(message.chat):
                saved_result = None
                try:
                    saved_result = await deliver_saved(
                        chat_id=message.chat.id,
                        anime=match,
                        reply_to=message,
                    )
                except Exception:
                    log.exception("Could not deliver saved anime result to owner")
                settings_keyboard = InlineKeyboardMarkup(inline_keyboard=[
                    [InlineKeyboardButton(text=small_caps("replace"), callback_data=f"replace:{match['id']}")],
                    [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")],
                ])
                anime_panel_text = ui(
                    f"<b><i>ANIME SETTINGS</i></b>\n"
                    f"<b>NAMES</b>\n{escape(match.get('key', ''))}\n\n"
                    f"<b>MANAGEMENT</b>\nUse the button below to replace the assigned anime message."
                )
                panel = await open_owner_panel(
                    user_id,
                    message.chat.id,
                    anime_panel_text,
                    settings_keyboard,
                    reply_to_message_id=saved_result.message_id if saved_result else None,
                    force_new=True,
                )
                await cleanup_owner_ui(user_id, keep=(panel.chat.id, panel.message_id))
                return
            try:
                await deliver_saved(
                    chat_id=message.chat.id,
                    anime=match,
                    reply_to=message,
                )
            except Exception:
                log.exception("Could not deliver saved anime message")

@dp.chat_join_request()
async def revoke_web_invite_on_join_request(event):
    """Revoke a private-channel invite as soon as its join request arrives."""
    try:
        invite = getattr(event, "invite_link", None)
        invite_link = getattr(invite, "invite_link", None) if invite else None
        if not invite_link:
            return
        record = await asyncio.to_thread(web_active_links_collection.find_one, {"invite_link": invite_link})
        if not record:
            return
        await bot.revoke_chat_invite_link(chat_id=event.chat.id, invite_link=invite_link)
        await asyncio.to_thread(web_active_links_collection.delete_one, {"invite_link": invite_link})
        log.info("Revoked private Lexi Anime invite immediately after join request chat=%s", event.chat.id)
    except Exception:
        log.exception("Could not revoke Lexi Anime invite after join request")

async def revoke_expired_web_invites_loop():
    """Explicitly revoke expired links, including links surviving a Render restart."""
    while True:
        try:
            now = datetime.now(timezone.utc)
            records = await asyncio.to_thread(lambda: list(web_active_links_collection.find(
                {"$or": [{"revoke_at": {"$lte": now}}, {"expires_at": {"$lte": now}}]},
                {"_id": 0, "chat_id": 1, "invite_link": 1}
            ).limit(100)))
            for record in records:
                try:
                    await bot.revoke_chat_invite_link(chat_id=int(record["chat_id"]), invite_link=record["invite_link"])
                    await asyncio.to_thread(web_active_links_collection.delete_one, {"invite_link": record["invite_link"]})
                    log.info("Revoked expired Lexi Anime invite chat=%s", record["chat_id"])
                except Exception:
                    log.exception("Expired invite revoke failed; retrying in next sweep")
        except Exception:
            log.exception("Expired invite sweep failed")
        await asyncio.sleep(5)

@dp.chat_member()
async def revoke_web_invite_on_join(event):
    try:
        new_status = getattr(event.new_chat_member, "status", "")
        if new_status not in {"member", "administrator", "creator"}:
            return
        invite = getattr(event, "invite_link", None)
        invite_link = getattr(invite, "invite_link", None) if invite else None
        if not invite_link:
            return
        record = await asyncio.to_thread(
            web_active_links_collection.find_one,
            {"invite_link": invite_link},
        )
        if not record:
            return
        await bot.revoke_chat_invite_link(
            chat_id=event.chat.id,
            invite_link=invite_link,
        )
        await asyncio.to_thread(
            web_active_links_collection.delete_one,
            {"invite_link": invite_link},
        )
        log.info("Revoked one-time Lexi Anime invite after a member joined chat=%s", event.chat.id)
    except Exception:
        log.exception("Could not revoke Lexi Anime invite after join")

async def main():
    loop = asyncio.get_running_loop()
    shutdown_event = asyncio.Event()

    async def stop_polling_safely():
        try:
            await dp.stop_polling()
        except RuntimeError:
            # Polling may not have started yet when Render sends SIGTERM.
            pass

    def request_shutdown():
        shutdown_event.set()
        loop.create_task(stop_polling_safely())

    for sig in (signal.SIGTERM, signal.SIGINT):
        try:
            loop.add_signal_handler(sig, request_shutdown)
        except NotImplementedError:
            pass

    asyncio.create_task(revoke_expired_web_invites_loop(), name="web-invite-expiry")

    log.info("Search bot process started; waiting for MongoDB connection")
    while not shutdown_event.is_set():
        try:
            await asyncio.to_thread(mongo.admin.command, "ping")
            await asyncio.to_thread(migrate_legacy_users)
            await asyncio.to_thread(anime_collection.create_index, [("id", 1)], name="anime_id_idx")
            await asyncio.to_thread(anime_collection.create_index, [("key", 1)], name="anime_key_idx")
            await asyncio.to_thread(web_catalog_collection.create_index, [("anime_id", 1)], unique=True, name="web_anime_id_unique")
            await asyncio.to_thread(web_episode_rate_limits_collection.create_index, "expires_at", expireAfterSeconds=0, name="web_episode_rate_limit_ttl")
            # Keep the existing web_active_links_ttl TTL index. Recreating the same
            # expires_at key without expireAfterSeconds causes MongoDB IndexOptionsConflict.
            # The TTL index is already responsible for automatic expiry of invite records.
            runtime_state["database"] = "connected"
            log.info("MongoDB connection established; database=%s", DATABASE_NAME)
            break
        except Exception:
            runtime_state["database"] = "connecting"
            log.exception("MongoDB connection failed; retrying in 15 seconds")
            try:
                await asyncio.wait_for(shutdown_event.wait(), timeout=15)
            except asyncio.TimeoutError:
                pass

    while not shutdown_event.is_set():
        try:
            global bot_profile
            me = await bot.get_me()
            if shutdown_event.is_set():
                break
            bot_profile = me
            log.info("Telegram Bot API authenticated as @%s (id=%s)", me.username, me.id)
            await bot.set_my_commands(
                [BotCommand(command="start", description=small_caps("Start the adventure ✨"))],
                scope=BotCommandScopeDefault(),
            )
            web_app_url = (os.getenv("WEB_APP_URL") or os.getenv("RENDER_EXTERNAL_URL") or "").strip().rstrip("/")
            if web_app_url.startswith("https://"):
                await bot.set_chat_menu_button(menu_button=MenuButtonWebApp(text="Index", web_app=WebAppInfo(url=web_app_url + "/")))
                log.info("Default bot profile menu button configured: Index -> %s", web_app_url)
            else:
                log.warning("WEB_APP_URL/RENDER_EXTERNAL_URL is not set; Index profile menu button was not configured")
            owner_commands = [
                BotCommand(command="settings", description=small_caps("Open bot settings")),
                BotCommand(command="add", description=small_caps("Add anime record")),
                BotCommand(command="show", description=small_caps("Show anime records")),
                BotCommand(command="broadcast", description=small_caps("Broadcast a message")),
                BotCommand(command="pbroadcast", description=small_caps("Broadcast and pin a message")),
                BotCommand(command="exportassets", description=small_caps("Export all anime images as JPG archives")),
                BotCommand(command="exportposters", description=small_caps("Export catalogue posters in ZIP parts")),
                BotCommand(command="refreshassets", description=small_caps("Refresh verified anime artwork")),
                BotCommand(command="share", description=small_caps("Export saved anime posts to a chat")),
                BotCommand(command="commands", description=small_caps("Open bot settings")),
                BotCommand(command="setstart", description=small_caps("Configure the start message")),
            ]
            for owner_id in OWNER_IDS:
                if shutdown_event.is_set():
                    break
                await bot.set_my_commands(
                    [BotCommand(command="start", description=small_caps("Start the adventure ✨")), *owner_commands],
                    scope=BotCommandScopeChat(chat_id=int(owner_id)),
                )
            if shutdown_event.is_set():
                break
            await ensure_canonical_fixed_buttons()
            if shutdown_event.is_set():
                break
            runtime_state["telegram"] = "connected"
            log.info("Aiogram polling starting")
            await dp.start_polling(
                bot,
                allowed_updates=dp.resolve_used_update_types(),
                handle_signals=False,
            )
            if shutdown_event.is_set():
                break
            runtime_state["telegram"] = "reconnecting"
            log.warning("Aiogram polling returned; restarting polling in 3 seconds")
            try:
                await asyncio.wait_for(shutdown_event.wait(), timeout=3)
            except asyncio.TimeoutError:
                pass
        except Exception:
            if shutdown_event.is_set():
                break
            runtime_state["telegram"] = "reconnecting"
            log.exception("Telegram startup/polling failed; retrying in 15 seconds")
            try:
                await asyncio.wait_for(shutdown_event.wait(), timeout=15)
            except asyncio.TimeoutError:
                pass

    runtime_state["telegram"] = "stopping"
    await bot.session.close()

if __name__ == "__main__":
    threading.Thread(target=run_health_server, daemon=True).start()
    asyncio.run(main())