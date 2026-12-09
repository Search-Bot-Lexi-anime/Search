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
 assert.equal(repositoryPosterFilename("mushoku-tensei-jobless-reincarnation"),"mushoku Tensei.webp");
 assert.equal(repositoryPosterFilename("demon-slayer-mugen-train"),"Demon Slayer - The Movie (Mugen Train).webp");
 assert.equal(repositoryPosterFilename("even-given-the-worthless-appraiser-class-i-m-actually-the-strongest"),"Even Given the Worthless Appraiser Class.webp");
 assert.equal(repositoryPosterFilename("even-though-i-m-a-super-timid-noble-girl-i-accepted-the-bet-from-my-cunning-fianc"),"Even Though I'm a Super Timid Noble Girl.webp");
 assert.equal(repositoryPosterFilename("i-got-a-cheat-skill-in-another-world-and-became-unrivaled-in-the-real-world-too"),"I Got a Cheat Skill in Another World.webp");
 assert.equal(repositoryPosterFilename("lookism"),"lookismm.webp");
});

test("poster rendering has no third-party source or MongoDB fallback", () => {
 assert.ok(posterComponent.includes("repositoryPosterSrc(animeId)"));
 assert.ok(posterComponent.includes("PLACEHOLDER"));
 assert.ok(!posterComponent.includes("LEXI%20ANIME"));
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
  assert.ok(miniClient.includes('media="(orientation: landscape)" srcSet={heroBannerSrc||heroPosterSrc||undefined}'));
  assert.ok(miniClient.includes("src={heroPosterSrc||undefined}"));
  assert.ok(miniClient.includes("src={selectedBannerSrc}"));
  assert.ok(!miniClient.includes("src={heroAnime.banner_url}"));
  assert.ok(!miniClient.includes("src={selected.banner_url}"));
});

test("standalone anime backdrop and social preview use repository banner mapping", () => {
  assert.ok(animePage.includes("repositoryBannerSrc"));
  assert.ok(animePage.includes("src={bannerSrc}"));
  assert.ok(animePage.includes("const image = repositoryBannerSrc(anime.anime_id)"));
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
