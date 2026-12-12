package main

import (
 "strings"
 "testing"
 "go.mongodb.org/mongo-driver/bson"
)
func TestCatalogueChatIDsDeduplicateAndSort(t *testing.T){
 rows:=[]bson.M{
  {"anime_id":"a","seasons":bson.A{bson.M{"telegram_channel_id":int64(-100222)},bson.M{"telegram_channel_id":int64(-100111)}}},
  {"anime_id":"b","seasons":bson.A{bson.M{"telegram_channel_id":int64(-100222)},bson.M{"telegram_channel_id":"-100333"},bson.M{"telegram_channel_id":nil}}},
  {"anime_id":"c","seasons":bson.A{bson.M{"chat_id":int64(-100444)},bson.M{"telegram_channel_id":"invalid"}}},
 }
 got:=strings.Join(catalogueChatIDs(rows),", ")
 want:="-100444, -100333, -100222, -100111"
 if got!=want{t.Fatalf("got %q want %q",got,want)}
}
func TestAllIDsChunksRemainCommaSeparatedAndBounded(t *testing.T){
 ids:=make([]string,1200)
 for i:=range ids{ids[i]="-1001234567890"}
 chunks:=catalogueIDMessages(ids)
 if len(chunks)<2{t.Fatal("expected multiple Telegram messages")}
 joined:=strings.Join(chunks,", ")
 if joined!=strings.Join(ids,", "){t.Fatal("missing or duplicated IDs")}
 for _,chunk:=range chunks{if len(chunk)>3500{t.Fatalf("chunk too long: %d",len(chunk))}}
}
func TestAllIDsEmptyCollection(t *testing.T){
 if got:=catalogueIDMessages(nil);len(got)!=1||!strings.Contains(got[0],"No saved"){t.Fatal(got)}
}
