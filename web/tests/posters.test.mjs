import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

import { posterFiles, repositoryPosterFilename, repositoryPosterSrc } from "../src/lib/posterRepository.ts";

const posterComponent = await readFile(new URL("../src/components/PosterImage.tsx", import.meta.url),"utf8");

test("poster manifest has all 141 verified repository-only file paths", () => {
 assert.equal(Object.keys(posterFiles).length,141);
 for (const [id,filename] of Object.entries(posterFiles)) {
  assert.ok(filename.endsWith(".jpg") || filename.endsWith(".png") || filename.endsWith(".webp"));
  assert.ok(!filename.includes("/") && !filename.includes(String.fromCharCode(92)));
  assert.equal(repositoryPosterFilename(id),filename);
  assert.equal(repositoryPosterSrc(id), "https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters/"+encodeURIComponent(filename));
 }
 assert.equal(repositoryPosterFilename("black-clover-sword-of-the-wizard-king"),"Black Clover Sword of the Wizard King Poster.jpg");
 assert.equal(repositoryPosterSrc("black-clover-sword-of-the-wizard-king"),"https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters/Black%20Clover%20Sword%20of%20the%20Wizard%20King%20Poster.jpg");
});

test("poster rendering has no third-party source or MongoDB fallback", () => {
 assert.ok(posterComponent.includes("repositoryPosterSrc(animeId)"));
 assert.ok(posterComponent.includes("PLACEHOLDER"));
 assert.ok(!posterComponent.includes("fallbackUrl"));
 assert.ok(!posterComponent.includes("poster_url"));
 assert.ok(!posterComponent.includes("fetch("));
});

const miniClient = await readFile(
  new URL("../src/app/app/MiniAppClient.tsx", import.meta.url),
  "utf8",
);
const animePage = await readFile(
  new URL("../src/app/anime/[anime_id]/page.tsx", import.meta.url),
  "utf8",
);
const manager = await readFile(
  new URL("../src/app/manage/ManageClient.tsx", import.meta.url),
  "utf8",
);
const miniCss = await readFile(
  new URL("../src/app/app/mini.css", import.meta.url),
  "utf8",
);

test("homepage hero and in-app detail use dedicated mobile and desktop banners", () => {
  assert.match(miniClient, /srcSet=\{heroAnime\.mobile_banner_url\}\/?>\s*<img src=\{heroAnime\.banner_url\}/);
  assert.match(miniClient, /srcSet=\{selected\.mobile_banner_url\}\/?>\s*<img src=\{selected\.banner_url\}/);
  assert.doesNotMatch(miniClient, /mobile_banner_url\s*\|\|\s*[^}]*poster_url/);
});

test("standalone anime backdrop uses only the dedicated banner fields", () => {
  assert.match(animePage, /srcSet=\{anime\.mobile_banner_url\}\/?>\s*<img className="anime-backdrop" src=\{anime\.banner_url\}/);
  assert.doesNotMatch(animePage, /mobile_banner_url\s*\|\|\s*[^}]*poster_url/);
});

test("owner manager is banner-only and uses repository poster mapping", () => {
  assert.doesNotMatch(manager, /refresh-visuals|refreshVisuals|Refresh visuals/);
  assert.ok(manager.includes("repositoryPosterFilename"));
  assert.ok(manager.includes("delete payload.poster_url;delete payload.poster_source"));
  assert.ok(manager.includes("<PosterImage animeId={x.anime_id}"));
  assert.ok(!manager.includes('field("Portrait poster URL'));
  for (const field of ["banner_source", "mobile_banner_source"]) {
    assert.match(manager, new RegExp(field));
  }
});

test("catalog poster frames use the requested 9:16 portrait ratio", () => {
  assert.match(miniCss, /\.mini-card-image\s*\{\s*aspect-ratio:\s*9\/16/);
  assert.match(miniCss, /\.mini-poster\s*\{\s*aspect-ratio:\s*9\/16/);
});
