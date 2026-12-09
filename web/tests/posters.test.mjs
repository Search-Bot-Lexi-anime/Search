import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

import { posterFiles, repositoryPosterFilename, repositoryPosterSrc } from "../src/lib/posterRepository.ts";

const posterComponent = await readFile(new URL("../src/components/PosterImage.tsx", import.meta.url),"utf8");

test("poster manifest maps all 141 catalogue IDs to unique current repository files", () => {
 assert.equal(Object.keys(posterFiles).length,141);
 const values = Object.values(posterFiles);
 assert.equal(values.filter(name => name.endsWith(".webp")).length,140);
 assert.equal(values.filter(name => name.endsWith(".png")).length,1);
 assert.equal(new Set(values).size,141);
 for (const [id,filename] of Object.entries(posterFiles)) {
  assert.ok(filename.endsWith(".webp") || filename.endsWith(".png"));
  assert.ok(!filename.includes("/") && !filename.includes(String.fromCharCode(92)));
  assert.equal(repositoryPosterFilename(id),filename);
  assert.equal(repositoryPosterSrc(id), "https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters/"+encodeURIComponent(filename));
 }
 assert.equal(repositoryPosterFilename("black-clover-sword-of-the-wizard-king"),"Black Clover Sword of the Wizard King.webp");
 assert.equal(repositoryPosterFilename("lookism"),"Lookism.webp");
 assert.equal(repositoryPosterFilename("mushoku-tensei-jobless-reincarnation"),"Mushoku Tensei Jobless Reincarnation.webp");
});

test("poster rendering has no third-party source or MongoDB fallback", () => {
 assert.ok(posterComponent.includes("repositoryPosterSrc(animeId)"));
 assert.ok(posterComponent.includes("PLACEHOLDER"));
 assert.ok(!posterComponent.includes("fallbackUrl"));
 assert.ok(!posterComponent.includes("poster_url"));
 assert.ok(!posterComponent.includes("fetch("));
});

const miniClient = await readFile(new URL("../src/app/app/MiniAppClient.tsx", import.meta.url),"utf8");
const animePage = await readFile(new URL("../src/app/anime/[anime_id]/page.tsx", import.meta.url),"utf8");
const manager = await readFile(new URL("../src/app/manage/ManageClient.tsx", import.meta.url),"utf8");
const miniCss = await readFile(new URL("../src/app/app/mini.css", import.meta.url),"utf8");

test("homepage hero and in-app detail use repository-backed landscape banners", () => {
  assert.ok(miniClient.includes("repositoryBannerSrc"));
  assert.match(miniClient, /src=\\{heroBannerSrc\\}/);
  assert.match(miniClient, /src=\\{selectedBannerSrc\\}/);
  assert.doesNotMatch(miniClient, /src=\\{heroAnime\\.banner_url\\}/);
  assert.doesNotMatch(miniClient, /src=\\{selected\\.banner_url\\}/);
});

test("standalone anime backdrop and social preview use repository banner mapping", () => {
  assert.ok(animePage.includes("repositoryBannerSrc"));
  assert.match(animePage, /src=\\{bannerSrc\\}/);
  assert.match(animePage, /const image = repositoryBannerSrc\\(anime\\.anime_id\\)/);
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
