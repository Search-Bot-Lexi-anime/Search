import assert from 'node:assert/strict';
import test from 'node:test';
import { createPosterManifestLoader, posterSources, POSTER_MANIFEST_URL } from '../src/lib/posters.ts';
const manifest={version:1,base_url:'https://cdn.jsdelivr.net/gh/Search-Bot-Lexi-anime/Posters@abc123/posters/',posters:{naruto:'Naruto Poster.jpg'}};
test('preserves revision and exact poster filename, with independent fallback',()=>{
 assert.deepEqual(posterSources(manifest,'naruto','https://image.tmdb.org/poster.jpg'),[
  'https://cdn.jsdelivr.net/gh/Search-Bot-Lexi-anime/Posters@abc123/posters/Naruto%20Poster.jpg',
  'https://raw.githubusercontent.com/Search-Bot-Lexi-anime/Posters/abc123/posters/Naruto%20Poster.jpg',
  'https://image.tmdb.org/poster.jpg']);
});
test('missing mapping retains original poster without guessing',()=>{
 assert.deepEqual(posterSources(manifest,'missing','original'),['original']);
 assert.deepEqual(posterSources(null,'missing'),[]);
});
test('rejects unrelated or credential-bearing manifest origins',()=>{
 for(const base_url of ['https://evil.example/posters/','http://cdn.jsdelivr.net/gh/Search-Bot-Lexi-anime/Posters@abc123/posters/','https://user:pass@cdn.jsdelivr.net/gh/Search-Bot-Lexi-anime/Posters@abc123/posters/'])
  assert.deepEqual(posterSources({...manifest,base_url},'naruto','original'),['original']);
});
test('rejects traversal filenames and inherited mappings',()=>{
 assert.deepEqual(posterSources({...manifest,posters:{naruto:'../other.jpg'}},'naruto','original'),['original']);
 assert.deepEqual(posterSources({...manifest,posters:Object.create({naruto:'bad.jpg'})},'naruto','original'),['original']);
});
test('shares one manifest request across concurrent poster components',async()=>{
 let calls=0;
 const load=createPosterManifestLoader(async(url)=>{assert.equal(url,POSTER_MANIFEST_URL);calls++;return new Response(JSON.stringify(manifest),{status:200})});
 const values=await Promise.all([load(),load(),load()]);
 assert.equal(calls,1);assert.deepEqual(values[0],manifest);await load();assert.equal(calls,1);
});
test('network errors fall back and do not trigger per-image retry storms',async()=>{
 let calls=0;const load=createPosterManifestLoader(async()=>{calls++;throw new Error('offline')});
 assert.equal(await load(),null);assert.equal(await load(),null);assert.equal(calls,1);
});
