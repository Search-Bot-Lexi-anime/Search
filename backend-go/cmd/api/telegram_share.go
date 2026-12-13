package main

import (
 "context"
 "errors"
 "fmt"
 "os"
 "strconv"
 "strings"
 "time"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)
var errShareMore=errors.New("share export has more posts")
var errShareCancelled=errors.New("share export was cancelled by owner")
func(s *apiServer)enqueueShare(ctx context.Context,db *mongo.Database,ownerID,destination int64,keys ...string)error{
 me,err:=s.botProfile(ctx);if err!=nil{return err}
 var chat struct{Result struct{Type string `json:"type"`} `json:"result"`};if err:=s.telegram(ctx,"getChat",bson.M{"chat_id":destination},&chat);err!=nil{return err}
 if chat.Result.Type!="channel"&&chat.Result.Type!="supergroup"&&chat.Result.Type!="group"{return errors.New("select a channel or group")}
 for _,id:=range []int64{ownerID,me.ID}{
  var member struct{Result struct{Status string `json:"status"`;CanPost bool `json:"can_post_messages"`} `json:"result"`}
  if err:=s.telegram(ctx,"getChatMember",bson.M{"chat_id":destination,"user_id":id},&member);err!=nil{return err}
  if member.Result.Status!="administrator"&&member.Result.Status!="creator"{return errors.New("both the owner and bot must be administrators of the destination")}
  if id==me.ID&&chat.Result.Type=="channel"&&member.Result.Status!="creator"&&!member.Result.CanPost{return errors.New("the bot needs permission to post messages in the destination channel")}
 }
 fields:=bson.M{"destination_chat_id":destination,"owner_id":ownerID,"created_at":time.Now().UTC(),"status":"queued","attempts":0}
 if len(keys)>0&&keys[0]!=""{if err:=insertDurableJob(ctx,db.Collection("telegram_share_jobs"),keys[0],fields);err!=nil{return err};return s.wakeJobs(ctx,keys[0])}
 result,err:=db.Collection("telegram_share_jobs").InsertOne(ctx,fields);if err!=nil{return err};return s.wakeJobs(ctx,fmt.Sprint(result.InsertedID))
}
func(s *apiServer)processShareJob(ctx context.Context,db *mongo.Database,job bson.M)error{
 destination:=jobInt64(job["destination_chat_id"]);if destination==0{return errors.New("share destination is missing")}
 last:=configText(job,"last_anime_id");filter:=bson.M{};if last!=""{filter["id"]=bson.M{"$gt":last}}
 cur,err:=db.Collection("anime").Find(ctx,filter,options.Find().SetProjection(bson.M{"_id":0,"id":1,"key":1,"link":1}).SetSort(bson.D{{Key:"id",Value:1}}).SetLimit(26));if err!=nil{return err};defer cur.Close(ctx)
 cfg,err:=loadBotConfig(ctx,db,"result_buttons");if err!=nil{return err}
 processed:=0
 for cur.Next(ctx){
  if err:=shareJobCancellationCheck(ctx,db,job["_id"]);err!=nil{return err}
  if processed>=25||!jobTimeRemaining(ctx,12*time.Second){return errShareMore};var row struct{ID string `bson:"id"`;Key string `bson:"key"`;Link string `bson:"link"`};if err:=cur.Decode(&row);err!=nil{return err}
  postID,parseErr:=strconv.ParseInt(row.ID,10,64);if parseErr!=nil||postID<=0{return errors.New("invalid saved post ID; repair the record before retrying this export")}
  callCtx,cancel:=context.WithTimeout(ctx,8*time.Second)
  payload:=bson.M{"chat_id":destination,"from_chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID}
  if markup:=resultMarkupFromCache(cfg,row.Link,row.Key);markup!=nil{payload["reply_markup"]=markup}
  err:=s.telegram(callCtx,"copyMessage",payload,nil);cancel();if err!=nil{return err}
  if err:=shareJobCancellationCheck(ctx,db,job["_id"]);err!=nil{return err}
  persistCtx,done:=context.WithTimeout(context.WithoutCancel(ctx),3*time.Second)
  checkpoint,err:=db.Collection("telegram_share_jobs").UpdateOne(persistCtx,bson.M{"_id":job["_id"],"status":"processing"},bson.M{"$set":bson.M{"last_anime_id":row.ID},"$inc":bson.M{"delivered":1}});done();if err!=nil{return err};if checkpoint.MatchedCount==0{return errShareCancelled};processed++
  count:=jobInt64(job["delivered"])+int64(processed)
  if id:=jobInt64(job["panel_message_id"]);id>0&&count%10==0{_ = s.editText(ctx,jobInt64(job["panel_chat_id"]),id,legacyShareStatus("Processing...",count,jobInt64(job["total"])),nil)}
  select{case <-ctx.Done():return errShareMore;case <-time.After(45*time.Millisecond):}
 }
 if err:=cur.Err();err!=nil{return err};_ = strings.TrimSpace(last)
 if id:=jobInt64(job["panel_message_id"]);id>0{count:=jobInt64(job["delivered"])+int64(processed);state:="Processing...";if count>=jobInt64(job["total"]){state="Completed successfully."};_ = s.editText(ctx,jobInt64(job["panel_chat_id"]),id,legacyShareStatus(state,count,jobInt64(job["total"])),nil)}
 return nil
}

// Cancel status is stored in MongoDB, not in a process-local flag: queue
// callbacks can execute in separate Vercel functions. An already in-flight
// Telegram API call cannot be recalled, but no subsequent post is sent.
func shareJobCancellationCheck(ctx context.Context,db *mongo.Database,id any)error{
 var job struct{Status string `bson:"status"`}
 if err:=db.Collection("telegram_share_jobs").FindOne(ctx,bson.M{"_id":id},options.FindOne().SetProjection(bson.M{"status":1})).Decode(&job);err!=nil{return err}
 if job.Status=="cancelled"{return errShareCancelled}
 if job.Status!="processing"{return errors.New("share export lease is no longer processing")}
 return nil
}
