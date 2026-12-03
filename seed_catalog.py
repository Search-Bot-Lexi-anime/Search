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
from pymongo import MongoClient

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
    return re.sub(r"\\s+", " ", re.sub(r"<[^>]+>", " ", value or "")).strip()

def main():
    uri = os.getenv("MONGODB_URI")
    if not uri:
        raise SystemExit("MONGODB_URI environment variable is required")
    client = MongoClient(uri, serverSelectionTimeoutMS=15000, connectTimeoutMS=15000)
    col = client[os.getenv("DATABASE_NAME", "Search")]["web_anime_catalog"]
    pending = list(col.find(
        {"is_hub": False, "metadata_seeded": {"$ne": True}},
        {"_id": 0, "anime_id": 1, "title": 1, "anilist_query": 1,
         "categories": 1, "is_trending": 1, "year": 1, "genres": 1,
         "studio": 1, "status": 1, "synopsis": 1},
    ))
    print(f"Existing catalogue records awaiting AniList metadata: {len(pending)}")
    for index, doc in enumerate(pending, 1):
        media = lookup(doc.get("anilist_query") or doc["title"])
        update = {"metadata_seeded": True, "updated_at": datetime.now(timezone.utc)}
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
        col.update_one({"anime_id": doc["anime_id"]}, {"$set": update})
        print(f"[{index}/{len(pending)}] {'OK' if media else 'FALLBACK'} | {doc['title']}")
        time.sleep(0.5)
    print("Metadata enrichment complete; private Telegram mappings were left untouched.")
    client.close()

if __name__ == "__main__":
    main()
