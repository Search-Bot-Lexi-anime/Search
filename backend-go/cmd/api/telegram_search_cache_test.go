package main
import(
 "testing"
 "time"
 "go.mongodb.org/mongo-driver/bson"
)
func TestLegacySearchIndexExactAndConservativeMatching(t *testing.T){
 index:=&botSearchIndex{LoadedAt:time.Now(),Exact:map[string]int{},Records:[]botSearchRecord{
  {ID:"101",Key:"Attack on Titan, Shingeki no Kyojin",Link:"https://t.me/+a"},
  {ID:"102",Key:"Naruto",Link:"https://t.me/+b"},
 }}
 for i:=range index.Records{
  seen:=map[string]bool{}
  for _,alias:=range []string{index.Records[i].Key}{
   appendBotAlias(&index.Records[i],seen,alias)
  }
  for _,alias:=range index.Records[i].Aliases{index.Exact[alias.Text]=i}
 }
 found,ok:=matchCachedAnime("naruto",index);if !ok||found.ID!="102"{t.Fatalf("exact match %#v %v",found,ok)}
 if _,ok:=matchCachedAnime("ranma",index);ok{t.Fatal("unrelated fuzzy match accepted")}
}
func TestLegacySearchAliasesAndButtonRows9242119(t *testing.T){
 row:=botSearchRecord{ID:"42",Key:"One"}
 seen:=map[string]bool{}
 appendBotAlias(&row,seen,"One")
 appendBotAlias(&row,seen,"One")
 appendBotAlias(&row,seen,"Alternate Title")
 if len(row.Aliases)!=2{t.Fatalf("duplicate aliases: %#v",row.Aliases)}
 cfg:=bson.M{"custom_enabled":true,"custom_button_text":"Extras","custom_button_url":"https://example.org"}
 v:=resultMarkupFromCache(cfg,"https://t.me/+example").(tgReplyMarkup)
 if len(v.InlineKeyboard)!=2||len(v.InlineKeyboard[0])!=1||len(v.InlineKeyboard[1])!=1{
  t.Fatalf("Python 9242119 used 1 fixed + 1 custom on separate rows: %#v",v)
 }
 if v.InlineKeyboard[0][0].Text!="· ᴡᴀᴛᴄʜ ɴᴏᴡ ·"{t.Fatalf("default label casing changed: %#v",v)}
}
func TestLegacySearchTTL(t *testing.T){if legacyBotSearchCacheTTL!=20*time.Second{t.Fatal("Python search TTL drift")}}
