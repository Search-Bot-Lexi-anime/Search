"""One-time seeder for the Lexi Anime website catalogue.
Reads the exact channel mapping in catalog_seed.json and enriches each anime
with AniList artwork, synopsis, rating, year, episodes, studio and gallery.
Only writes web_anime_catalog; existing bot collections are untouched.
"""
import json, os, re, time, urllib.request, urllib.error
from datetime import datetime, timezone
from pathlib import Path
from pymongo import MongoClient, UpdateOne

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
    data = json.dumps({"query": QUERY, "variables": {"search": title}}).encode()
    req = urllib.request.Request(
        ANILIST_URL, data=data,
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
                print("AniList lookup failed for:", title)
                return {}
            time.sleep(2 * (attempt + 1))

def clean_text(value):
    return re.sub(r"\s+", " ", re.sub(r"<[^>]+>", " ", value or "")).strip()

def main():
    uri = os.getenv("MONGODB_URI")
    if not uri:
        raise SystemExit("MONGODB_URI environment variable is required")
    db_name = os.getenv("DATABASE_NAME", "Search")
    source = json.loads(Path(__file__).with_name("catalog_seed.json").read_text(encoding="utf-8"))
    client = MongoClient(uri, serverSelectionTimeoutMS=15000, connectTimeoutMS=15000)
    collection = client[db_name]["web_anime_catalog"]
    collection.create_index("anime_id", unique=True, name="web_anime_id_unique")
    collection.create_index([("is_hub", 1), ("title", 1)], name="web_catalog_listing")
    ops = []
    for position, item in enumerate(source, 1):
        doc = {
            "anime_id": item["anime_id"], "title": item["title"],
            "alt_titles": [], "anilist_query": item.get("search_title", ""),
            "poster_url": "", "banner_url": "", "gallery": [],
            "rating": None, "year": None, "episodes": None, "studio": None,
            "audio": "Hindi #Official", "quality": "480p • 720p • 1080p",
            "categories": list(dict.fromkeys(item.get("categories", []) + ["hindi"])) if not item["is_hub"] else ["hub"],
            "genres": [], "is_trending": bool(item.get("is_trending", False)), "synopsis": item.get("synopsis", ""),
            "status": "AVAILABLE" if item["is_hub"] else "UNKNOWN",
            "format": None, "is_hub": item["is_hub"],
            "hub_type": item.get("hub_type"), "badge": item.get("badge", "HINDI DUB"),
            "theme_color": item.get("theme_color", "#FF5E1A"),
            "seasons": [{"season_no": 1, "label": "Open Channel",
                         "telegram_channel_id": item["chat_id"]}],
            "updated_at": datetime.now(timezone.utc),
        }
        if not item["is_hub"]:
            media = lookup_anilist(item["search_title"])
            if media:
                titles = media.get("title") or {}
                doc["alt_titles"] = list(dict.fromkeys(
                    t for t in (titles.get("english"), titles.get("romaji"), titles.get("native"))
                    if t and t != item["title"]
                ))
                cover = media.get("coverImage") or {}
                doc["poster_url"] = cover.get("extraLarge") or cover.get("large") or ""
                doc["banner_url"] = media.get("bannerImage") or ""
                score = media.get("averageScore")
                doc["rating"] = round(score / 10, 1) if score else None
                doc["year"] = media.get("seasonYear")
                doc["episodes"] = media.get("episodes")
                studios = (media.get("studios") or {}).get("nodes") or []
                doc["studio"] = studios[0].get("name") if studios else None
                doc["synopsis"] = clean_text(media.get("description"))
                doc["status"] = media.get("status") or "UNKNOWN"
                doc["format"] = media.get("format")
                doc["genres"] = media.get("genres") or []
                doc["categories"] = list(dict.fromkeys(
                    item.get("categories", []) + ["hindi"] + [g.lower() for g in doc["genres"]]
                ))
                doc["is_trending"] = bool(item.get("is_trending", False) or (score and score >= 80))
                edges = (media.get("characters") or {}).get("edges") or []
                doc["gallery"] = list(dict.fromkeys(
                    e["node"]["image"]["large"] for e in edges
                    if e.get("node", {}).get("image", {}).get("large")
                ))[:8]
            time.sleep(0.85)
        ops.append(UpdateOne({"anime_id": doc["anime_id"]}, {"$set": doc}, upsert=True))
        print(f"[{position}/{len(source)}] {item['title']}")
    result = collection.bulk_write(ops, ordered=False)
    print(f"Catalogue seeded: {len(source)} records; inserted={len(result.upserted_ids)}, modified={result.modified_count}")
    client.close()

if __name__ == "__main__":
    main()
