import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { BANNERS_BASE, bannerFiles, repositoryBannerFilename, repositoryBannerSrc } from "../src/lib/bannerRepository.ts";

const miniClient = await readFile(new URL("../src/app/app/MiniAppClient.tsx", import.meta.url), "utf8");
const animePage = await readFile(new URL("../src/app/anime/[anime_id]/page.tsx", import.meta.url), "utf8");

test("banner manifest maps every catalogue entry to a unique WebP in Banners/banners", () => {
  assert.equal(Object.keys(bannerFiles).length, 141);
  const values = Object.values(bannerFiles);
  assert.equal(values.length, 141);
  assert.equal(new Set(values).size, 141);
  for (const [id, filename] of Object.entries(bannerFiles)) {
    assert.ok(filename.endsWith(".webp"), filename);
    assert.ok(!filename.includes("/") && !filename.includes(String.fromCharCode(92)), filename);
    assert.equal(repositoryBannerFilename(id), filename);
    assert.equal(repositoryBannerSrc(id), BANNERS_BASE + encodeURIComponent(filename));
  }
  assert.equal(repositoryBannerFilename("magic-maker-how-to-make-magic-in-another-world"), "Magic Maker B.webp");
  assert.equal(repositoryBannerFilename("my-unique-skill-makes-me-op-even-at-level-1"), "Unique Skill makes me op.webp");
});

test("homepage hero carousel uses portrait repository posters, while title details keep repository banners", () => {
  assert.ok(miniClient.includes("repositoryPosterSrc"));
  assert.ok(miniClient.includes("src={heroPosterSrc||undefined}"));
  assert.ok(miniClient.includes("const imageUrl=repositoryPosterSrc(next.anime_id)"));
  assert.ok(!miniClient.includes("src={heroBannerSrc}"));
  assert.ok(miniClient.includes("repositoryBannerSrc"));
  assert.ok(miniClient.includes("src={selectedBannerSrc}"));
  assert.ok(animePage.includes("repositoryBannerSrc"));
  assert.ok(animePage.includes("src={bannerSrc}"));
  assert.ok(animePage.includes("const image = repositoryBannerSrc(anime.anime_id)"));
});
