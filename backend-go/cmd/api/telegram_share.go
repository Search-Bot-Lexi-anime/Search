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

var errShareMore = errors.New("share export has more records")

func (s *apiServer) enqueueShare(ctx context.Context,db *mongo.Database,ownerID,destination int64)error{
	if destination==0{return fmt.Errorf("destination chat ID is required")}
	var me struct{Result struct{ID int64 `json:"id"`} `json:"result"`}
	if err:=callTelegram(ctx,s.botToken,"getMe",map[string]any{},&me);err!=nil{return err}
	var botMember struct{Result struct{Status string `json:"status"`;CanPost bool `json:"can_post_messages"`} `json:"result"`}
	if err:=callTelegram(ctx,s.botToken,"getChatMember",map[string]any{"chat_id":destination,"user_id":me.Result.ID},&botMember);err!=nil{return fmt.Errorf("could not verify bot permissions: %w",err)}
	if botMember.Result.Status!="administrator"&&botMember.Result.Status!="creator"{return fmt.Errorf("add the bot as an administrator in the destination chat")}
	var ownerMember struct{Result struct{Status string `json:"status"`;CanManage bool `json:"can_manage_chat"`} `json:"result"`}
	if err:=callTelegram(ctx,s.botToken,"getChatMember",map[string]any{"chat_id":destination,"user_id":ownerID},&ownerMember);err!=nil{return fmt.Errorf("could not verify your destination permissions: %w",err)}
	if ownerMember.Result.Status!="administrator"&&ownerMember.Result.Status!="creator"{return fmt.Errorf("you must be an administrator in the destination chat")}
	_,err:=db.Collection("telegram_share_jobs").InsertOne(ctx,bson.M{"destination_chat_id":destination,"status":"queued","created_at":time.Now().UTC(),"attempts":0})
	return err
}
func (s *apiServer) processShareJob(ctx context.Context,db *mongo.Database,job bson.M)error{
	jobID:=job["_id"]
	lastID:=fmt.Sprint(job["last_anime_id"])
	filter:=bson.M{};if lastID!=""&&lastID!="<nil>"{filter["id"]=bson.M{"$gt":lastID}}
	cur,err:=db.Collection("anime").Find(ctx,filter,options.Find().SetProjection(bson.M{"_id":0,"id":1}).SetSort(bson.D{{Key:"id",Value:1}}).SetLimit(100))
	if err!=nil{return err};defer cur.Close(ctx)
	processed:=0
	for cur.Next(ctx){
		if ctx.Err()!=nil{return ctx.Err()}
		var row struct{ID string `bson:"id"`};if cur.Decode(&row)!=nil||row.ID==""{continue};processed++
		postID,err:=strconv.ParseInt(row.ID,10,64);if err!=nil{continue}
		callCtx,cancel:=context.WithTimeout(ctx,8*time.Second)
		err=callTelegram(callCtx,s.botToken,"copyMessage",map[string]any{"chat_id":job["destination_chat_id"],"from_chat_id":getenvDataChannel(),"message_id":postID},nil)
		cancel()
		if err!=nil{return fmt.Errorf("share post %s: %w",row.ID,err)}
		_,_=db.Collection("telegram_share_jobs").UpdateOne(ctx,bson.M{"_id":jobID},bson.M{"$set":bson.M{"last_anime_id":row.ID}})
		time.Sleep(60*time.Millisecond)
	}
	if err:=cur.Err();err!=nil{return err}
	if processed>=100{return errShareMore}
	return nil
}
func getenvDataChannel()string{return strings.TrimSpace(os.Getenv("DATA_CHANNEL"))}
