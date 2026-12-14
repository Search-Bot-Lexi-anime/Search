import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { BANNERS_BASE, bannerFiles, repositoryBannerFilename, repositoryBannerSrc } from "../src/lib/bannerRepository.ts";

const miniClient = await readFile(new URL("../src/app/app/MiniAppClient.tsx", import.meta.url), "utf8");
const animePage = await readFile(new URL("../src/app/anime/[anime_id]/page.tsx", import.meta.url), "utf8");

test("banner manifest maps every catalogue entry to a unique WebP in Banners/banners", () => {
  assert.equal(Object.keys(bannerFiles).length, 152);
  const values = Object.values(bannerFiles);
  assert.equal(values.length, 152);
  assert.equal(new Set(values).size, 152);
  for (const [id, filename] of Object.entries(bannerFiles)) {
    assert.ok(filename.endsWith(".webp"), filename);
    assert.ok(!filename.includes("/") && !filename.includes(String.fromCharCode(92)), filename);
    assert.equal(repositoryBannerFilename(id), filename);
    assert.equal(repositoryBannerSrc(id), BANNERS_BASE + encodeURIComponent(filename));
  }
  assert.equal(repositoryBannerFilename("magic-maker-how-to-make-magic-in-another-world"), "Magic Maker B.webp");
  assert.equal(repositoryBannerFilename("my-unique-skill-makes-me-op-even-at-level-1"), "Unique Skill makes me op.webp");
});

test("homepage hero uses posters in portrait and matching repository banners in landscape", () => {
  assert.ok(miniClient.includes("repositoryPosterSrc"));
  assert.ok(miniClient.includes("src={heroPosterSrc||undefined}"));
  assert.ok(miniClient.includes('media="(orientation: landscape)" srcSet={heroBannerSrc||heroPosterSrc||undefined}'));
  assert.ok(miniClient.includes("const heroBannerSrc=heroAnime?resolveRepositoryAsset(heroAnime.anime_id,\"banners\",repositoryBannerSrc(heroAnime.anime_id),assets):undefined"));
  assert.ok(miniClient.includes("repositoryBannerSrc"));
  assert.ok(miniClient.includes("src={selectedBannerSrc}"));
  assert.ok(animePage.includes("repositoryBannerSrc"));
  assert.ok(animePage.includes("src={bannerSrc}"));
  assert.ok(animePage.includes("const image = repositoryBannerSrc(anime.anime_id)"));
});


test("hero swipes update immediately and animate the incoming poster and content", async () => {
  const showFeature = miniClient.slice(miniClient.indexOf("const showFeature="), miniClient.indexOf("const shown="));
  assert.ok(showFeature.includes("setFeatureIndex(normalized)"));
  assert.ok(!showFeature.includes("await image.decode"));
  assert.ok(showFeature.includes("Warm both responsive hero assets"));
  assert.ok(showFeature.includes("repositoryPosterSrc(anime.anime_id)],[\"banners\",repositoryBannerSrc(anime.anime_id)"));
  assert.ok(miniClient.includes('className={"lx-hero-slide-image lx-hero-slide-"+heroSlideDirection}'));
  assert.ok(miniClient.includes("setHeroSlideDirection(direction)"));
  assert.ok(miniClient.includes('step>0?"next":"previous"'));
  assert.ok(miniClient.includes('className={"lx-featured-content lx-hero-slide-content lx-hero-slide-"+heroSlideDirection}'));
  assert.ok((miniClient.match(/onTouchEnd=/g) || []).length > 0);
  const heroCss = await readFile(new URL("../src/app/app/mini.css", import.meta.url), "utf8");
  assert.ok(heroCss.includes("@keyframes lxHeroPosterFromRight"));
  assert.ok(heroCss.includes("@keyframes lxHeroPosterFromLeft"));
  assert.ok(heroCss.includes("@keyframes lxHeroContentFromRight"));
  assert.ok(heroCss.includes("@keyframes lxHeroContentFromLeft"));
});
