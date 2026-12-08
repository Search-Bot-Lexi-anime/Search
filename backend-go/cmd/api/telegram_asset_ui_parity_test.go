package main
import(
 "strings"
 "testing"
 "go.mongodb.org/mongo-driver/bson"
)
func TestLegacyAssetExportOwnerStatus(t *testing.T){
 job:=bson.M{"part":int64(3),"processed":int64(140),"skipped":int64(2)}
 poster:=legacyAssetSummary("exportposters",job)
 if !strings.Contains(poster,"Poster export finished.")||!strings.Contains(poster,"3 ZIP parts"){t.Fatal(poster)}
 archive:=legacyAssetSummary("exportassets",job)
 if !strings.Contains(archive,"Asset export finished.")||!strings.Contains(archive,"140 anime ZIP"){t.Fatal(archive)}
}
