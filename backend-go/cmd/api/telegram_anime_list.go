package main

import (
 "context"
 "fmt"
 "sort"
 "strings"
 "time"
 "unicode"

 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

func animeCatalogueNames(rows []bson.M) []string {
 names:=make([]string,0,len(rows))
 seen:=map[string]bool{}
 for _,anime:=range rows{
  title,ok:=anime["title"].(string);if !ok{continue}
  title=strings.TrimSpace(title)
  if title==""{continue}
  key:=strings.ToLower(title)
  if seen[key]{continue};seen[key]=true
  names=append(names,title)
 }
 sort.SliceStable(names,func(i,j int)bool{
  a,b:=strings.ToLower(names[i]),strings.ToLower(names[j])
  if a==b{return names[i]<names[j]}
  // Sort non-ASCII titles after conventional Latin A-Z titles.
  latin:=func(s string)bool{if s==""{return false};r:=[]rune(s)[0];return unicode.Is(unicode.Latin,r)}
  if latin(a)!=latin(b){return latin(a)}
  return a<b
 })
 return names
}

// Plain messages with no Markdown/HTML parsing; chunk well under Telegram's
// message limit and preserve numbering across all messages.
func animeCatalogueListMessages(names []string) []string {
 if len(names)==0{return []string{"No anime catalogues have been added yet."}}
 out:=[]string{}
 chunk:=""
 for i,name:=range names{
  line:=fmt.Sprintf("%d. %s",i+1,name)
  if len(line)>3500{line=string([]rune(line)[:1500])}
  if chunk!=""&&len(chunk)+1+len(line)>3500{out=append(out,chunk);chunk=""}
  if chunk!=""{chunk+="\n"}
  chunk+=line
 }
 if chunk!=""{out=append(out,chunk)}
 return out
}

func(s *apiServer)sendAnimeCatalogueList(ctx context.Context,db *mongo.Database,chatID int64)error{
 queryCtx,cancel:=context.WithTimeout(ctx,12*time.Second);defer cancel()
 cur,err:=db.Collection("web_anime_catalog").Find(queryCtx,bson.M{"is_hub":bson.M{"$ne":true}},options.Find().SetProjection(bson.M{"_id":0,"title":1}).SetBatchSize(300))
 if err!=nil{return err};defer cur.Close(queryCtx)
 rows:=[]bson.M{}
 for cur.Next(queryCtx){var row bson.M;if err:=cur.Decode(&row);err!=nil{return err};rows=append(rows,row)}
 if err:=cur.Err();err!=nil{return err}
 for _,message:=range animeCatalogueListMessages(animeCatalogueNames(rows)){
  if err:=s.telegram(ctx,"sendMessage",map[string]any{"chat_id":chatID,"text":message,"disable_web_page_preview":true},nil);err!=nil{return err}
 }
 return nil
}
