package main

import (
	"testing"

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
