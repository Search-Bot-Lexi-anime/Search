package main

import (
 "context"
 "crypto/rand"
 "crypto/subtle"
 "encoding/hex"
 "errors"
 "fmt"
 "net/http"
 "os"
 "strings"
 "time"
 "github.com/gin-gonic/gin"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

type jobBatchResult struct{Kind string `json:"kind"`;Status string `json:"status"`;More bool `json:"more"`}
func eligibleJobFilter(now time.Time)bson.M{return bson.M{"$or":bson.A{bson.M{"status":"queued"},bson.M{"status":"processing","lease_until":bson.M{"$lte":now}}}}}
func(s *apiServer)processScheduledJobs(ctx context.Context)(jobBatchResult,error){
 db:=s.database();if db==nil{return jobBatchResult{},errors.New("MongoDB is unavailable")}
 // Choose the oldest eligible job across queues; a large broadcast cannot starve
 // exports. No jobs are removed, and existing ObjectID job keys remain valid.
 names:=[]string{"telegram_broadcast_jobs","telegram_share_jobs","telegram_asset_jobs"};now:=time.Now().UTC()
 selected:="";var candidate bson.M;oldest:=time.Time{}
 for _,name:=range names{var row bson.M;err:=db.Collection(name).FindOne(ctx,eligibleJobFilter(now),options.FindOne().SetSort(bson.D{{Key:"created_at",Value:1}})).Decode(&row)
  if errors.Is(err,mongo.ErrNoDocuments){continue};if err!=nil{return jobBatchResult{},err};at:=jobCreatedTime(row["created_at"])
  if selected==""||at.Before(oldest){selected,candidate,oldest=name,row,at}
 }
 if selected==""{return jobBatchResult{Status:"idle"},nil}
 nonce:=make([]byte,16);if _,err:=rand.Read(nonce);err!=nil{return jobBatchResult{},err};lease:=hex.EncodeToString(nonce)
 filter:=eligibleJobFilter(now);filter["_id"]=candidate["_id"]
 err:=db.Collection(selected).FindOneAndUpdate(ctx,filter,bson.M{"$set":bson.M{"status":"processing","lease_owner":lease,"lease_until":now.Add(2*time.Minute)},"$inc":bson.M{"attempts":1}},options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&candidate)
 if errors.Is(err,mongo.ErrNoDocuments){return jobBatchResult{Status:"contended",More:true},nil};if err!=nil{return jobBatchResult{},err}
 result:=jobBatchResult{Kind:strings.TrimSuffix(strings.TrimPrefix(selected,"telegram_"),"_jobs"),Status:"processed"}
 switch selected{
 case "telegram_broadcast_jobs":var job broadcastJob;data,e:=bson.Marshal(candidate);if e!=nil{err=e}else if e=bson.Unmarshal(data,&job);e!=nil{err=e}else{err=s.processBroadcastJob(ctx,db,job)}
 case "telegram_share_jobs":err=s.processShareJob(ctx,db,candidate)
 case "telegram_asset_jobs":err=s.processAssetJob(ctx,db,candidate)
 }
 more:=errors.Is(err,errBroadcastMore)||errors.Is(err,errShareMore)||errors.Is(err,errAssetMore)
 shareCancelled:=selected=="telegram_share_jobs"&&errors.Is(err,errShareCancelled)
 update:=bson.M{"$set":bson.M{"status":"processed","processed_at":time.Now().UTC()},"$unset":bson.M{"lease_owner":"","lease_until":"","last_error":""}}
 if shareCancelled{result.Status="cancelled";update=bson.M{"$set":bson.M{"status":"cancelled","cancelled_at":time.Now().UTC()},"$unset":bson.M{"lease_owner":"","lease_until":""}}}else if err!=nil{result.Status="queued";update=bson.M{"$set":bson.M{"status":"queued","created_at":time.Now().UTC()},"$unset":bson.M{"lease_owner":"","lease_until":""}};if !more{update["$set"].(bson.M)["last_error"]=truncateWebhookError(err.Error());update["$inc"]=bson.M{"failures":1}}}
 persistCtx,cancel:=context.WithTimeout(context.WithoutCancel(ctx),4*time.Second);defer cancel()
 written,writeErr:=db.Collection(selected).UpdateOne(persistCtx,bson.M{"_id":candidate["_id"],"lease_owner":lease,"status":"processing"},update)
 if writeErr!=nil{return result,writeErr}
 if written.MatchedCount!=1{
  // An owner can cancel a running share while its worker is inside a
  // Telegram API call. Never overwrite the cancellation with "queued".
  if selected=="telegram_share_jobs"{
   var current struct{Status string `bson:"status"`}
   if e:=db.Collection(selected).FindOne(persistCtx,bson.M{"_id":candidate["_id"]},options.FindOne().SetProjection(bson.M{"status":1})).Decode(&current);e==nil&&current.Status=="cancelled"{return jobBatchResult{Kind:"share",Status:"cancelled"},nil}
  }
  return result,errors.New("job lease changed before checkpoint")
 }
 if err!=nil&&!more&&!shareCancelled{return result,err}
 result.More=more
 for _,name:=range names{count,e:=db.Collection(name).CountDocuments(persistCtx,eligibleJobFilter(time.Now().UTC()),options.Count().SetLimit(1));if e!=nil{return result,e};if count>0{result.More=true;break}}
 if result.Status=="processed"{
  panelID:=jobInt64(candidate["panel_message_id"]);panelChat:=jobInt64(candidate["panel_chat_id"])
  if (selected=="telegram_broadcast_jobs"||selected=="telegram_asset_jobs")&&panelID>0&&panelChat!=0{
   if selected=="telegram_broadcast_jobs"{
    var final broadcastJob
    if e:=db.Collection(selected).FindOne(persistCtx,bson.M{"_id":candidate["_id"]}).Decode(&final);e==nil{
     message:=legacyBroadcastResult(final)
     notifyCtx,done:=context.WithTimeout(context.WithoutCancel(ctx),4*time.Second)
     _=s.editText(notifyCtx,panelChat,panelID,legacyUI(message),tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{legacyBack("back to settings","settings:home")}}})
     done()
    }
   }else{
    var final bson.M
    if e:=db.Collection(selected).FindOne(persistCtx,bson.M{"_id":candidate["_id"]}).Decode(&final);e==nil{
     notifyCtx,done:=context.WithTimeout(context.WithoutCancel(ctx),4*time.Second)
     _=s.editText(notifyCtx,panelChat,panelID,legacyAssetSummary(configText(final,"kind"),final),nil)
     if configText(final,"kind")=="exportassets"{_=s.sendText(notifyCtx,panelChat,legacyAssetSummary("exportassets",final),nil)}
     done()
    }
   }
  }else{
   owner:=jobInt64(candidate["owner_id"]);if owner==0{owner=jobInt64(candidate["source_chat_id"])}
   if owner!=0{notifyCtx,done:=context.WithTimeout(context.WithoutCancel(ctx),3*time.Second);_=s.sendText(notifyCtx,owner,fmt.Sprintf("%s job completed. Progress is saved.",strings.Title(result.Kind)),nil);done()}
  }
 }
 return result,nil
}
func jobCreatedTime(value any)time.Time{switch v:=value.(type){case time.Time:return v;case interface{Time()time.Time}:return v.Time()};return time.Time{}}
func jobInt64(value any)int64{switch v:=value.(type){case int64:return v;case int32:return int64(v);case int:return int64(v);case float64:return int64(v)};return 0}

func(s *apiServer)runScheduledWorker(c *gin.Context){
 secret:=strings.TrimSpace(os.Getenv("CRON_SECRET"));provided:=strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"),"Bearer "))
 if secret==""{c.JSON(http.StatusServiceUnavailable,gin.H{"error":"CRON_SECRET is not configured"});return}
 if subtle.ConstantTimeCompare([]byte(secret),[]byte(provided))!=1{c.JSON(http.StatusForbidden,gin.H{"error":"Unauthorized"});return}
 ctx,cancel:=context.WithTimeout(c.Request.Context(),40*time.Second);defer cancel()
 if goWebhookCutoverEnabled(){if err:=s.syncProductionTelegram(ctx);err!=nil{c.JSON(503,gin.H{"error":"Telegram Go webhook verification failed"});return}}
 s.revokeDueInvites(ctx)
 result,err:=s.processScheduledJobs(ctx);if err!=nil{c.JSON(503,gin.H{"error":"Worker batch will be retried"});return}
 if result.More&&queueEnabled(){if err:=s.wakeJobs(ctx,fmt.Sprintf("cron:%d",time.Now().Unix()/60));err!=nil{c.JSON(503,gin.H{"error":"Worker continuation unavailable"});return}}
 c.Header("Cache-Control","no-store");c.JSON(200,gin.H{"ok":true,"batch":result})
}

// The private Vercel Queue transport invokes a Go HTTP batch. Unlike the daily
// maintenance cron, this endpoint processes only durable jobs and schedules a
// uniquely identified continuation, never a once-per-minute cron wake.
func(s *apiServer)runQueueBatch(c *gin.Context){
 secret:=strings.TrimSpace(os.Getenv("CRON_SECRET"))
 provided:=strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"),"Bearer "))
 if secret==""{c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Worker authentication is not configured"});return}
 if subtle.ConstantTimeCompare([]byte(secret),[]byte(provided))!=1{c.JSON(http.StatusForbidden,gin.H{"error":"Unauthorized"});return}
 var wake workerWake
 if c.ShouldBindJSON(&wake)!=nil||!validWake(wake,secret,time.Now()){c.JSON(http.StatusForbidden,gin.H{"error":"Invalid signed queue wake"});return}
 if wake.Kind=="probe"{c.JSON(http.StatusOK,gin.H{"ok":true,"probe":true});return}
 ctx,cancel:=context.WithTimeout(c.Request.Context(),40*time.Second);defer cancel()
 result,err:=s.processScheduledJobs(ctx)
 if err!=nil{c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Go job batch failed; queue will retry"});return}
 if result.More{
  nonce:=make([]byte,12)
  if _,err=rand.Read(nonce);err!=nil{c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Continuation identifier unavailable"});return}
  if err=s.publishWake(ctx,"continue:http:"+hex.EncodeToString(nonce),"worker",2);err!=nil{c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Go job continuation failed"});return}
 }
 c.Header("Cache-Control","no-store")
 c.JSON(http.StatusOK,gin.H{"ok":true,"more":result.More})
}
