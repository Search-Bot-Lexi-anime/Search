"""Refresh metadata for anime records already stored in MongoDB.

This job never seeds catalogue records or contains anime/channel records in source.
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
    trailer { id site thumbnail }
    characters(perPage: 8, sort: [ROLE, FAVOURITES_DESC]) {
      nodes { name { full } image { large } }
    }
  }
}
"""

def lookup(title):
    candidates = [str(title or "").strip()]
    without_year = re.sub(r"\\b(?:19|20)\\d{2}\\b.*$", "", candidates[0]).strip()
    without_suffix = re.sub(r"\\b(?:animated series|anime|tv series)\\b", "", candidates[0], flags=re.I).strip()
    candidates.extend([without_year, without_suffix])
    candidates = list(dict.fromkeys(value for value in candidates if value))
    for search_title in candidates:
        for media_type in ("ANIME", "MANGA"):
            body = json.dumps({"query": QUERY, "variables": {"search": search_title, "type": media_type}}).encode()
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
                    print(f"AniList HTTP {exc.code}: {search_title}")
                    break
                except Exception as exc:
                    if attempt == 2:
                        print(f"AniList error for {search_title}: {exc}")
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
    pending = list(col.find(
        {"is_hub": False, "$or": [
            {"metadata_seeded": {"$ne": True}},
            {"poster_url": {"$in": ["", None]}},
            {"banner_url": {"$in": ["", None]}},
            {"synopsis": {"$in": ["", None]}},
            {"year": {"$in": ["", None, 0]}},
            {"episodes": {"$in": ["", None]}},
            {"studio": {"$in": ["", None]}},
            {"genres": {"$in": [[], None]}},
        ]},
        {"_id": 0, "anime_id": 1, "title": 1, "anilist_query": 1,
         "year": 1, "genres": 1, "studio": 1, "status": 1},
    ))
    print(f"Existing catalogue records awaiting AniList metadata: {len(pending)}")
    for index, doc in enumerate(pending, 1):
        media = lookup(doc.get("anilist_query") or doc["title"])
        update = {"metadata_seeded": bool(media), "updated_at": datetime.now(timezone.utc)}
        if media:
            titles = media.get("title") or {}
            update["alt_titles"] = list(dict.fromkeys(
                value for value in (titles.get("english"), titles.get("romaji"), titles.get("native"))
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
            if trailer.get("id") and trailer.get("site"):
                update["trailer"] = {"id": str(trailer["id"]), "site": str(trailer["site"]).lower()}
            gallery = []
            if update["banner_url"]:
                gallery.append({"url": update["banner_url"], "label": "Official Key Banner"})
            for character in (media.get("characters") or {}).get("nodes") or []:
                image = (character.get("image") or {}).get("large")
                name = (character.get("name") or {}).get("full") or "Character"
                if image:
                    gallery.append({"url": image, "label": name})
            update["gallery"] = gallery[:8]
        col.update_one({"anime_id": doc["anime_id"]}, {"$set": update})
        print(f"[{index}/{len(pending)}] {'OK' if media else 'PENDING'} | {doc['title']}")
        time.sleep(0.5)
    print("Existing catalogue metadata refresh complete; no catalogue records were inserted or deleted.")
    client.close()

if __name__ == "__main__":
    main()
