import asyncio
import hashlib
from collections.abc import MutableMapping
import hmac
import json
import logging
import os
import re
import signal
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from html import escape, unescape
from urllib.parse import parse_qsl

from aiogram import Bot, Dispatcher, F
from aiogram.client.default import DefaultBotProperties
from aiogram.enums import ParseMode
from aiogram.exceptions import TelegramForbiddenError, TelegramRetryAfter
from aiogram.filters import Command, CommandStart
from aiogram.types import BotCommand, BotCommandScopeChat, BotCommandScopeDefault, CallbackQuery, InlineKeyboardButton, InlineKeyboardMarkup, Message, ReplyParameters, MenuButtonWebApp, WebAppInfo, Update
from flask import Flask, jsonify, redirect, request, send_from_directory
from pymongo import MongoClient
from rapidfuzz import fuzz
from about import about_text

logging.basicConfig(level=logging.INFO)
log = logging.getLogger("search-bot")

BOT_TOKEN = os.getenv("BOT_TOKEN")
DATABASE_NAME = os.getenv("DATABASE_NAME", "Search")
MONGODB_URI = os.getenv("MONGODB_URI")
FRONTEND_URL = (os.getenv("FRONTEND_URL") or os.getenv("WEB_APP_URL") or "https://search.sharebot33029.workers.dev").strip().rstrip("/")
WEB_APP_URL = (os.getenv("WEB_APP_URL") or FRONTEND_URL).strip().rstrip("/")
WEB_APP_ENTRY_URL = (os.getenv("MINI_APP_URL") or WEB_APP_URL).strip().rstrip("/")
WEBHOOK_SECRET = (os.getenv("WEBHOOK_SECRET") or "").strip()
CRON_SECRET = (os.getenv("CRON_SECRET") or "").strip()
WEBHOOK_URL = (os.getenv("WEBHOOK_URL") or "https://search-search23.vercel.app/telegram/webhook").strip()
_webhook_ready = False
_web_app_menu_ready = False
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
web_invite_cleanup_collection = db["web_invite_cleanup"]
bot_state_collection = db["bot_ephemeral_state"]

webhook_lock = threading.Lock()
_db_ready = False
_db_init_lock = threading.Lock()

# Process-local lock and rate-limit timestamps for Mini App invite requests.
web_invite_rate_lock = threading.Lock()
web_invite_rate_limit: dict[str, float] = {}

bot = Bot(BOT_TOKEN, default=DefaultBotProperties(parse_mode=ParseMode.HTML))
dp = Dispatcher()
health_app = Flask(__name__)
runtime_state = {"database": "connecting", "telegram": "starting"}

@health_app.after_request
def disable_web_cache(response):
    response.headers["Cache-Control"] = "no-store, no-cache, must-revalidate, max-age=0"
    response.headers["Pragma"] = "no-cache"
    response.headers["Expires"] = "0"
    origin = request.headers.get("Origin", "").rstrip("/")
    if origin and origin in ({value for value in (FRONTEND_URL, WEB_APP_URL) if value} | {"https://search-search23.vercel.app"}):
        response.headers["Access-Control-Allow-Origin"] = origin
        response.headers["Access-Control-Allow-Headers"] = "Content-Type, X-Telegram-Init-Data"
        response.headers["Access-Control-Allow-Methods"] = "GET, POST, PUT, DELETE, OPTIONS"
        response.headers["Access-Control-Max-Age"] = "600"
        response.headers.add("Vary", "Origin")
    return response
bot_profile = None

@health_app.get("/miniapp")
@health_app.get("/miniapp/")
def web_mini_app():
    mini_app_dir = os.path.join(os.path.dirname(os.path.abspath(__file__)), "miniapp")
    return send_from_directory(mini_app_dir, "index.html")

@health_app.get("/")
def web_home():
    if FRONTEND_URL:
        return redirect(FRONTEND_URL + "/", code=302)
    frontend_dir = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "Frontend"))
    if os.path.isfile(os.path.join(frontend_dir, "index.html")):
        return send_from_directory(frontend_dir, "index.html")
    return jsonify({"service": "Lexi Anime API", "frontend": "not configured"}), 503

@health_app.get("/manage")
def web_manage_page():
    if FRONTEND_URL:
        return redirect(FRONTEND_URL + "/admin.html", code=302)
    frontend_dir = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "Frontend"))
    if os.path.isfile(os.path.join(frontend_dir, "admin.html")):
        return send_from_directory(frontend_dir, "admin.html")
    return jsonify({"error": "Frontend is not configured"}), 503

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
        else: seasons.insert(0, {"season_no": 1, "label": "Season 1", "telegram_channel_id": channel})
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
        "seasons": seasons, "metadata_seeded": True, "updated_at": datetime.now(timezone.utc),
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
    return jsonify({"ongoing_ids": ongoing_ids, "trending_ids": trending_ids, "new_anime_ids": new_anime_ids, "top_pick_ids": top_pick_ids, "hero_ids": hero_ids, "has_saved": False})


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
        all_ids = set(ongoing_ids + trending_ids + new_anime_ids + top_pick_ids + hero_ids)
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
        return jsonify({"ok": True, "ongoing_ids": ongoing_ids, "trending_ids": trending_ids, "new_anime_ids": new_anime_ids, "top_pick_ids": top_pick_ids, "hero_ids": hero_ids})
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
            }},
        )
        return jsonify({"ok": True}), 200
    return jsonify({"error": "Anime not found"}), 404

@health_app.get("/health")
def health():
    ready = runtime_state["database"] == "connected"
    return {"status": "ok" if ready else "starting", "bot": "Search", "framework": "aiogram-webhook", "website": "Lexi Anime", **runtime_state}, (200 if ready else 503)

@health_app.before_request
def ensure_serverless_database():
    if not os.getenv("VERCEL"):
        return None
    global _db_ready
    if _db_ready:
        return None
    with _db_init_lock:
        if _db_ready:
            return None
        try:
            # Telegram setup is best-effort: Telegram rate limits must never
            # block the Mini App catalogue or other database-backed API routes.
            global _webhook_ready, _web_app_menu_ready
            if WEBHOOK_SECRET and re.fullmatch(r"[A-Za-z0-9_-]{1,256}", WEBHOOK_SECRET):
                with webhook_lock:
                    if not _webhook_ready:
                        try:
                            telegram_api_call("setWebhook", {
                                "url": WEBHOOK_URL,
                                "secret_token": WEBHOOK_SECRET,
                                "allowed_updates": dp.resolve_used_update_types(),
                                "drop_pending_updates": False,
                            })
                            _webhook_ready = True
                            runtime_state["telegram"] = "webhook configured"
                        except Exception:
                            log.exception("Telegram webhook refresh deferred; continuing Mini App initialization")
                    if not _web_app_menu_ready:
                        try:
                            telegram_api_call("setChatMenuButton", {
                                "menu_button": {
                                    "type": "web_app",
                                    "text": "Index",
                                    "web_app": {"url": WEB_APP_ENTRY_URL},
                                }
                            })
                            _web_app_menu_ready = True
                            log.info("Telegram Mini App menu button points to %s", WEB_APP_ENTRY_URL)
                        except Exception:
                            log.exception("Telegram Mini App menu button refresh deferred")
            else:
                log.error("WEBHOOK_SECRET is missing or invalid; Telegram webhook cannot be registered")
            mongo.admin.command("ping")
            migrate_legacy_users()
            anime_collection.create_index([("id", 1)], name="anime_id_idx")
            anime_collection.create_index([("key", 1)], name="anime_key_idx")
            web_catalog_collection.create_index([("anime_id", 1)], unique=True, name="web_anime_id_unique")
            web_invite_cleanup_collection.create_index([("expires_at", 1)], name="web_invite_cleanup_expires")
            runtime_state["database"] = "connected"
            _db_ready = True
        except Exception:
            runtime_state["database"] = "unavailable"
            log.exception("Vercel request could not initialize MongoDB")
            return jsonify({"error": "Database is temporarily unavailable"}), 503
    return None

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

def revoke_web_invite(chat_id: int, invite_link: str):
    try:
        record = web_invite_cleanup_collection.find_one({"_id": invite_link}) or web_active_links_collection.find_one({"invite_link": invite_link})
        if not record:
            return
        telegram_api_call("revokeChatInviteLink", {"chat_id": chat_id, "invite_link": invite_link})
        web_active_links_collection.delete_one({"invite_link": invite_link})
        web_invite_cleanup_collection.delete_one({"_id": invite_link})
    except Exception:
        log.exception("Could not revoke Lexi Anime invite link; cleanup record retained for retry")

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
    projection = {"_id": 0, "seasons.telegram_channel_id": 0, "seasons.chat_id": 0, "chat_id": 0}
    records = list(web_catalog_collection.find(mongo_filter, projection).sort("title", 1).limit(500))
    log.info("Mini App catalogue served: records=%d query=%s category=%s", len(records), bool(query), category or "all")
    response = jsonify(records)
    response.headers["Cache-Control"] = "no-store"
    response.headers["X-Catalogue-Count"] = str(len(records))
    return response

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

    anime = web_catalog_collection.find_one({"anime_id": anime_id})
    if not anime:
        log.warning("Mini App invite rejected: anime_id=%s reason=not_found", anime_id)
        return jsonify({"error": "Anime not found"}), 404
    season = next((item for item in anime.get("seasons", []) if int(item.get("season_no", 0)) == season_no), None)
    if not season or not season.get("telegram_channel_id"):
        log.warning("Mini App invite rejected: anime_id=%s season_no=%s reason=channel_not_configured", anime_id, season_no)
        return jsonify({"error": "Channel is not configured for this anime"}), 404

    client_ip = request.headers.get("X-Forwarded-For", request.remote_addr or "unknown").split(",")[0].strip()
    now = time.time()
    with web_invite_rate_lock:
        last_hit = web_invite_rate_limit.get(client_ip, 0)
        if now - last_hit < 1:
            log.warning("Mini App invite rate limited: anime_id=%s", anime_id)
            return jsonify({"error": "Please wait a moment before requesting another link.", "detail": "Wait 1 second, then tap Start Watching again."}), 429
        web_invite_rate_limit[client_ip] = now
    chat_id = int(season["telegram_channel_id"])
    try:
        # Determine access type from Telegram live, not a stale imported chat_type field.
        chat_info = telegram_api_call("getChat", {"chat_id": chat_id})
        chat_type = "public" if chat_info.get("username") else "private"
        web_catalog_collection.update_one(
            {"anime_id": anime_id, "seasons.season_no": season_no},
            {"$set": {"seasons.$.chat_type": chat_type}},
        )
        expires_at = int(time.time()) + 60
        invite_payload = {"chat_id": chat_id, "name": f"Lexi_{anime_id[:15]}_S{season_no}"[:32], "expire_date": expires_at}
        # Use a single-use invite for both public and private channels so
        # Start Watching opens the channel directly instead of leaving users
        # waiting in a join-request approval flow.
        invite_payload["member_limit"] = 1
        invite = telegram_api_call("createChatInviteLink", invite_payload)
        invite_link = str(invite.get("invite_link") or "").strip()
        if not invite_link.startswith("https://t.me/"):
            raise RuntimeError("Telegram did not return a valid invite URL")
        link_record = {
            "invite_link": invite_link,
            "chat_id": chat_id,
            "anime_id": anime_id,
            "season_no": season_no,
            "created_at": datetime.now(timezone.utc),
            "expires_at": datetime.fromtimestamp(expires_at, timezone.utc),
        }
        web_active_links_collection.insert_one(link_record)
        # A separate no-TTL record survives until the cron job explicitly revokes the Telegram link.
        web_invite_cleanup_collection.replace_one({"_id": invite_link}, {"_id": invite_link, **link_record}, upsert=True)
        log.info("Mini App invite generated: anime_id=%s season_no=%s", anime_id, season_no)
        return jsonify({"invite_link": invite_link, "expires_in": 60})
    except Exception as exc:
        log.exception("Could not create Lexi Anime invite link for %s", anime_id)
        # Return a concise actionable reason to the Mini App without exposing secrets.
        return jsonify({
            "error": "Invite link could not be generated.",
            "detail": str(exc)[:240],
        }), 502

def run_catalog_seed(seed_path: str):
    try:
        subprocess.run([sys.executable, seed_path], check=True, timeout=1800)
    except Exception:
        log.exception("Web catalogue metadata enrichment did not complete")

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

def load_search_catalog() -> list[dict]:
    # One MongoDB aggregation fetches anime links and the shared custom-button config.
    return list(anime_collection.aggregate([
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



class _PersistentStateList(list):
    def __init__(self, values, changed):
        self._changed = changed
        list.__init__(self, (_wrap_state_value(value, changed) for value in values))
    def _touch(self): self._changed()
    def append(self, value): list.append(self, _wrap_state_value(value, self._changed)); self._touch()
    def extend(self, values): list.extend(self, (_wrap_state_value(value, self._changed) for value in values)); self._touch()
    def insert(self, index, value): list.insert(self, index, _wrap_state_value(value, self._changed)); self._touch()
    def pop(self, index=-1):
        value = list.pop(self, index); self._touch(); return value
    def remove(self, value): list.remove(self, value); self._touch()
    def clear(self): list.clear(self); self._touch()
    def reverse(self): list.reverse(self); self._touch()
    def sort(self, *args, **kwargs): list.sort(self, *args, **kwargs); self._touch()
    def __setitem__(self, key, value):
        if isinstance(key, slice): value = [_wrap_state_value(item, self._changed) for item in value]
        else: value = _wrap_state_value(value, self._changed)
        list.__setitem__(self, key, value); self._touch()
    def __delitem__(self, key): list.__delitem__(self, key); self._touch()
    def __iadd__(self, values): self.extend(values); return self
    def __imul__(self, count): list.__imul__(self, count); self._touch(); return self


class _PersistentStateDict(dict):
    def __init__(self, values, changed):
        self._changed = changed
        dict.__init__(self)
        for key, value in values.items():
            dict.__setitem__(self, key, _wrap_state_value(value, self._changed))
    def __setitem__(self, key, value):
        dict.__setitem__(self, key, _wrap_state_value(value, self._changed)); self._changed()
    def __delitem__(self, key): dict.__delitem__(self, key); self._changed()
    def clear(self): dict.clear(self); self._changed()
    def pop(self, key, *default):
        if key in self:
            value = dict.pop(self, key); self._changed(); return value
        if default: return default[0]
        raise KeyError(key)
    def popitem(self):
        value = dict.popitem(self); self._changed(); return value
    def setdefault(self, key, default=None):
        if key in self: return self[key]
        self[key] = default
        return self[key]
    def update(self, *args, **kwargs):
        values = dict(*args, **kwargs)
        for key, value in values.items():
            dict.__setitem__(self, key, _wrap_state_value(value, self._changed))
        if values: self._changed()


def _wrap_state_value(value, changed):
    if isinstance(value, dict): return _PersistentStateDict(value, changed)
    if isinstance(value, (list, tuple)): return _PersistentStateList(value, changed)
    return value


def _plain_state_value(value):
    if isinstance(value, dict): return {key: _plain_state_value(item) for key, item in value.items()}
    if isinstance(value, (list, tuple)): return [_plain_state_value(item) for item in value]
    return value


class MongoStateMap(MutableMapping):
    """Mongo-backed mapping for owner flows spanning separate serverless requests."""
    def __init__(self, collection, namespace):
        self.collection, self.namespace = collection, namespace
        self.cache = {}
        self.lock = threading.RLock()
    def _id(self, key): return f"{self.namespace}:{key}"
    def _save(self, key, state):
        doc_id = self._id(key)
        self.collection.replace_one({"_id": doc_id}, {"_id": doc_id, "value": _plain_state_value(state)}, upsert=True)
    def __getitem__(self, key):
        cache_key = str(key)
        with self.lock:
            if cache_key in self.cache: return self.cache[cache_key]
            record = self.collection.find_one({"_id": self._id(cache_key)})
            if not record: raise KeyError(key)
            state = None
            active = {"enabled": True}
            def changed():
                if active["enabled"]:
                    self._save(cache_key, state)
            state = _PersistentStateDict(record.get("value") or {}, changed)
            state._mongo_active = active
            self.cache[cache_key] = state
            return state
    def __setitem__(self, key, value):
        cache_key = str(key)
        with self.lock:
            old = self.cache.get(cache_key)
            if old is not None:
                old._mongo_active["enabled"] = False
            state = None
            active = {"enabled": True}
            def changed():
                if active["enabled"]:
                    self._save(cache_key, state)
            state = _PersistentStateDict(dict(value), changed)
            state._mongo_active = active
            self.cache[cache_key] = state
            self._save(cache_key, state)
    def __delitem__(self, key):
        cache_key = str(key)
        with self.lock:
            state = self.cache.pop(cache_key, None)
            if state is not None:
                state._mongo_active["enabled"] = False
            result = self.collection.delete_one({"_id": self._id(cache_key)})
            if not result.deleted_count: raise KeyError(key)
    def refresh(self):
        with self.lock:
            for state in self.cache.values():
                state._mongo_active["enabled"] = False
            self.cache.clear()
    def __iter__(self):
        prefix = self.namespace + ":"
        for record in self.collection.find({"_id": {"$regex": "^" + re.escape(prefix)}}, {"_id": 1}):
            yield str(record["_id"])[len(prefix):]
    def __len__(self):
        prefix = self.namespace + ":"
        return self.collection.count_documents({"_id": {"$regex": "^" + re.escape(prefix)}})


pending = MongoStateMap(bot_state_collection, "pending")
pending_broadcast = MongoStateMap(bot_state_collection, "pending_broadcast")
owner_ui_state = MongoStateMap(bot_state_collection, "owner_ui_state")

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
    pending_broadcast[user_id] = {
        "chat_id": chat_id, "pin": pin, "panel_message_id": panel_message_id,
        "expires_at": int(time.time()) + 30,
    }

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
        chat_id=message.chat.id,
        text=settings_home_text(),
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

    # Expire a broadcast prompt on the next update instead of relying on a sleeping task.
    expired_broadcast = pending_broadcast.get(user_id)
    if expired_broadcast and int(expired_broadcast.get("expires_at", 0)) <= int(time.time()):
        pending_broadcast.pop(user_id, None)
        try:
            await bot.edit_message_text(
                chat_id=expired_broadcast["chat_id"], message_id=expired_broadcast["panel_message_id"],
                text=ui("❌ Broadcast cancelled due to 30 seconds of inactivity."),
                reply_markup=InlineKeyboardMarkup(inline_keyboard=[
                    [InlineKeyboardButton(text="❮❮ " + small_caps("back to settings"), callback_data="settings:home")]
                ]), link_preview_options={"is_disabled": True},
            )
        except Exception:
            log.debug("Could not update expired broadcast panel")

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
                    success_text = "✨ Anime record and Fixed Button link saved successfully."
                else:
                    result = await asyncio.to_thread(
                        anime_collection.update_one,
                        {"id": session["anime_id"]},
                        {"$set": {"id": str(new_message_id), "link": url}},
                    )
                    if not result.matched_count:
                        raise RuntimeError("Anime record to replace was not found")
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
        record = await asyncio.to_thread(web_invite_cleanup_collection.find_one, {"_id": invite_link})
        if not record:
            record = await asyncio.to_thread(web_active_links_collection.find_one, {"invite_link": invite_link})
        if not record:
            return
        await bot.revoke_chat_invite_link(chat_id=event.chat.id, invite_link=invite_link)
        await asyncio.to_thread(web_active_links_collection.delete_one, {"invite_link": invite_link})
        await asyncio.to_thread(web_invite_cleanup_collection.delete_one, {"_id": invite_link})
        log.info("Revoked private Lexi Anime invite immediately after join request chat=%s", event.chat.id)
    except Exception:
        log.exception("Could not revoke Lexi Anime invite after join request")

async def revoke_expired_web_invites_loop():
    """Explicitly revoke expired links, including links surviving a Render restart."""
    while True:
        try:
            now = datetime.now(timezone.utc)
            records = await asyncio.to_thread(lambda: list(web_invite_cleanup_collection.find(
                {"expires_at": {"$lte": now}}, {"_id": 1, "chat_id": 1, "invite_link": 1}
            ).limit(100)))
            for record in records:
                try:
                    await bot.revoke_chat_invite_link(chat_id=int(record["chat_id"]), invite_link=record["invite_link"])
                    await asyncio.to_thread(web_active_links_collection.delete_one, {"invite_link": record["invite_link"]})
                    await asyncio.to_thread(web_invite_cleanup_collection.delete_one, {"_id": record["invite_link"]})
                    log.info("Revoked expired Lexi Anime invite chat=%s", record["chat_id"])
                except Exception as exc:
                    message = str(exc).lower()
                    if any(token in message for token in ("invite_hash_expired", "invite_link_invalid", "invite link is expired", "invite link is invalid")):
                        await asyncio.to_thread(web_active_links_collection.delete_one, {"invite_link": record["invite_link"]})
                        await asyncio.to_thread(web_invite_cleanup_collection.delete_one, {"_id": record["invite_link"]})
                        log.info("Expired Telegram invite was already invalid; cleanup record cleared")
                    else:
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
        record = await asyncio.to_thread(web_invite_cleanup_collection.find_one, {"_id": invite_link})
        if not record:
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
        await asyncio.to_thread(web_invite_cleanup_collection.delete_one, {"_id": invite_link})
        log.info("Revoked one-time Lexi Anime invite after a member joined chat=%s", event.chat.id)
    except Exception:
        log.exception("Could not revoke Lexi Anime invite after join")


def _authorized_secret(provided: str, expected: str) -> bool:
    return bool(expected and provided and hmac.compare_digest(str(provided), expected))


@health_app.post("/telegram/webhook")
def telegram_webhook():
    supplied = request.headers.get("X-Telegram-Bot-Api-Secret-Token", "")
    if not _authorized_secret(supplied, WEBHOOK_SECRET):
        return jsonify({"error": "Unauthorized webhook request"}), 403
    payload = request.get_json(silent=True)
    if not isinstance(payload, dict):
        return jsonify({"error": "Invalid Telegram update payload"}), 400
    webhook_bot = Bot(BOT_TOKEN, default=DefaultBotProperties(parse_mode=ParseMode.HTML))
    global bot
    try:
        update = Update.model_validate(payload, context={"bot": webhook_bot})
        with webhook_lock:
            previous_bot = bot
            bot = webhook_bot
            pending.refresh()
            pending_broadcast.refresh()
            owner_ui_state.refresh()
            async def process_update():
                try:
                    await dp.feed_update(webhook_bot, update)
                finally:
                    await webhook_bot.session.close()
            try:
                asyncio.run(process_update())
            finally:
                bot = previous_bot
        return jsonify({"ok": True})
    except Exception:
        log.exception("Telegram webhook update processing failed")
        try:
            asyncio.run(webhook_bot.session.close())
        except Exception:
            pass
        return jsonify({"ok": False, "error": "Update processing failed"}), 500


@health_app.route("/api/set-webhook", methods=["GET", "POST"])
def set_telegram_webhook():
    supplied = request.headers.get("X-Cron-Secret", "") or request.args.get("secret", "")
    if not _authorized_secret(supplied, CRON_SECRET):
        return jsonify({"error": "Unauthorized setup request"}), 403
    if not WEBHOOK_SECRET or not re.fullmatch(r"[A-Za-z0-9_-]{1,256}", WEBHOOK_SECRET):
        return jsonify({"error": "Set WEBHOOK_SECRET using only letters, digits, underscores or hyphens"}), 503
    webhook_url = request.host_url.rstrip("/") + "/telegram/webhook"
    try:
        telegram_api_call("setWebhook", {
            "url": webhook_url, "secret_token": WEBHOOK_SECRET,
            "allowed_updates": dp.resolve_used_update_types(), "drop_pending_updates": False,
        })
        telegram_api_call("setChatMenuButton", {
            "menu_button": {"type": "web_app", "text": "Index", "web_app": {"url": WEB_APP_ENTRY_URL}}
        })
        telegram_api_call("setMyCommands", {
            "commands": [{"command": "start", "description": "Start the adventure"}],
            "scope": {"type": "default"},
        })
        for owner_id in OWNER_IDS:
            telegram_api_call("setMyCommands", {
                "commands": [
                    {"command": "start", "description": "Start the adventure"},
                    {"command": "settings", "description": "Open bot settings"},
                    {"command": "add", "description": "Add anime record"},
                    {"command": "show", "description": "Show anime records"},
                    {"command": "broadcast", "description": "Broadcast a message"},
                    {"command": "pbroadcast", "description": "Broadcast and pin a message"},
                ],
                "scope": {"type": "chat", "chat_id": int(owner_id)},
            })
        runtime_state["telegram"] = "webhook configured"
        info = telegram_api_call("getWebhookInfo", {})
        return jsonify({"ok": True, "webhook_url": webhook_url, "allowed_updates": dp.resolve_used_update_types(), "telegram": info})
    except Exception as exc:
        log.exception("Could not configure Telegram webhook")
        return jsonify({"error": "Webhook setup failed", "detail": str(exc)[:240]}), 502


@health_app.get("/api/cleanup-links")
def cleanup_expired_invites():
    supplied = request.headers.get("X-Cron-Secret", "") or request.args.get("secret", "")
    if not _authorized_secret(supplied, CRON_SECRET):
        return jsonify({"error": "Unauthorized cleanup request"}), 403
    now = datetime.now(timezone.utc)
    records = list(web_invite_cleanup_collection.find(
        {"expires_at": {"$lte": now}}, {"_id": 1, "chat_id": 1, "invite_link": 1}
    ).limit(500))
    revoked, already_invalid, failed = 0, 0, []
    for record in records:
        invite_link = record.get("invite_link") or record.get("_id")
        try:
            telegram_api_call("revokeChatInviteLink", {"chat_id": int(record["chat_id"]), "invite_link": invite_link})
            revoked += 1
            web_active_links_collection.delete_one({"invite_link": invite_link})
            web_invite_cleanup_collection.delete_one({"_id": invite_link})
        except Exception as exc:
            message = str(exc).lower()
            if any(token in message for token in ("invite_hash_expired", "invite_link_invalid", "invite link is expired", "invite link is invalid")):
                already_invalid += 1
                web_active_links_collection.delete_one({"invite_link": invite_link})
                web_invite_cleanup_collection.delete_one({"_id": invite_link})
            else:
                failed.append({"invite_link": invite_link, "error": str(exc)[:180]})
                log.warning("Expired invite cleanup will retry for %s: %s", invite_link, exc)
    return jsonify({"ok": not failed, "checked": len(records), "revoked": revoked, "already_invalid": already_invalid, "failed": failed[:20]}), (200 if not failed else 207)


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
            # Keep the existing web_active_links_ttl TTL index. Recreating the same
            # expires_at key without expireAfterSeconds causes MongoDB IndexOptionsConflict.
            # The TTL index is already responsible for automatic expiry of invite records.
            # Seed the independent web catalogue once on first deployment.
            # Existing bot collections (anime/users/settings) are never touched.
            if os.getenv("SEED_WEB_CATALOG", "true").strip().lower() in {"1", "true", "yes", "on"}:
                catalog_count = await asyncio.to_thread(web_catalog_collection.count_documents, {})
                pending_metadata = await asyncio.to_thread(
                    web_catalog_collection.count_documents,
                    {"is_hub": {"$ne": True}, "$or": [
                        {"metadata_seeded": {"$ne": True}},
                        {"poster_url": {"$in": ["", None]}},
                        {"synopsis": {"$in": ["", None]}},
                        {"synopsis": {"$regex": "available in the catalogue", "$options": "i"}},
                        {"year": {"$in": ["", None, 0]}},
                        {"episodes": {"$in": ["", None, "Full Series"]}},
                        {"studio": {"$in": ["", None, "Lexi Archive"]}},
                        {"genres": {"$in": [[], None]}},
                        {"synopsis": {"$regex": "(\\.\\.\\.|…)\\s*$"}},
                    ]},
                )
                if pending_metadata > 0:
                    seed_path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "seed_catalog.py")
                    log.info("Web catalogue needs metadata; starting background AniList enrichment")
                    threading.Thread(
                        target=run_catalog_seed,
                        args=(seed_path,),
                        daemon=True,
                        name="lexi-catalog-seed",
                    ).start()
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

# Vercel Flask preset imports a top-level WSGI application named "app".
# Polling remains available only for direct script execution on the old always-on host.
app = health_app

if __name__ == "__main__":
    threading.Thread(target=run_health_server, daemon=True).start()
    asyncio.run(main())
