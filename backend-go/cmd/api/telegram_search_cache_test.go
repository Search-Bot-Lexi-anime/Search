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
 v:=resultMarkupFromCache(cfg,"https://t.me/+example","One Piece, Wan Pisu").(tgReplyMarkup)
 if len(v.InlineKeyboard)!=3||len(v.InlineKeyboard[0])!=1||len(v.InlineKeyboard[1])!=1||len(v.InlineKeyboard[2])!=1{
  t.Fatalf("expected first saved title, original fixed button, custom button on separate rows: %#v",v)
 }
 if v.InlineKeyboard[0][0].Text!="One Piece"||v.InlineKeyboard[0][0].URL!="https://t.me/+example"{t.Fatalf("first saved title and its link changed: %#v",v)}
 if v.InlineKeyboard[1][0].Text!="· ᴡᴀᴛᴄʜ ɴᴏᴡ ·"||v.InlineKeyboard[1][0].URL!=v.InlineKeyboard[0][0].URL{t.Fatalf("fixed label or shared URL changed: %#v",v)}
 if v.InlineKeyboard[2][0].Text!="Extras"||v.InlineKeyboard[2][0].URL!="https://example.org"{t.Fatalf("custom button changed: %#v",v)}
}
func TestLegacySearchTTL(t *testing.T){if legacyBotSearchCacheTTL!=20*time.Second{t.Fatal("Python search TTL drift")}}

func TestSearchTitleButtonUsesFirstSavedAliasOnly(t *testing.T){
 cfg:=bson.M{"fixed_button_text":"Watch Anime"}
 markup:=resultMarkupFromCache(cfg,"https://t.me/anime/101","  Attack on Titan  , Shingeki no Kyojin").(tgReplyMarkup)
 if len(markup.InlineKeyboard)!=2{t.Fatalf("expected 2 separate rows: %#v",markup)}
 if markup.InlineKeyboard[0][0].Text!="Attack on Titan"||markup.InlineKeyboard[0][0].URL!="https://t.me/anime/101"{t.Fatal(markup)}
 if markup.InlineKeyboard[1][0].Text!="Watch Anime"||markup.InlineKeyboard[1][0].URL!="https://t.me/anime/101"{t.Fatal(markup)}
 if resultMarkupFromCache(cfg,"javascript:bad","Attack on Titan")!=nil{t.Fatal("invalid anime link must not create a URL button")}
}
