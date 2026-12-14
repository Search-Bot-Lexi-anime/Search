package main

import (
 "context"
 "errors"
 "net/http"
 "sort"
 "strconv"
 "strings"
 "time"

 "github.com/gin-gonic/gin"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

// PR is one compact string, never a BSON array:
// "romance:2,action:1|anime-id~s~romance.action;other-id~w~romance".
// The suffix holds at most ten distinct anime IDs and their genre tokens, so
// scores can be recomputed when the oldest entry expires or an anime repeats.
// 's' denotes saved, 'w' denotes watched; no names or timestamps are stored.
type preferenceEvent struct{ ID string; Saved bool; Watched bool; Genres []string }
const preferenceHistoryLimit=10
func genreToken(raw string)string{
 raw=strings.ToLower(strings.TrimSpace(raw))
 b:=strings.Builder{}
 for _,r:=range raw{if r>='a'&&r<='z'||r>='0'&&r<='9'{b.WriteRune(r)}}
 result:=b.String();if len(result)>24{return result[:24]};return result
}
func genresFromAnime(row bson.M)[]string{
 seen:=map[string]bool{};out:=[]string{}
 for _,key:=range []string{"genres"}{
  switch v:=row[key].(type){
  case bson.A:for _,x:=range v{if s,ok:=x.(string);ok{token:=genreToken(s);if token!=""&&!seen[token]&&len(out)<7{seen[token]=true;out=append(out,token)}}}
  case []string:for _,s:=range v{token:=genreToken(s);if token!=""&&!seen[token]&&len(out)<7{seen[token]=true;out=append(out,token)}}
  }
 }
 if len(out)==0{switch v:=row["categories"].(type){case bson.A:for _,x:=range v{if s,ok:=x.(string);ok{token:=genreToken(s);if token!=""&&token!="hindi"&&token!="ongoing"&&!seen[token]&&len(out)<7{seen[token]=true;out=append(out,token)}}}}}
 return out
}
func parsePreference(raw string)[]preferenceEvent{
 parts:=strings.SplitN(raw,"|",2);if len(parts)!=2{return nil}
 result:=[]preferenceEvent{};seen:=map[string]bool{}
 for _,token:=range strings.Split(parts[1],";"){
  fields:=strings.SplitN(token,"~",3);if len(fields)!=3{continue}
  id:=strings.TrimSpace(fields[0]);if id==""||len(id)>100||seen[id]{continue}
  saved:=fields[1]=="s"||fields[1]=="b";watched:=fields[1]=="w"||fields[1]=="b";if !saved&&!watched{continue}
  genres:=[]string{};unique:=map[string]bool{}
  for _,g:=range strings.Split(fields[2],"."){if g!=""&&g==genreToken(g)&&!unique[g]&&len(genres)<7{unique[g]=true;genres=append(genres,g)}}
  seen[id]=true;result=append(result,preferenceEvent{ID:id,Saved:saved,Watched:watched,Genres:genres})
  if len(result)>=preferenceHistoryLimit{break}
 }
 return result
}
func encodePreference(events []preferenceEvent)string{
 if len(events)>preferenceHistoryLimit{events=events[:preferenceHistoryLimit]}
 scores:=map[string]int{}
 encoded:=[]string{}
 for _,event:=range events{
  if event.ID==""||len(event.ID)>100||strings.ContainsAny(event.ID,"~;|"){continue}
  genres:=[]string{};seen:=map[string]bool{}
  for _,raw:=range event.Genres{g:=genreToken(raw);if g==""||seen[g]||len(genres)>=7{continue};seen[g]=true;genres=append(genres,g);scores[g]++}
  flag:="w";if event.Saved{flag="s"};if event.Saved&&event.Watched{flag="b"}
  encoded=append(encoded,event.ID+"~"+flag+"~"+strings.Join(genres,"."))
 }
 names:=make([]string,0,len(scores));for g:=range scores{names=append(names,g)}
 sort.Slice(names,func(i,j int)bool{if scores[names[i]]!=scores[names[j]]{return scores[names[i]]>scores[names[j]]};return names[i]<names[j]})
 pairs:=[]string{}
 for _,g:=range names{pairs=append(pairs,g+":"+strconv.Itoa(scores[g]))}
 return strings.Join(pairs,",")+"|"+strings.Join(encoded,";")
}
func touchPreference(events []preferenceEvent,id string,saved bool,genres []string,watch ...bool)[]preferenceEvent{
 watched:=!saved
 if len(watch)>0{watched=watch[0]}
 for _,e:=range events{if e.ID==id{watched=watched||e.Watched;break}}
 next:=[]preferenceEvent{{ID:id,Saved:saved,Watched:watched,Genres:genres}}
 for _,e:=range events{if e.ID!=id{next=append(next,e)};if len(next)==preferenceHistoryLimit{break}}
 return next
}
func preferenceSaved(events []preferenceEvent)[]string{
 ids:=[]string{};for _,e:=range events{if e.Saved{ids=append(ids,e.ID)}};return ids
}
func(s *apiServer)readUserPreference(ctx context.Context,db *mongo.Database,uid string)(string,error){
 var doc struct{PR string `bson:"PR"`}
 err:=db.Collection("users").FindOne(ctx,bson.M{"_id":"user:"+uid},options.FindOne().SetProjection(bson.M{"PR":1})).Decode(&doc)
 if errors.Is(err,mongo.ErrNoDocuments){return "",nil};return doc.PR,err
}
func(s *apiServer)updatePreference(ctx context.Context,db *mongo.Database,uid,id string,saved,watched bool,genres []string,remove bool)(string,error){
 // Compare-and-swap prevents simultaneous Save/Watch requests from dropping
 // each other's history without needing a second user-data collection.
 for retry:=0;retry<5;retry++{
  raw,err:=s.readUserPreference(ctx,db,uid);if err!=nil{return "",err}
  events:=parsePreference(raw)
  if remove {
   for i:=range events{if events[i].ID==id{events=append(events[:i],events[i+1:]...);break}}
  }else{events=touchPreference(events,id,saved,genres,watched)}
  next:=encodePreference(events)
  if raw==next{return next,nil}
  filter:=bson.M{"_id":"user:"+uid,"PR":raw}
  if raw==""{filter["$or"]=bson.A{bson.M{"PR":""},bson.M{"PR":bson.M{"$exists":false}}};delete(filter,"PR")}
  number,_:=strconv.ParseInt(uid,10,64)
  res,err:=db.Collection("users").UpdateOne(ctx,filter,bson.M{"$set":bson.M{"UID":number,"PR":next}},options.Update().SetUpsert(false))
  if err!=nil{return "",err}
  if res.MatchedCount>0{return next,nil}
  if raw==""{
   _,err=db.Collection("users").UpdateOne(ctx,bson.M{"_id":"user:"+uid},bson.M{"$setOnInsert":bson.M{"UID":number,"PR":next}},options.Update().SetUpsert(true))
   if err!=nil{return "",err}
   current,e:=s.readUserPreference(ctx,db,uid);if e!=nil{return "",e};if current==next{return next,nil}
  }
 }
 return "",errors.New("Preference update conflicted; retry")
}
func(s *apiServer)recordPreference(c *gin.Context){
 uid:=telegramUserID(c.GetHeader("X-Telegram-Init-Data"),s.botToken)
 if uid==""{c.JSON(http.StatusUnauthorized,gin.H{"error":"Telegram authentication required"});return}
 var request struct{AnimeID string `json:"anime_id"`;Action string `json:"action"`}
 if c.ShouldBindJSON(&request)!=nil||(request.Action!="watch"&&request.Action!="save")||len(request.AnimeID)>100||request.AnimeID==""{c.JSON(400,gin.H{"error":"Invalid anime activity"});return}
 db,ok:=s.requireDatabase(c);if !ok{return}
 ctx,cancel:=context.WithTimeout(c.Request.Context(),6*time.Second);defer cancel()
 var anime bson.M
 if err:=db.Collection("web_anime_catalog").FindOne(ctx,bson.M{"anime_id":request.AnimeID,"is_hub":bson.M{"$ne":true}},options.FindOne().SetProjection(bson.M{"_id":0,"genres":1,"categories":1})).Decode(&anime);err!=nil{c.JSON(404,gin.H{"error":"Anime not found"});return}
 current,err:=s.readUserPreference(ctx,db,uid);if err!=nil{c.JSON(503,gin.H{"error":"Preferences unavailable"});return}
 saved:=request.Action=="save"
 if request.Action=="watch"{for _,e:=range parsePreference(current){if e.ID==request.AnimeID{saved=e.Saved;break}}}
 pr,err:=s.updatePreference(ctx,db,uid,request.AnimeID,saved,request.Action=="watch",genresFromAnime(anime),false)
 if err!=nil{c.JSON(503,gin.H{"error":"Could not record preference"});return}
 c.Header("Cache-Control","no-store");c.JSON(200,gin.H{"PR":pr})
}
