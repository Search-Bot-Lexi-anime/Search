package main

import(
 "strings"
 "testing"

 "go.mongodb.org/mongo-driver/bson"
)
func TestAnimeCatalogueListAZWithContinuousNumbering(t *testing.T){
 input:=[]bson.M{
  {"title":"Zenith"}, {"title":"attack on titan"},{"title":"Black Clover"},
  {"title":"  "},{"title":"Attack on Titan"}, {"title":"Demon Slayer"},
 }
 names:=animeCatalogueNames(input)
 if strings.Join(names,"|")!="attack on titan|Black Clover|Demon Slayer|Zenith"{t.Fatal(names)}
 pages:=animeCatalogueListMessages(names)
 if len(pages)!=1||pages[0]!="1. attack on titan\n2. Black Clover\n3. Demon Slayer\n4. Zenith"{t.Fatal(pages)}
}
func TestAnimeCatalogueMessagesChunkWithoutLosingNumbering(t *testing.T){
 names:=make([]string,800)
 for i:=range names{names[i]="A long anime title with seasons and specials"}
 pages:=animeCatalogueListMessages(names)
 if len(pages)<2{t.Fatalf("expected multiple messages, got %d",len(pages))}
 joined:=strings.Join(pages,"\n")
 if !strings.Contains(joined,"1. A long")||!strings.Contains(joined,"800. A long"){t.Fatal("numbering lost")}
 if strings.Count(joined,"A long anime title")!=800{t.Fatal("lost items")}
 for _,page:=range pages{if len(page)>3500{t.Fatalf("oversized Telegram message: %d",len(page))}}
}
func TestEmptyAnimeCatalogueList(t *testing.T){
 messages:=animeCatalogueListMessages(nil)
 if len(messages)!=1||!strings.Contains(messages[0],"No anime"){t.Fatal(messages)}
}
func TestShareCancellationSentinelIsDistinct(t *testing.T){
 if errShareCancelled==errShareMore{t.Fatal("cancel must not be treated as normal continuation")}
}
