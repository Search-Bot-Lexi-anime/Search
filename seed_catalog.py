"""Enrich the existing private Lexi Anime MongoDB catalogue with AniList artwork.
Channel IDs are already stored in MongoDB and are deliberately not present in this script.
Run automatically on first app startup, or manually with: python seed_catalog.py
"""
import os
import re
import time
import json
import urllib.error
import urllib.request
from datetime import datetime, timezone

from pymongo import MongoClient

ANILIST_URL = "https://graphql.anilist.co"
QUERY = """
query ($search: String) {
  Media(search: $search, type: ANIME) {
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

def lookup_anilist(title):
    body = json.dumps({"query": QUERY, "variables": {"search": title}}).encode("utf-8")
    req = urllib.request.Request(
        ANILIST_URL,
        data=body,
        headers={"Content-Type": "application/json", "Accept": "application/json",
                 "User-Agent": "LexiAnimeCatalog/1.0"},
        method="POST",
    )
    for attempt in range(3):
        try:
            with urllib.request.urlopen(req, timeout=20) as response:
                payload = json.loads(response.read().decode("utf-8"))
            return (payload.get("data") or {}).get("Media") or {}
        except (urllib.error.URLError, TimeoutError, json.JSONDecodeError):
            if attempt == 2:
                print("AniList lookup failed:", title)
                return {}
            time.sleep(2 * (attempt + 1))

def clean_text(value):
    return re.sub(r"\s+", " ", re.sub(r"<[^>]+>", " ", value or "")).strip()

def main():
    uri = os.getenv("MONGODB_URI")
    if not uri:
        raise SystemExit("MONGODB_URI environment variable is required")
    db_name = os.getenv("DATABASE_NAME", "Search")
    client = MongoClient(uri, serverSelectionTimeoutMS=15000, connectTimeoutMS=15000)
    collection = client[db_name]["web_anime_catalog"]
    anime_docs = list(collection.find(
        {"is_hub": False, "metadata_seeded": {"$ne": True}},
        {"_id": 0, "anime_id": 1, "title": 1, "anilist_query": 1,
         "categories": 1, "is_trending": 1},
    ))
    print("AniList metadata records to enrich:", len(anime_docs))
    for position, item in enumerate(anime_docs, 1):
        media = lookup_anilist(item.get("anilist_query") or item["title"])
        update = {"metadata_seeded": True, "updated_at": datetime.now(timezone.utc)}
        if media:
            titles = media.get("title") or {}
            update["alt_titles"] = list(dict.fromkeys(
                value for value in (titles.get("english"), titles.get("romaji"), titles.get("native"))
                if value and value != item["title"]
            ))
            cover = media.get("coverImage") or {}
            update["poster_url"] = cover.get("extraLarge") or cover.get("large") or ""
            update["banner_url"] = media.get("bannerImage") or ""
            score = media.get("averageScore")
            update["rating"] = round(score / 10, 1) if score else None
            update["year"] = media.get("seasonYear")
            update["episodes"] = media.get("episodes")
            studios = (media.get("studios") or {}).get("nodes") or []
            update["studio"] = studios[0].get("name") if studios else None
            update["synopsis"] = clean_text(media.get("description"))
            update["status"] = media.get("status") or "UNKNOWN"
            update["format"] = media.get("format")
            update["genres"] = media.get("genres") or []
            update["categories"] = list(dict.fromkeys(
                item.get("categories", []) + ["hindi"] +
                [genre.lower() for genre in update["genres"]]
            ))
            update["is_trending"] = bool(item.get("is_trending", False) or (score and score >= 80))
            edges = (media.get("characters") or {}).get("edges") or []
            update["gallery"] = list(dict.fromkeys(
                edge["node"]["image"]["large"] for edge in edges
                if edge.get("node", {}).get("image", {}).get("large")
            ))[:8]
        collection.update_one({"anime_id": item["anime_id"]}, {"$set": update})
        print(f"[{position}/{len(anime_docs)}] {item['title']}")
        time.sleep(0.85)
    print("AniList metadata enrichment complete.")
    client.close()

if __name__ == "__main__":
    main()
