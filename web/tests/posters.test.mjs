import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { posterFiles, repositoryPosterFilename, repositoryPosterSrc } from "../src/lib/posterRepository.ts";

const read = file => readFile(new URL(file,import.meta.url),"utf8");
const posterComponent = await read("../src/components/PosterImage.tsx");
const miniClient = await read("../src/app/app/MiniAppClient.tsx");
const animePage = await read("../src/app/anime/[anime_id]/page.tsx");
const manager = await read("../src/app/manage/ManageClient.tsx");
const miniCss = await read("../src/app/app/mini.css");

test("all 140 listed posters resolve only to files in the Posters repository",()=>{
 assert.equal(Object.keys(posterFiles).length,140);
 for(const [id,filename] of Object.entries(posterFiles)){
  assert.match(filename,/^[^/\\]+\\.(?:jpe?g|png|webp)$/i);
  assert.equal(repositoryPosterFilename(id),filename);
  assert.equal(repositoryPosterSrc(id), "https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/main/posters/"+encodeURIComponent(filename));
 }
 assert.equal(repositoryPosterSrc("black-clover-sword-of-the-wizard-king"),null);
 assert.equal(repositoryPosterSrc("invalid-anime"),null);
});

test("poster component has no third-party or MongoDB URL fallback",()=>{
 assert.match(posterComponent,/repositoryPosterSrc\\(animeId\\)/);
 assert.doesNotMatch(posterComponent,/fallbackUrl|poster_url|fetch\\s*\\(|cdn\\.jsdelivr\\.net/);
 assert.match(posterComponent,/PLACEHOLDER/);
 assert.doesNotMatch(miniClient,/fallbackUrl=\\{anime\\.poster_url\\}/);
 assert.doesNotMatch(animePage,/fallbackUrl=\\{anime\\.poster_url\\}/);
 assert.match(miniClient,/<PosterImage animeId=\\{anime\\.anime_id\\}/);
 assert.match(animePage,/<PosterImage className="anime-poster" animeId=\\{anime\\.anime_id\\}/);
});

test("owner manager displays repository images without poster URL edit fields",()=>{
 assert.match(manager,/repositoryPosterFilename/);
 assert.match(manager,/delete payload\\.poster_url;delete payload\\.poster_source/);
 assert.doesNotMatch(manager,/field\\("Portrait poster URL/);
 assert.doesNotMatch(manager,/\\{x\\.poster_url\\?\\<img/);
 assert.match(manager,/<PosterImage animeId=\\{x\\.anime_id\\}/);
});

test("homepage hero and in-app detail use dedicated mobile and desktop banners",()=>{
 assert.match(miniClient,/srcSet=\\{heroAnime\\.mobile_banner_url\\}\\/?>\\s*<img src=\\{heroAnime\\.banner_url\\}/);
 assert.match(miniClient,/srcSet=\\{selected\\.mobile_banner_url\\}\\/?>\\s*<img src=\\{selected\\.banner_url\\}/);
 assert.doesNotMatch(miniClient,/mobile_banner_url\\s*\\|\\|\\s*[^}]*poster_url/);
});

test("standalone anime backdrop uses only dedicated banner fields",()=>{
 assert.match(animePage,/srcSet=\\{anime\\.mobile_banner_url\\}\\/?>\\s*<img className="anime-backdrop" src=\\{anime\\.banner_url\\}/);
 assert.doesNotMatch(animePage,/mobile_banner_url\\s*\\|\\|\\s*[^}]*poster_url/);
});

test("owner manager requires banner attribution and does no auto refresh",()=>{
 assert.doesNotMatch(manager,/refresh-visuals|refreshVisuals|Refresh visuals/);
 for(const field of ["banner_source","mobile_banner_source"])assert.match(manager,new RegExp(field));
});

test("catalog poster frames use 9:16 portrait ratio",()=>{
 assert.match(miniCss,/\\.mini-card-image\\s*\\{\\s*aspect-ratio:\\s*9\\/16/);
 assert.match(miniCss,/\\.mini-poster\\s*\\{\\s*aspect-ratio:\\s*9\\/16/);
});
