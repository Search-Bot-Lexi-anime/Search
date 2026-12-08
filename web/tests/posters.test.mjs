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
