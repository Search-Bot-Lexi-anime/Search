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
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var errBroadcastMore = errors.New("broadcast has more recipients")

type broadcastJob struct {
	ID primitive.ObjectID `bson:"_id"`
	SourceChatID int64 `bson:"source_chat_id"`
	SourceMessageID int64 `bson:"source_message_id"`
	Pin bool `bson:"pin"`
	Status string `bson:"status"`
	CreatedAt time.Time `bson:"created_at"`
	LastUserID string `bson:"last_user_id,omitempty"`
}

func (s *apiServer) enqueueBroadcast(ctx context.Context,db *mongo.Database,sourceChatID,sourceMessageID int64,pin bool)error{
	if sourceChatID==0||sourceMessageID==0{return fmt.Errorf("broadcast source message is missing")}
	_,err:=db.Collection("telegram_broadcast_jobs").InsertOne(ctx,bson.M{
		"source_chat_id":sourceChatID,"source_message_id":sourceMessageID,"pin":pin,
		"status":"queued","created_at":time.Now().UTC(),"attempts":0,
	})
	return err
}
func (s *apiServer) processBroadcastJob(ctx context.Context,db *mongo.Database,job broadcastJob)error{
	filter:=bson.M{"_id":bson.M{"$regex":"^user:"},"active":true}
	if job.LastUserID!=""{filter["_id"]=bson.M{"$regex":"^user:","$gt":job.LastUserID}}
	cur,err:=db.Collection("users").Find(ctx,filter,options.Find().SetProjection(bson.M{"_id":1}).SetSort(bson.D{{Key:"_id",Value:1}}).SetLimit(1000))
	if err!=nil{return err};defer cur.Close(ctx)
	delivered,failed,pinned,pinFailed:=0,0,0,0
	processed:=0
	for cur.Next(ctx){
		if ctx.Err()!=nil{return ctx.Err()}
		var row struct{ID string `bson:"_id"`};if cur.Decode(&row)!=nil{failed++;continue}
		processed++
		userID,parseErr:=strconv.ParseInt(strings.TrimPrefix(row.ID,"user:"),10,64);if parseErr!=nil{continue}
		job.LastUserID=row.ID;_,_=db.Collection("telegram_broadcast_jobs").UpdateOne(ctx,bson.M{"_id":job.ID},bson.M{"$set":bson.M{"last_user_id":job.LastUserID}})
		callCtx,cancel:=context.WithTimeout(ctx,8*time.Second)
		var sent struct{Result struct{MessageID int64 `json:"message_id"`} `json:"result"`}
		err:=callTelegram(callCtx,s.botToken,"copyMessage",map[string]any{"chat_id":userID,"from_chat_id":job.SourceChatID,"message_id":job.SourceMessageID},&sent)
		cancel()
		if err!=nil{failed++;if strings.Contains(strings.ToLower(err.Error()),"blocked")||strings.Contains(strings.ToLower(err.Error()),"deactivated"){_,_=db.Collection("users").UpdateOne(ctx,bson.M{"_id":row.ID},bson.M{"$set":bson.M{"active":false}})};if ctx.Err()!=nil{return ctx.Err()};time.Sleep(40*time.Millisecond);continue}
		delivered++
		if job.Pin{
			pinCtx,pinCancel:=context.WithTimeout(ctx,5*time.Second)
			err=callTelegram(pinCtx,s.botToken,"pinChatMessage",map[string]any{"chat_id":userID,"message_id":sent.Result.MessageID,"disable_notification":true},nil)
			pinCancel();if err!=nil{pinFailed++}else{pinned++}
		}
		time.Sleep(40*time.Millisecond)
	}
	if err:=cur.Err();err!=nil{return err}
	if processed>=1000{return errBroadcastMore}
	result:=fmt.Sprintf("Broadcast complete. Delivered: %d. Failed: %d.",delivered,failed)
	if job.Pin{result=fmt.Sprintf("Pin broadcast complete. Delivered: %d. Failed: %d. Pinned: %d. Pin failed: %d.",delivered,failed,pinned,pinFailed)}
	log.Printf("Go Telegram broadcast %s: %s",job.ID.Hex(),result)
	return nil
}
func runBroadcastWorker(ctx context.Context,s *apiServer){
	db:=s.database();if db==nil||s.botToken==""{return}
	coll:=db.Collection("telegram_broadcast_jobs")
	_,_=coll.Indexes().CreateOne(ctx,mongo.IndexModel{Keys:bson.D{{Key:"status",Value:1},{Key:"created_at",Value:1}},Options:options.Index().SetName("telegram_broadcast_queue_idx")})
	ticker:=time.NewTicker(2*time.Second);defer ticker.Stop()
	for{
		select{case <-ctx.Done():return;case <-ticker.C:
			now:=time.Now().UTC()
			var job broadcastJob
			err:=coll.FindOneAndUpdate(ctx,bson.M{"$or":bson.A{bson.M{"status":"queued"},bson.M{"status":"processing","lease_until":bson.M{"$lte":now}}}},bson.M{"$set":bson.M{"status":"processing","lease_until":now.Add(3*time.Minute)},"$inc":bson.M{"attempts":1}},options.FindOneAndUpdate().SetSort(bson.D{{Key:"created_at",Value:1}}).SetReturnDocument(options.After)).Decode(&job)
			if err!=nil{continue}
			jobCtx,cancel:=context.WithTimeout(ctx,2*time.Minute);err=s.processBroadcastJob(jobCtx,db,job);cancel()
			if err!=nil{update:=bson.M{"status":"queued","last_error":truncateWebhookError(err.Error()),"lease_until":time.Now().UTC()};if errors.Is(err,errBroadcastMore){update=bson.M{"status":"queued","lease_until":time.Now().UTC()}};_,_=coll.UpdateOne(ctx,bson.M{"_id":job.ID},bson.M{"$set":update});continue}
			_,_=coll.UpdateOne(ctx,bson.M{"_id":job.ID},bson.M{"$set":bson.M{"status":"processed","processed_at":time.Now().UTC()},"$unset":bson.M{"lease_until":"","last_error":""}})
		}
	}
}
