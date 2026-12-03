"""Seed the separate Lexi Anime web catalogue from catalog_seed.json.

Run once after deploying the code:
    python seed_catalog.py

Uses the existing MONGODB_URI and DATABASE_NAME environment variables.
It never modifies the bot's existing anime/users/bot_settings collections.
"""
import json
import os
import re
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

from pymongo import MongoClient, UpdateOne

ANILIST_URL = "https://graphql.anilist.co"
GRAPHQL = """
query ($search: String) {
  Media(search: $search, type: ANIME) {
    id
    title { romaji english native }
    description(asHtml: false)
    coverImage { extraLarge large }
    bannerImage
    averageScore
    episodes
    seasonYear
    genres
    format
    status
    studios(isMain: true) { nodes { name } }
    characters(perPage: 8, sort: [ROLE, FAVOURITES_DESC]) {
      edges { node { image { large } } }
    }
  }
}
"""

def anilist_search(title):
    body = json.dumps({"query": GRAPHQL, "variables": {"search": title}}).encode()
    request = urllib.request.Request(
        ANILIST_URL, data=body,
        headers={"Content-Type": "application/json", "Accept": "application/json",
                 "User-Agent": "LexiAnimeCatalog/1.0"},
        method="POST",
    )
    for attempt in range(3):
        try:
            with urllib.request.urlopen(request, timeout=20) as response:
                payload = json.loads(response.read().decode("utf-8"))
            return (payload.get("data") or {}).get("Media") or {}
        except (urllib.error.URLError, TimeoutError, json.JSONDecodeError):
            if attempt == 2:
                return {}
            time.sleep(2 * (attempt + 1))
    return {}

def clean_description(value):
    value = re.sub(r"<[^>]+>", " ", value or "")
    return re.sub(r"\s+", " ", value).strip()

def main():
    mongo_uri = os.getenv("MONGODB_URI")
    if not mongo_uri:
        raise SystemExit("MONGODB_URI environment variable is required")
    database_name = os.getenv("DATABASE_NAME", "Search")
    entries = json.loads(Path(__file__).with_name("catalog_seed.json").read_text(encoding="utf-8"))
    client = MongoClient(mongo_uri, serverSelectionTimeoutMS=15000)
    db = client[database_name]
    collection = db["web_anime_catalog"]
    collection.create_index("anime_id", unique=True, name="web_anime_id_unique")
    collection.create_index([("is_hub", 1), ("title", 1)], name="web_catalog_listing")

    operations = []
    total = len(entries)
    for index, item in enumerate(entries, 1):
        document = {
            "anime_id": item["anime_id"],
            "title": item["title"],
            "alt_titles": [],
            "poster_url": "",
            "banner_url": "",
            "gallery": [],
            "rating": None,
            "year": None,
            "episodes": None,
            "studio": None,
            "audio": "Hindi #Official",
            "quality": "480p • 720p • 1080p",
            "categories": ["hindi"],
            "is_trending": False,
            "synopsis": "",
            "status": "UNKNOWN",
            "format": None,
            "is_hub": item["is_hub"],
            "hub_type": item["hub_type"],
            "seasons": [{
                "season_no": 1,
                "label": "Open Channel",
                "telegram_channel_id": item["chat_id"],
            }],
            "updated_at": datetime.now(timezone.utc),
        }
        if not item["is_hub"]:
            media = anilist_search(item["search_title"])
            if media:
                titles = media.get("title") or {}
                document["alt_titles"] = list(dict.fromkeys(
                    value for value in (titles.get("english"), titles.get("romaji"), titles.get("native"))
                    if value and value != item["title"]
                ))
                cover = media.get("coverImage") or {}
                document["poster_url"] = cover.get("extraLarge") or cover.get("large") or ""
                document["banner_url"] = media.get("bannerImage") or ""
                document["rating"] = (media.get("averageScore") or 0) / 10 or None
                document["year"] = media.get("seasonYear")
                document["episodes"] = media.get("episodes")
                studios = (media.get("studios") or {}).get("nodes") or []
                document["studio"] = studios[0].get("name") if studios else None
                document["synopsis"] = clean_description(media.get("description"))
                document["status"] = media.get("status") or "UNKNOWN"
                document["format"] = media.get("format")
                genres = [g.lower() for g in (media.get("genres") or [])]
                document["categories"] = list(dict.fromkeys(["hindi"] + genres))
                document["is_trending"] = bool((media.get("averageScore") or 0) >= 80)
                character_edges = (media.get("characters") or {}).get("edges") or []
                document["gallery"] = list(dict.fromkeys(
                    edge["node"]["image"]["large"] for edge in character_edges
                    if edge.get("node", {}).get("image", {}).get("large")
                ))[:8]
            time.sleep(0.85)
        operations.append(UpdateOne(
            {"anime_id": document["anime_id"]},
            {"$set": document},
            upsert=True,
        ))
        print(f"[{index}/{total}] {item['title']} {'(hub)' if item['is_hub'] else ''}")
    if operations:
        result = collection.bulk_write(operations, ordered=False)
        print(f"Seed complete: matched={result.matched_count}, inserted={len(result.upserted_ids)}, modified={result.modified_count}")
    print(f"Collection: {database_name}.web_anime_catalog")
    client.close()

if __name__ == "__main__":
    main()
