package main

import (
 "context"
 "errors"
 "fmt"
 "log"
 "strconv"
 "strings"
 "time"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

var errBroadcastMore=errors.New("broadcast has more recipients")
type broadcastJob struct {
 ID any `bson:"_id"`
 SourceChatID int64 `bson:"source_chat_id"`
 SourceMessageID int64 `bson:"source_message_id"`
 OwnerID int64 `bson:"owner_id"`
 Pin bool `bson:"pin"`
 ReplyMarkup tgReplyMarkup `bson:"reply_markup,omitempty"`
 Status string `bson:"status"`
 CreatedAt time.Time `bson:"created_at"`
 LastUserID string `bson:"last_user_id,omitempty"`
 LegacyReady bool `bson:"legacy_ready"`
 LegacyOffset int `bson:"legacy_offset"`
 Delivered int64 `bson:"delivered"`
 Failed int64 `bson:"failed"`
 Pinned int64 `bson:"pinned"`
 PinFailed int64 `bson:"pin_failed"`
 PanelChatID int64 `bson:"panel_chat_id"`
 PanelMessageID int64 `bson:"panel_message_id"`
}
func broadcastKeyboardStats(markup tgReplyMarkup)(buttons,urlButtons int){
 for _,row:=range markup.InlineKeyboard{for _,button:=range row{buttons++;if strings.TrimSpace(button.URL)!=""{urlButtons++}}};return
}
func broadcastPinNoticeID(chatID,messageID int64)string{return fmt.Sprintf("%d:%d",chatID,messageID)}
func(s *apiServer)cleanupBroadcastPinNotice(ctx context.Context,db *mongo.Database,serviceMessage tgMessage)error{
 if serviceMessage.PinnedMessage==nil||serviceMessage.Chat.ID==0||serviceMessage.MessageID<=0||serviceMessage.PinnedMessage.MessageID<=0{return nil}
 key:=broadcastPinNoticeID(serviceMessage.Chat.ID,serviceMessage.PinnedMessage.MessageID)
 var notice struct{ChatID int64 `bson:"chat_id"`;PinnedMessageID int64 `bson:"pinned_message_id"`}
 err:=db.Collection("telegram_broadcast_pin_notices").FindOne(ctx,bson.M{"_id":key}).Decode(&notice)
 if errors.Is(err,mongo.ErrNoDocuments){return nil};if err!=nil{return fmt.Errorf("find broadcast pin notice: %w",err)}
 if err:=s.telegram(ctx,"deleteMessage",bson.M{"chat_id":serviceMessage.Chat.ID,"message_id":serviceMessage.MessageID},nil);err!=nil{
  log.Printf("telegram broadcast pin notice cleanup failed chat_id=%d pinned_message_id=%d service_message_id=%d: %v",serviceMessage.Chat.ID,serviceMessage.PinnedMessage.MessageID,serviceMessage.MessageID,err);return err
 }
 if _,err:=db.Collection("telegram_broadcast_pin_notices").DeleteOne(ctx,bson.M{"_id":key});err!=nil{return fmt.Errorf("remove broadcast pin notice marker: %w",err)}
 log.Printf("telegram broadcast pin notice removed chat_id=%d pinned_message_id=%d service_message_id=%d",serviceMessage.Chat.ID,serviceMessage.PinnedMessage.MessageID,serviceMessage.MessageID)
 return nil
}
func(s *apiServer)enqueueBroadcast(ctx context.Context,db *mongo.Database,sourceChatID,sourceMessageID int64,pin bool,replyMarkup tgReplyMarkup,requestKeys ...string)error{
 if sourceChatID==0||sourceMessageID==0{return errors.New("broadcast source message is missing")}
 kind:="broadcast";if pin{kind="pbroadcast"};id:=deterministicJobID(kind,sourceChatID,sourceMessageID);if len(requestKeys)>0&&requestKeys[0]!=""{id=requestKeys[0]}
 fields:=bson.M{"source_chat_id":sourceChatID,"source_message_id":sourceMessageID,"owner_id":sourceChatID,"pin":pin,"status":"queued","created_at":time.Now().UTC(),"attempts":0}
 if len(replyMarkup.InlineKeyboard)>0{fields["reply_markup"]=replyMarkup}
 buttons,urlButtons:=broadcastKeyboardStats(replyMarkup);log.Printf("telegram %s queued source_chat_id=%d source_message_id=%d inline_buttons=%d url_buttons=%d",kind,sourceChatID,sourceMessageID,buttons,urlButtons)
 if len(requestKeys)>2{
  chat,err1:=strconv.ParseInt(requestKeys[1],10,64)
  panel,err2:=strconv.ParseInt(requestKeys[2],10,64)
  if err1==nil&&err2==nil&&chat!=0&&panel>0{fields["panel_chat_id"]=chat;fields["panel_message_id"]=panel;fields["owner_id"]=chat}
 }
 if err:=insertDurableJob(ctx,db.Collection("telegram_broadcast_jobs"),id,fields);err!=nil{return err};return s.wakeJobs(ctx,id)
}
func broadcastRecipientPermanent(err error)bool{
 if err==nil{return false};text:=strings.ToLower(err.Error());for _,part:=range []string{"bot was blocked by the user","user is deactivated","chat not found","user not found","chat_write_forbidden","bot was kicked"}{if strings.Contains(text,part){return true}};return false
}
func jobTimeRemaining(ctx context.Context,minimum time.Duration)bool{deadline,ok:=ctx.Deadline();return !ok||time.Until(deadline)>minimum}
// Read the legacy all_users record without deleting it or reactivating blocked users.
func(s *apiServer)prepareLegacyBroadcastUsers(ctx context.Context,db *mongo.Database,job *broadcastJob)error{
 if job.LegacyReady{return nil};var legacy struct{IDs string `bson:"id"`};err:=db.Collection("users").FindOne(ctx,bson.M{"_id":"all_users"}).Decode(&legacy)
 if err!=nil&&!errors.Is(err,mongo.ErrNoDocuments){return err};values:=strings.Split(legacy.IDs,",");end:=job.LegacyOffset+250;if end>len(values){end=len(values)}
 writes:=[]mongo.WriteModel{};for i:=job.LegacyOffset;i<end;i++{id,err:=strconv.ParseInt(strings.TrimSpace(values[i]),10,64);if err!=nil||id<=0{continue};writes=append(writes,mongo.NewUpdateOneModel().SetFilter(bson.M{"_id":fmt.Sprintf("user:%d",id)}).SetUpdate(bson.M{"$setOnInsert":bson.M{"active":true}}).SetUpsert(true))}
 if len(writes)>0{if _,err:=db.Collection("users").BulkWrite(ctx,writes,options.BulkWrite().SetOrdered(false));err!=nil{return err}}
 job.LegacyOffset=end;job.LegacyReady=end>=len(values)
 _,err=db.Collection("telegram_broadcast_jobs").UpdateOne(ctx,bson.M{"_id":job.ID},bson.M{"$set":bson.M{"legacy_offset":end,"legacy_ready":job.LegacyReady}});if err!=nil{return err};if !job.LegacyReady{return errBroadcastMore};return nil
}
func broadcastCopyPayload(chatID int64,job broadcastJob)bson.M{
 payload:=bson.M{"chat_id":chatID,"from_chat_id":job.SourceChatID,"message_id":job.SourceMessageID}
 if len(job.ReplyMarkup.InlineKeyboard)>0{payload["reply_markup"]=job.ReplyMarkup}
 return payload
}
func(s *apiServer)processBroadcastJob(ctx context.Context,db *mongo.Database,job broadcastJob)error{
 if err:=s.prepareLegacyBroadcastUsers(ctx,db,&job);err!=nil{return err}
 idFilter:=bson.M{"$regex":"^user:"};if job.LastUserID!=""{idFilter["$gt"]=job.LastUserID}
 // Compact-PR-era recipients may lack active. Include them, but never re-enable explicitly blocked users.
 cur,err:=db.Collection("users").Find(ctx,bson.M{"_id":idFilter,"active":bson.M{"$ne":false}},options.Find().SetProjection(bson.M{"_id":1}).SetSort(bson.D{{Key:"_id",Value:1}}).SetLimit(26));if err!=nil{return err};defer cur.Close(ctx);processed:=0
 for cur.Next(ctx){
  if processed>=25||!jobTimeRemaining(ctx,14*time.Second){return errBroadcastMore}
  var row struct{ID string `bson:"_id"`};if err:=cur.Decode(&row);err!=nil{return err};userID,parseErr:=strconv.ParseInt(strings.TrimPrefix(row.ID,"user:"),10,64)
  delivered,failed,pinned,pinFailed:=int64(0),int64(0),int64(0),int64(0)
  if parseErr!=nil||userID<=0{failed=1}else{
   callCtx,cancel:=context.WithTimeout(ctx,8*time.Second);var sent struct{Result tgSentMessage `json:"result"`};payload:=broadcastCopyPayload(userID,job);sendErr:=s.telegram(callCtx,"copyMessage",payload,&sent);cancel()
   if sendErr!=nil{log.Printf("telegram broadcast copyMessage failed source_chat_id=%d source_message_id=%d inline_buttons=%d url_buttons=%d: %v",job.SourceChatID,job.SourceMessageID,func()int{n,_:=broadcastKeyboardStats(job.ReplyMarkup);return n}(),func()int{_,n:=broadcastKeyboardStats(job.ReplyMarkup);return n}(),sendErr);if !broadcastRecipientPermanent(sendErr){return sendErr};failed=1;if _,err:=db.Collection("users").UpdateOne(ctx,bson.M{"_id":row.ID},bson.M{"$set":bson.M{"active":false}});err!=nil{return err}}else{
    delivered=1;if job.Pin{
     noticeKey:=broadcastPinNoticeID(userID,sent.Result.MessageID)
     _,noticeErr:=db.Collection("telegram_broadcast_pin_notices").UpdateOne(ctx,bson.M{"_id":noticeKey},bson.M{"$setOnInsert":bson.M{"chat_id":userID,"pinned_message_id":sent.Result.MessageID,"created_at":time.Now().UTC()}},options.Update().SetUpsert(true))
     if noticeErr!=nil{log.Printf("telegram broadcast pin notice marker failed chat_id=%d message_id=%d: %v",userID,sent.Result.MessageID,noticeErr)}
     pinCtx,pinCancel:=context.WithTimeout(ctx,4*time.Second);pinErr:=s.telegram(pinCtx,"pinChatMessage",bson.M{"chat_id":userID,"message_id":sent.Result.MessageID,"disable_notification":true},nil);pinCancel()
     if pinErr!=nil{pinFailed=1;_,_=db.Collection("telegram_broadcast_pin_notices").DeleteOne(context.WithoutCancel(ctx),bson.M{"_id":noticeKey});log.Printf("telegram broadcast pin failed chat_id=%d message_id=%d: %v",userID,sent.Result.MessageID,pinErr)}else{pinned=1}
    }
   }
  }
  // Advance only after success or terminal recipient failure. A crash after
  // Telegram accepts a message but before this write can duplicate it (at least
  // once), but a transient send failure never silently skips its recipient.
  persistCtx,cancel:=context.WithTimeout(context.WithoutCancel(ctx),3*time.Second)
  _,err:=db.Collection("telegram_broadcast_jobs").UpdateOne(persistCtx,bson.M{"_id":job.ID},bson.M{"$set":bson.M{"last_user_id":row.ID},"$inc":bson.M{"delivered":delivered,"failed":failed,"pinned":pinned,"pin_failed":pinFailed}});cancel();if err!=nil{return err};processed++
  select{case <-ctx.Done():return errBroadcastMore;case <-time.After(45*time.Millisecond):}
 };return cur.Err()
}
// Only standalone development starts this ticker; Vercel uses durable callbacks.
func runBroadcastWorker(ctx context.Context,s *apiServer){
 if s.database()==nil||s.botToken==""{return};ticker:=time.NewTicker(2*time.Second);defer ticker.Stop()
 for{select{case <-ctx.Done():return;case <-ticker.C:workCtx,cancel:=context.WithTimeout(ctx,40*time.Second);_,_=s.processScheduledJobs(workCtx);cancel()}}
}

func legacyBroadcastResult(job broadcastJob)string{
 if job.Pin{return fmt.Sprintf("✨ Pin broadcast complete. Delivered: %d. Delivery failed: %d. Pinned: %d. Pin failed: %d.",job.Delivered,job.Failed,job.Pinned,job.PinFailed)}
 return fmt.Sprintf("✨ Broadcast complete. Delivered: %d. Failed: %d.",job.Delivered,job.Failed)
}
