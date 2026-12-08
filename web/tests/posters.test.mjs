import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

const posterComponent = await readFile(
  new URL("../src/components/PosterImage.tsx", import.meta.url),
  "utf8",
);

test("poster image is rendered from the fixed anime catalogue URL", () => {
  assert.match(posterComponent, /fallbackUrl\s*\?\s*fallbackUrl\s*:\s*PLACEHOLDER/);
  assert.match(posterComponent, /src=\{[^}]*fallbackUrl/);
  assert.match(posterComponent, /onError=\{\(\)\s*=>\s*setFailed\(true\)\}/);
});

test("poster component does not request an external Posters manifest", () => {
  assert.doesNotMatch(posterComponent, /POSTER_MANIFEST_URL|loadPosterManifest|createPosterManifestLoader/);
  assert.doesNotMatch(posterComponent, /fetch\s*\(/);
  assert.doesNotMatch(posterComponent, /cdn\.jsdelivr\.net|raw\.githubusercontent\.com/);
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

test("owner manager is manual-only and requires source labels for all three fixed images", () => {
  assert.doesNotMatch(manager, /refresh-visuals|refreshVisuals|Refresh visuals/);
  for (const field of ["poster_source", "banner_source", "mobile_banner_source"]) {
    assert.match(manager, new RegExp(field));
  }
});

test("catalog poster frames use the requested 9:16 portrait ratio", () => {
  assert.match(miniCss, /\.mini-card-image\s*\{[^}]*aspect-ratio:\s*9\/16/);
  assert.match(miniCss, /\.mini-poster\s*\{[^}]*aspect-ratio:\s*9\/16/);
});
