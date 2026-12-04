"""Enrich existing anime catalogue records from AniList and Jikan.
Only updates records already in MongoDB; never inserts or deletes catalogue entries.
"""
import difflib
import json
import os
import re
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timezone

from pymongo import MongoClient

ANILIST_QUERY = """
query ($search: String) {
  Media(search: $search, type: ANIME, sort: [SEARCH_MATCH, POPULARITY_DESC]) {
    title { english romaji native }
    description(asHtml: false)
    coverImage { extraLarge large color }
    bannerImage averageScore seasonYear startDate { year }
    episodes status genres
    studios(isMain: true) { nodes { name } }
    trailer { id site }
    characters(perPage: 10, sort: [ROLE, FAVOURITES_DESC]) {
      nodes { name { full } image { large } }
    }
  }
}
"""

def normalize(value):
    value = str(value or "").casefold()
    value = re.sub(r"\b(?:19|20)\d{2}\b", " ", value)
    value = re.sub(r"[^a-z0-9]+", " ", value)
    return " ".join(value.split())

def title_candidates(doc):
    title = str(doc.get("title") or "").strip()
    query = str(doc.get("anilist_query") or "").strip()
    values = [query, title]
    values.extend(re.sub(pattern, "", title, flags=re.I).strip() for pattern in (
        r"\b(?:anime|animated series|tv series)\b",
        r"\s*\(.*?\)\s*$",
        r"\s*[-:|].*$",
    ))
    seen, result = set(), []
    for value in values:
        key = normalize(value)
        if key and key not in seen:
            seen.add(key)
            result.append(value)
    return result[:6]

def request_json(url, payload=None, headers=None, timeout=22):
    body = json.dumps(payload).encode() if payload is not None else None
    request_headers = {"Accept": "application/json", "User-Agent": "LexiAnimeCatalog/2.0"}
    if body is not None:
        request_headers["Content-Type"] = "application/json"
    request_headers.update(headers or {})
    req = urllib.request.Request(url, data=body, headers=request_headers)
    with urllib.request.urlopen(req, timeout=timeout) as response:
        return json.loads(response.read().decode("utf-8"))

def anilist_lookup(candidates):
    for title in candidates:
        try:
            payload = request_json(
                "https://graphql.anilist.co",
                {"query": ANILIST_QUERY, "variables": {"search": title}},
            )
            media = (payload.get("data") or {}).get("Media")
            if media:
                returned_titles = media.get("title") or {}
                names = [returned_titles.get("english"), returned_titles.get("romaji"), returned_titles.get("native")]
                target = normalize(title)
                score = max(
                    [difflib.SequenceMatcher(None, target, normalize(name)).ratio()
                     for name in names if name] or [0]
                )
                if target and (score >= 0.78 or any(target == normalize(name) for name in names if name)):
                    return ("anilist", media)
                print(f"AniList title mismatch ({score:.2f}); skipped: {title}")
        except urllib.error.HTTPError as exc:
            print(f"AniList HTTP {exc.code}: {title}")
            if exc.code == 429:
                time.sleep(3)
        except Exception as exc:
            print(f"AniList lookup failed for {title}: {exc}")
        time.sleep(0.45)
    return None

def jikan_lookup(candidates):
    for title in candidates:
        try:
            query = urllib.parse.urlencode({"q": title, "limit": 8, "sfw": "true"})
            payload = request_json("https://api.jikan.moe/v4/anime?" + query)
            rows = (payload or {}).get("data") or []
            target = normalize(title)
            ranked = []
            for row in rows:
                names = [row.get("title"), row.get("title_english"), row.get("title_japanese")]
                names.extend(item.get("title") for item in row.get("titles") or [])
                scores = [difflib.SequenceMatcher(None, target, normalize(name)).ratio()
                          for name in names if name]
                score = max(scores or [0])
                if target and any(normalize(name) == target for name in names if name):
                    score = 1.0
                ranked.append((score, row))
            if ranked:
                score, best = max(ranked, key=lambda item: item[0])
                if score >= 0.78:
                    return ("jikan", best)
        except urllib.error.HTTPError as exc:
            print(f"Jikan HTTP {exc.code}: {title}")
            if exc.code == 429:
                time.sleep(3.5)
        except Exception as exc:
            print(f"Jikan lookup failed for {title}: {exc}")
        time.sleep(0.85)
    return None

def clean(value):
    value = re.sub(r"<[^>]+>", " ", str(value or ""))
    value = re.sub(r"\s+", " ", value).strip()
    return value

def is_truncated_synopsis(value):
    return bool(re.search(r"(?:\.\.\.|…)\s*$", clean(value)))

def is_placeholder_synopsis(value):
    value = clean(value)
    return not value or bool(re.search(r"available in the catalogue", value, re.I))

def build_update(source, media, existing):
    update = {"updated_at": datetime.now(timezone.utc)}
    if source == "anilist":
        titles = media.get("title") or {}
        aliases = [titles.get("english"), titles.get("romaji"), titles.get("native")]
        update["alt_titles"] = list(dict.fromkeys(
            value for value in aliases if value and value != existing.get("title")
        ))
        cover = media.get("coverImage") or {}
        poster = cover.get("extraLarge") or cover.get("large")
        banner = media.get("bannerImage")
        if poster:
            update["poster_url"] = poster
        if banner:
            update["banner_url"] = banner
        if cover.get("color"):
            update["theme_color"] = cover["color"]
        score = media.get("averageScore")
        if score:
            update["rating"] = round(float(score) / 10, 1)
        year = media.get("seasonYear") or (media.get("startDate") or {}).get("year")
        if year:
            update["year"] = int(year)
        if media.get("episodes"):
            update["episodes"] = f'{media["episodes"]} EP'
        if media.get("status"):
            update["status"] = media["status"]
        if media.get("genres"):
            update["genres"] = media["genres"][:8]
        studios = (media.get("studios") or {}).get("nodes") or []
        if studios and studios[0].get("name"):
            update["studio"] = studios[0]["name"]
        synopsis = clean(media.get("description"))
        if synopsis:
            update["synopsis"] = synopsis[:1800]
        trailer = media.get("trailer") or {}
        if trailer.get("id") and trailer.get("site"):
            update["trailer"] = {"id": str(trailer["id"]), "site": str(trailer["site"]).lower()}
        gallery = []
        if poster:
            gallery.append({"url": poster, "label": "Official Anime Poster", "source": "anilist-poster"})
        if banner:
            gallery.append({"url": banner, "label": "Official Anime Banner", "source": "anilist-banner"})
        for character in (media.get("characters") or {}).get("nodes") or []:
            image = (character.get("image") or {}).get("large")
            name = (character.get("name") or {}).get("full") or "Character Artwork"
            if image:
                gallery.append({"url": image, "label": name, "source": "anilist-character"})
        # Replace the gallery every refresh so legacy manga/fan-art entries cannot survive.
        update["gallery"] = gallery[:10]
    else:
        aliases = [media.get("title_english"), media.get("title"), media.get("title_japanese")]
        aliases.extend(item.get("title") for item in media.get("titles") or [])
        update["alt_titles"] = list(dict.fromkeys(
            value for value in aliases if value and value != existing.get("title")
        ))
        images = media.get("images") or {}
        image = images.get("webp") or images.get("jpg") or {}
        poster = image.get("large_image_url") or image.get("image_url")
        if poster:
            update["poster_url"] = poster
        if media.get("score"):
            update["rating"] = round(float(media["score"]), 1)
        year = media.get("year") or ((media.get("aired") or {}).get("prop") or {}).get("from", {}).get("year")
        if year:
            update["year"] = int(year)
        if media.get("episodes"):
            update["episodes"] = f'{media["episodes"]} EP'
        if media.get("status"):
            update["status"] = str(media["status"]).upper()
        genres = [item.get("name") for item in (media.get("genres") or []) if item.get("name")]
        if genres:
            update["genres"] = genres[:8]
        studios = [item.get("name") for item in (media.get("studios") or []) if item.get("name")]
        if studios:
            update["studio"] = ", ".join(studios[:2])
        synopsis = clean(media.get("synopsis"))
        if synopsis:
            update["synopsis"] = synopsis[:1800]
        trailer = media.get("trailer") or {}
        youtube_id = trailer.get("youtube_id")
        if youtube_id:
            update["trailer"] = {"id": str(youtube_id), "site": "youtube"}
    return update

def merge_missing_fields(existing, candidate):
    """Fill missing or visibly incomplete metadata without overwriting valid catalogue data."""
    patch = {}
    for field in ("poster_url", "banner_url", "rating", "year", "episodes",
                  "studio", "genres", "gallery", "alt_titles", "status", "trailer"):
        value = candidate.get(field)
        if value in (None, "", [], 0):
            continue
        current = existing.get(field)
        missing = current is None or current == "" or current == []
        if field == "studio":
            missing = missing or str(current).strip().casefold() == "lexi archive"
        elif field == "episodes":
            missing = missing or str(current).strip().casefold() == "full series"
        elif field in ("rating", "year"):
            try:
                missing = missing or float(current or 0) <= 0
            except (TypeError, ValueError):
                missing = True
        if missing:
            patch[field] = value

    old_synopsis = clean(existing.get("synopsis"))
    new_synopsis = clean(candidate.get("synopsis"))
    if (is_placeholder_synopsis(old_synopsis) or is_truncated_synopsis(old_synopsis)) and new_synopsis and not is_truncated_synopsis(new_synopsis):
        patch["synopsis"] = new_synopsis[:1800]

    merged = dict(existing)
    merged.update(patch)
    required = ("poster_url", "banner_url", "rating", "year", "episodes", "studio", "genres")
    complete = all(merged.get(field) not in (None, "", [], 0) for field in required)
    complete = complete and not is_placeholder_synopsis(merged.get("synopsis")) and not is_truncated_synopsis(merged.get("synopsis"))
    patch["metadata_seeded"] = bool(complete)
    patch["updated_at"] = candidate.get("updated_at", datetime.now(timezone.utc))
    return patch

def needs_refresh_filter():
    return {"is_hub": {"$ne": True}, "$or": [
        {"metadata_seeded": {"$ne": True}},
        {"poster_url": {"$in": ["", None]}},
        {"banner_url": {"$in": ["", None]}},
        {"synopsis": {"$in": ["", None]}},
        {"synopsis": {"$regex": "available in the catalogue", "$options": "i"}},
        {"synopsis": {"$regex": "(\\.\\.\\.|…)\\s*$"}},
        {"year": {"$in": ["", None, 0]}},
        {"episodes": {"$in": ["", None, "Full Series"]}},
        {"studio": {"$in": ["", None, "Lexi Archive"]}},
        {"genres": {"$in": [[], None]}},
        {"rating": {"$in": [None, 0, ""]}},
        {"studio": {"$in": [None, ""]}},
        {"gallery": {"$in": [[], None]}},
    ]}

def main():
    uri = os.getenv("MONGODB_URI")
    if not uri:
        raise SystemExit("MONGODB_URI environment variable is required")
    client = MongoClient(uri, serverSelectionTimeoutMS=15000, connectTimeoutMS=15000)
    col = client[os.getenv("DATABASE_NAME", "Search")]["web_anime_catalog"]
    pending = list(col.find(needs_refresh_filter(), {
        "_id": 0, "anime_id": 1, "title": 1, "anilist_query": 1,
        "year": 1, "genres": 1, "studio": 1, "status": 1,
    }).sort("title", 1))
    print(f"Existing catalogue records needing metadata refresh: {len(pending)}")
    for index, doc in enumerate(pending, 1):
        candidates = title_candidates(doc)
        match = anilist_lookup(candidates)
        if not match:
            match = jikan_lookup(candidates)
        if match:
            source, media = match
            update = build_update(source, media, doc)
            # AniList can return a valid title match without a synopsis. Keep its
            # richer artwork/character data, but fill the missing English synopsis
            # from Jikan when available.
            if source == "anilist" and (not clean(media.get("description")) or is_truncated_synopsis(media.get("description"))):
                fallback = jikan_lookup(candidates)
                fallback_synopsis = clean(fallback[1].get("synopsis")) if fallback else ""
                if fallback_synopsis and not is_truncated_synopsis(fallback_synopsis):
                    update["synopsis"] = fallback_synopsis[:1800]
            safe_update = merge_missing_fields(doc, update)
            result = col.update_one({"anime_id": doc["anime_id"]}, {"$set": safe_update})
            status = "UPDATED" if result.matched_count else "MISSING"
        else:
            col.update_one({"anime_id": doc["anime_id"]}, {"$set": {
                "metadata_seeded": False, "metadata_lookup_attempted_at": datetime.now(timezone.utc)
            }})
            status = "NO MATCH"
        print(f"[{index}/{len(pending)}] {status} | {doc.get('title')}")
        time.sleep(0.9)
    print("Metadata refresh finished; existing catalogue records only.")
    client.close()

if __name__ == "__main__":
    main()
