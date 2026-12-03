"""Enrich the already-seeded private Lexi Anime catalogue with AniList metadata.

Telegram channel IDs are stored only in MongoDB's web_anime_catalog collection.
Do not add channel IDs to this public source file.
"""
import json
import os
import re
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pymongo import MongoClient, UpdateOne

QUERY = """
query ($search: String, $type: MediaType) {
  Media(search: $search, type: $type) {
    title { english romaji native }
    description(asHtml: false)
    coverImage { extraLarge large color }
    bannerImage averageScore seasonYear startDate { year }
    episodes status genres
    studios(isMain: true) { nodes { name } }
    trailer { thumbnail }
    characters(perPage: 8, sort: [ROLE, FAVOURITES_DESC]) {
      nodes { name { full } image { large } }
    }
  }
}
"""

def lookup(title):
    for media_type in ("ANIME", "MANGA"):
        body = json.dumps({"query": QUERY, "variables": {"search": title, "type": media_type}}).encode()
        req = urllib.request.Request(
            "https://graphql.anilist.co", data=body,
            headers={"Content-Type": "application/json", "Accept": "application/json",
                     "User-Agent": "LexiAnimeCatalog/1.0"},
        )
        for attempt in range(3):
            try:
                with urllib.request.urlopen(req, timeout=20) as response:
                    media = (json.loads(response.read().decode()).get("data") or {}).get("Media")
                if media:
                    return media
                break
            except urllib.error.HTTPError as exc:
                if exc.code == 429 and attempt < 2:
                    time.sleep(min(int(exc.headers.get("Retry-After", "5")), 30))
                    continue
                print(f"AniList HTTP {exc.code}: {title}")
                break
            except Exception as exc:
                if attempt == 2:
                    print(f"AniList error for {title}: {exc}")
                else:
                    time.sleep(2 * (attempt + 1))
        time.sleep(0.35)
    return None

def clean(value):
    return re.sub(r"\s+", " ", re.sub(r"<[^>]+>", " ", value or "")).strip()

def main():
    uri = os.getenv("MONGODB_URI")
    if not uri:
        raise SystemExit("MONGODB_URI environment variable is required")
    client = MongoClient(uri, serverSelectionTimeoutMS=15000, connectTimeoutMS=15000)
    col = client[os.getenv("DATABASE_NAME", "Search")]["web_anime_catalog"]
    seed_path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "catalog_seed_data.json")
    with open(seed_path, "r", encoding="utf-8") as source:
        seed_rows = json.load(source)
    seed_ops = []
    for row in seed_rows:
        is_hub = bool(row.get("is_hub"))
        chat_id = int(row["chat_id"])
        title = row["title"]
        categories = row.get("categories", [])
        doc = {
            "anime_id": row["anime_id"], "title": title, "is_hub": is_hub,
            "poster_url": "", "banner_url": "", "gallery": [],
            "rating": 9.8 if is_hub else 8.2, "year": 2026 if is_hub else 2024,
            "audio": "Hindi #Official", "quality": "480p • 720p • 1080p",
            "episodes": row.get("badge", "Hindi Official") if is_hub else "Hindi Official",
            "studio": "Lexi Anime Network" if is_hub else "Lexi Anime Archive",
            "status": "ACTIVE" if is_hub else "AVAILABLE",
            "genres": ["Official Hub", "Hindi Dub"] if is_hub else [x.title() for x in categories],
            "categories": categories, "is_trending": bool(row.get("is_trending")),
            "synopsis": row.get("synopsis") or (
                f"{title} Hindi Dub aur Multi-Quality mein Lexi Anime par available hai."
            ),
            "seasons": [{"season_no": 1, "label": "Direct Channel Access" if is_hub else "Season 1",
                         "telegram_channel_id": chat_id}],
            "metadata_seeded": is_hub, "updated_at": datetime.now(timezone.utc),
        }
        if row.get("anime_id") == "devil-may-cry":
            doc.update({
                "poster_url": "https://static.animecorner.me/2025/02/1739289822-04b2be45a69c66f4903c3c0556587912.jpg",
                "banner_url": "https://images.squarespace-cdn.com/content/v1/51b3dc8ee4b051b96ceb10de/1741629372248-SGPCRP32H7S79KOPWYBT/Screenshot%2B2025-03-10%2Bat%2B10.51.37%E2%80%AFAM.jpg",
                "year": 2025, "episodes": "2 Seasons · 16 Episodes",
                "studio": "Studio Mir", "status": "RELEASING",
                "genres": ["Action", "Adventure", "Fantasy", "Animation"],
                "synopsis": "A demon hunter named Dante is caught between sinister forces seeking to open a portal between the human and demon realms. Created by Adi Shankar and animated by Studio Mir.",
                "metadata_seeded": False,
            })
        if row.get("anilist_query"):
            doc["anilist_query"] = row["anilist_query"]
            doc["alt_titles"] = [row["anilist_query"]]
        if row.get("badge"):
            doc["badge"] = row["badge"]
        if row.get("theme_color"):
            doc["theme_color"] = row["theme_color"]
        seed_ops.append(UpdateOne({"anime_id": doc["anime_id"]}, {"$setOnInsert": doc}, upsert=True))
    if seed_ops:
        result = col.bulk_write(seed_ops, ordered=False)
        print(f"Base catalogue seed complete: {len(seed_rows)} records, {result.upserted_count} inserted")
    col.update_one(
        {"anime_id": "devil-may-cry"},
        {"$set": {
            "poster_url": "https://static.animecorner.me/2025/02/1739289822-04b2be45a69c66f4903c3c0556587912.jpg",
            "banner_url": "https://images.squarespace-cdn.com/content/v1/51b3dc8ee4b051b96ceb10de/1741629372248-SGPCRP32H7S79KOPWYBT/Screenshot%2B2025-03-10%2Bat%2B10.51.37%E2%80%AFAM.jpg",
            "metadata_seeded": False,
            "anilist_query": "Devil May Cry 2025 animated series",
            "synopsis": "A demon hunter named Dante is caught between sinister forces seeking to open a portal between the human and demon realms. Created by Adi Shankar and animated by Studio Mir.",
            "alt_titles": ["Devil May Cry 2025 animated series"],
        }},
    )
    # Retry records whose previous metadata lookup failed or left no poster.
    pending = list(col.find(
        {"is_hub": False, "$or": [
            {"metadata_seeded": {"$ne": True}},
            {"poster_url": {"$in": ["", None]}},
        ]},
        {"_id": 0, "anime_id": 1, "title": 1, "anilist_query": 1,
         "categories": 1, "is_trending": 1, "year": 1, "genres": 1,
         "studio": 1, "status": 1, "synopsis": 1},
    ))
    print(f"Existing catalogue records awaiting AniList metadata: {len(pending)}")
    metadata_ops = []
    for index, doc in enumerate(pending, 1):
        media = lookup(doc.get("anilist_query") or doc["title"])
        update = {"metadata_seeded": bool(media), "updated_at": datetime.now(timezone.utc)}
        if media:
            titles = media.get("title") or {}
            update["alt_titles"] = list(dict.fromkeys(
                value for value in (titles.get("english"), titles.get("romaji"),
                                    titles.get("native"), doc.get("anilist_query"))
                if value and value != doc["title"]
            ))
            cover = media.get("coverImage") or {}
            update["poster_url"] = cover.get("extraLarge") or cover.get("large") or ""
            update["theme_color"] = cover.get("color") or "#FF5E1A"
            update["banner_url"] = media.get("bannerImage") or ""
            score = media.get("averageScore")
            if score:
                update["rating"] = round(score / 10, 1)
            update["year"] = media.get("seasonYear") or (media.get("startDate") or {}).get("year") or doc.get("year")
            episodes = media.get("episodes")
            update["episodes"] = f"{episodes} EP" if episodes else "Full Series"
            update["status"] = media.get("status") or doc.get("status", "AVAILABLE")
            update["genres"] = (media.get("genres") or doc.get("genres", []))[:4]
            studios = (media.get("studios") or {}).get("nodes") or []
            if studios:
                update["studio"] = studios[0].get("name") or doc.get("studio")
            description = clean(media.get("description"))
            if description:
                update["synopsis"] = description[:480] + ("..." if len(description) > 480 else "")
            trailer = media.get("trailer") or {}
            gallery = []
            if update["banner_url"]:
                gallery.append({"url": update["banner_url"], "label": "Official Key Banner"})
            if trailer.get("thumbnail"):
                gallery.append({"url": trailer["thumbnail"], "label": "Trailer Preview"})
            for character in (media.get("characters") or {}).get("nodes") or []:
                image = (character.get("image") or {}).get("large")
                name = (character.get("name") or {}).get("full") or "Character"
                if image:
                    gallery.append({"url": image, "label": name})
            update["gallery"] = gallery[:8]
            update["is_trending"] = bool(doc.get("is_trending") or (score and score >= 80))
        metadata_ops.append(UpdateOne({"anime_id": doc["anime_id"]}, {"$set": update}))
        if len(metadata_ops) >= 25:
            col.bulk_write(metadata_ops, ordered=False)
            metadata_ops.clear()
        print(f"[{index}/{len(pending)}] {'OK' if media else 'FALLBACK'} | {doc['title']}")
        time.sleep(0.5)
    if metadata_ops:
        col.bulk_write(metadata_ops, ordered=False)
    print("Metadata enrichment complete; private Telegram mappings were left untouched.")
    client.close()

if __name__ == "__main__":
    main()
