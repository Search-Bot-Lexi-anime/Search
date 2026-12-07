package main

import (
	"testing"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
)

func TestVisualSimilarityRanksExactAndNearTitles(t *testing.T) {
	if got:=visualSimilarity("Demon Slayer","Demon Slayer");got!=100{t.Fatalf("exact score=%d",got)}
	if got:=visualSimilarity("Demon Slayr","Demon Slayer");got<85{t.Fatalf("near-match score=%d",got)}
	if got:=visualSimilarity("Demon Slayer","Korean Drama");got>40{t.Fatalf("unrelated score=%d",got)}
}
func TestVisualAliasesIncludesCatalogueAliases(t *testing.T) {
	aliases:=visualAliases(bson.M{"title":"Primary","anilist_query":"Romanized","alt_titles":bson.A{"Alias"}})
	if len(aliases)<3{t.Fatalf("aliases=%v",aliases)}
	if bestVisualMatch(aliases,"Alias","Original")!=100{t.Fatal("alternate title was not matched")}
}

func TestVisualFallbackHelpers(t *testing.T) {
 if got:=pickVisualURL(map[string]string{"large":"https://cdn.example/poster.jpg","original":"https://cdn.example/original.jpg"},"original","large");got!="https://cdn.example/original.jpg"{t.Fatalf("unexpected image choice %q",got)}
 if got:=visualPortraitURL("https://cdn.example/poster.jpg");got==""||!strings.Contains(got,"fit=cover")||!strings.Contains(got,"h=1600"){t.Fatalf("portrait delivery URL not configured: %q",got)}
 if got:=visualPortraitURL("javascript:alert(1)");got!=""{t.Fatalf("unsafe URL accepted: %q",got)}
}
