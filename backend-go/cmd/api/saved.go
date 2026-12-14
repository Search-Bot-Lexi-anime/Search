package main

import (
 "context"
 "net/http"
 "strconv"
 "strings"
 "time"

 "github.com/gin-gonic/gin"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

type savedTitlesRequest struct { AnimeIDs []string `json:"anime_ids"` }

// Import each older saved list only on first access. The legacy collection is
// kept intact as a safe migration backup and is never written again.
func(s *apiServer)importLegacySaved(ctx context.Context,db *mongo.Database,uid string)error{
 var legacy struct{IDs []string `bson:"anime_ids"`}
 err:=db.Collection("web_user_saved").FindOne(ctx,bson.M{"_id":uid}).Decode(&legacy)
 if errorsIsNoDocuments(err)||len(legacy.IDs)==0{return nil}
 if err!=nil{return err}
 if len(legacy.IDs)>preferenceHistoryLimit{legacy.IDs=legacy.IDs[len(legacy.IDs)-preferenceHistoryLimit:]}
 cur,err:=db.Collection("web_anime_catalog").Find(ctx,bson.M{"anime_id":bson.M{"$in":legacy.IDs},"is_hub":bson.M{"$ne":true}},options.Find().SetProjection(bson.M{"anime_id":1,"genres":1,"categories":1}))
 if err!=nil{return err};defer cur.Close(ctx)
 lookup:=map[string][]string{}
 for cur.Next(ctx){var row bson.M;if err:=cur.Decode(&row);err!=nil{return err};if id,ok:=row["anime_id"].(string);ok{lookup[id]=genresFromAnime(row)}}
 if err:=cur.Err();err!=nil{return err}
 events:=[]preferenceEvent{}
 for i:=len(legacy.IDs)-1;i>=0;i--{id:=legacy.IDs[i];if genres,ok:=lookup[id];ok{events=append(events,preferenceEvent{ID:id,Saved:true,Genres:genres})}}
 uidNum,_:=strconv.ParseInt(uid,10,64)
 _,err=db.Collection("users").UpdateOne(ctx,bson.M{"_id":"user:"+uid,"$or":bson.A{bson.M{"PR":bson.M{"$exists":false}},bson.M{"PR":""}}},bson.M{"$set":bson.M{"UID":uidNum,"PR":encodePreference(events)}},options.Update().SetUpsert(true))
 if mongo.IsDuplicateKeyError(err){return nil} // Concurrent activity wrote PR first; preserve it.
 return err
}
func(s *apiServer)getSavedTitles(c *gin.Context){
 uid:=telegramUserID(c.GetHeader("X-Telegram-Init-Data"),s.botToken)
 if uid==""{c.JSON(http.StatusUnauthorized,gin.H{"error":"Open Lexi Anime inside Telegram to sync saved titles"});return}
 db,ok:=s.requireDatabase(c);if !ok{return}
 ctx,cancel:=context.WithTimeout(c.Request.Context(),7*time.Second);defer cancel()
 raw,err:=s.readUserPreference(ctx,db,uid)
 if err!=nil{c.JSON(503,gin.H{"error":"Saved titles are temporarily unavailable"});return}
 if raw==""{
  if err:=s.importLegacySaved(ctx,db,uid);err!=nil{c.JSON(503,gin.H{"error":"Saved titles migration unavailable"});return}
  raw,err=s.readUserPreference(ctx,db,uid);if err!=nil{c.JSON(503,gin.H{"error":"Saved titles unavailable"});return}
 }
 c.Header("Cache-Control","no-store")
 c.JSON(200,gin.H{"anime_ids":preferenceSaved(parsePreference(raw)),"PR":raw})
}
func(s *apiServer)putSavedTitles(c *gin.Context){
 uid:=telegramUserID(c.GetHeader("X-Telegram-Init-Data"),s.botToken)
 if uid==""{c.JSON(http.StatusUnauthorized,gin.H{"error":"Open Lexi Anime inside Telegram to sync saved titles"});return}
 var input savedTitlesRequest
 if err:=c.ShouldBindJSON(&input);err!=nil{c.JSON(400,gin.H{"error":"anime_ids must be a list"});return}
 if len(input.AnimeIDs)>preferenceHistoryLimit{c.JSON(400,gin.H{"error":"Maximum 10 saved anime in the preference history"});return}
 ids:=[]string{};seen:=map[string]bool{}
 for _,id:=range input.AnimeIDs{id=strings.TrimSpace(id);if id==""||len(id)>100||seen[id]{continue};seen[id]=true;ids=append(ids,id)}
 db,ok:=s.requireDatabase(c);if !ok{return}
 ctx,cancel:=context.WithTimeout(c.Request.Context(),7*time.Second);defer cancel()
 // Query catalogue genres once; never trust genres supplied by the browser.
 genres:=map[string][]string{}
 if len(ids)>0{
  cur,err:=db.Collection("web_anime_catalog").Find(ctx,bson.M{"anime_id":bson.M{"$in":ids},"is_hub":bson.M{"$ne":true}},options.Find().SetProjection(bson.M{"anime_id":1,"genres":1,"categories":1}))
  if err!=nil{c.JSON(503,gin.H{"error":"Could not validate saved titles"});return}
  for cur.Next(ctx){var row bson.M;if cur.Decode(&row)==nil{if id,ok:=row["anime_id"].(string);ok{genres[id]=genresFromAnime(row)}}}
  if err:=cur.Err();err!=nil{_ = cur.Close(ctx);c.JSON(503,gin.H{"error":"Could not validate saved titles"});return};_ = cur.Close(ctx)
 }
 valid:=[]string{};for _,id:=range ids{if _,ok:=genres[id];ok{valid=append(valid,id)}}
 var updated string
 for retry:=0;retry<5;retry++{
  raw,err:=s.readUserPreference(ctx,db,uid)
  if err!=nil{c.JSON(503,gin.H{"error":"Could not read saved titles"});return}
  events:=parsePreference(raw)
  want:=map[string]bool{};for _,id:=range valid{want[id]=true}
  keep:=make([]preferenceEvent,0,len(events))
  needsSave:=map[string]bool{}
  for _,e:=range events{
   if want[e.ID]{if !e.Saved{needsSave[e.ID]=true};keep=append(keep,e);continue}
   // Unsave should not erase a previously watched anime's preference.
   if e.Saved{if e.Watched{e.Saved=false;keep=append(keep,e)};continue}
   keep=append(keep,e)
  }
  exists:=map[string]bool{};for _,e:=range keep{exists[e.ID]=true}
  // Newly saved or previously watched titles become the most recent entry.
  for _,id:=range valid{if !exists[id]||needsSave[id]{keep=touchPreference(keep,id,true,genres[id])}}
  updated=encodePreference(keep)
  if updated==raw{break}
  uidNum,_:=strconv.ParseInt(uid,10,64)
  filter:=bson.M{"_id":"user:"+uid,"PR":raw}
  if raw==""{delete(filter,"PR");filter["$or"]=bson.A{bson.M{"PR":""},bson.M{"PR":bson.M{"$exists":false}}}}
  result,err:=db.Collection("users").UpdateOne(ctx,filter,bson.M{"$set":bson.M{"UID":uidNum,"PR":updated}})
  if err!=nil{c.JSON(503,gin.H{"error":"Could not save titles"});return}
  if result.MatchedCount>0{break}
  if raw==""{
   _,err=db.Collection("users").UpdateOne(ctx,bson.M{"_id":"user:"+uid},bson.M{"$setOnInsert":bson.M{"UID":uidNum,"PR":updated}},options.Update().SetUpsert(true))
   if err!=nil{c.JSON(503,gin.H{"error":"Could not save titles"});return}
  }
  if retry==4{c.JSON(503,gin.H{"error":"Saved titles changed; retry"});return}
 }
 c.Header("Cache-Control","no-store")
 c.JSON(200,gin.H{"ok":true,"anime_ids":preferenceSaved(parsePreference(updated)),"PR":updated})
}
func errorsIsNoDocuments(err error)bool{return err==mongo.ErrNoDocuments}
