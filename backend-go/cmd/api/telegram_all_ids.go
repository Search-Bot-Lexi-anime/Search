package main

import (
 "context"
 "fmt"
 "sort"
 "strconv"
 "strings"
 "time"

 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

// Saved catalogue chat IDs are Telegram channel IDs from added anime seasons.
// Return each valid chat only once, even if several anime share a channel.
func catalogueChatIDs(rows []bson.M) []string {
 unique:=map[int64]bool{}
 add:=func(value any){
  if value==nil{return}
  raw:=strings.TrimSpace(fmt.Sprint(value))
  id,err:=strconv.ParseInt(raw,10,64)
  if err==nil&&id!=0{unique[id]=true}
 }
 for _,anime:=range rows{
  add(anime["telegram_channel_id"])
  for _,raw:=range []any{anime["seasons"]}{
   switch seasons:=raw.(type){
   case bson.A:
    for _,item:=range seasons{if season,ok:=item.(bson.M);ok{add(season["telegram_channel_id"]);add(season["chat_id"])}}
   case []any:
    for _,item:=range seasons{if season,ok:=item.(bson.M);ok{add(season["telegram_channel_id"]);add(season["chat_id"])}}
   }
  }
 }
 ids:=make([]int64,0,len(unique))
 for id:=range unique{ids=append(ids,id)}
 sort.Slice(ids,func(i,j int)bool{return ids[i]<ids[j]})
 result:=make([]string,0,len(ids))
 for _,id:=range ids{result=append(result,strconv.FormatInt(id,10))}
 return result
}

// Telegram limits messages to 4096 bytes. Keep commas and never break an ID.
func catalogueIDMessages(ids []string) []string {
 if len(ids)==0{return []string{"No saved anime catalogue chat IDs found."}}
 messages:=[]string{}
 chunk:=""
 for _,id:=range ids{
  if chunk!=""&&len(chunk)+len(id)+2>3500{messages=append(messages,chunk);chunk=""}
  if chunk!=""{chunk+=", "}
  chunk+=id
 }
 if chunk!=""{messages=append(messages,chunk)}
 return messages
}

func(s *apiServer)sendAllCatalogueIDs(ctx context.Context,db *mongo.Database,chatID int64)error {
 queryCtx,cancel:=context.WithTimeout(ctx,12*time.Second)
 defer cancel()
 cursor,err:=db.Collection("web_anime_catalog").Find(queryCtx,bson.M{"is_hub":bson.M{"$ne":true}},options.Find().SetProjection(bson.M{"_id":0,"seasons.telegram_channel_id":1,"seasons.chat_id":1,"telegram_channel_id":1}).SetLimit(5000))
 if err!=nil{return err}
 defer cursor.Close(queryCtx)
 rows:=[]bson.M{}
 for cursor.Next(queryCtx){
  var anime bson.M
  if err:=cursor.Decode(&anime);err!=nil{return err}
  rows=append(rows,anime)
 }
 if err:=cursor.Err();err!=nil{return err}
 for _,message:=range catalogueIDMessages(catalogueChatIDs(rows)){
  if err:=s.sendText(ctx,chatID,message,nil);err!=nil{return err}
 }
 return nil
}
