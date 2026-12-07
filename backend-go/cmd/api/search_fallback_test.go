package main

import (
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

func TestFuzzyAliasScoreHandlesTyposAndLongTitles(t *testing.T) {
	if score := fuzzyAliasScore("narutoo", "Naruto"); score < 80 {
		t.Fatalf("typo score=%d, want >=80", score)
	}
	if score := fuzzyAliasScore("naruto", "Naruto Shippuden"); score < 90 {
		t.Fatalf("partial title score=%d, want >=90", score)
	}
}

func TestRankFuzzyCandidatesRanksAndPaginates(t *testing.T) {
	candidates := []bson.M{
		{"anime_id":"one-piece","title":"One Piece"},
		{"anime_id":"naruto","title":"Naruto"},
		{"anime_id":"naruto-shippuden","title":"Naruto Shippuden","alt_titles":bson.A{"Narutoo Shippuden"}},
	}
	rows, hasMore, total := rankFuzzyCandidates("naruto", candidates, 1)
	if !hasMore || total != 2 || len(rows) != 1 {
		t.Fatalf("pagination rows=%d hasMore=%v total=%d", len(rows), hasMore, total)
	}
	if rows[0]["anime_id"] != "naruto" {
		t.Fatalf("top result=%v, want Naruto", rows[0]["anime_id"])
	}
}

func TestRankFuzzyCandidatesIgnoresPunctuationOnlyQueries(t *testing.T) {
	rows, hasMore, total := rankFuzzyCandidates("??", []bson.M{{"anime_id":"one","title":"One Piece"}}, 10)
	if len(rows) != 0 || hasMore || total != 0 {
		t.Fatalf("punctuation-only query returned rows=%d hasMore=%v total=%d", len(rows), hasMore, total)
	}
}
