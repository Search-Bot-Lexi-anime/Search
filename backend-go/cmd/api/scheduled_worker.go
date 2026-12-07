package main

import (
	"context"
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (s *apiServer) runScheduledWorker(c *gin.Context) {
	secret:=strings.TrimSpace(os.Getenv("CRON_SECRET"))
	provided:=strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"),"Bearer "))
	if secret=="" { c.JSON(http.StatusServiceUnavailable,gin.H{"error":"CRON_SECRET is not configured"});return }
	if subtle.ConstantTimeCompare([]byte(secret),[]byte(provided))!=1 { c.JSON(http.StatusForbidden,gin.H{"error":"Unauthorized"});return }
	db,ok:=s.requireDatabase(c);if !ok{return}
	ctx,cancel:=context.WithTimeout(c.Request.Context(),45*time.Second);defer cancel()
	s.revokeDueInvites(ctx)
	coll:=db.Collection("telegram_broadcast_jobs")
	now:=time.Now().UTC()
	var job broadcastJob
	err:=coll.FindOneAndUpdate(ctx,bson.M{"$or":bson.A{bson.M{"status":"queued"},bson.M{"status":"processing","lease_until":bson.M{"$lte":now}}}},bson.M{"$set":bson.M{"status":"processing","lease_until":now.Add(2*time.Minute)},"$inc":bson.M{"attempts":1}},options.FindOneAndUpdate().SetSort(bson.D{{Key:"created_at",Value:1}}).SetReturnDocument(options.After)).Decode(&job)
	if err!=nil {
		if err!=mongo.ErrNoDocuments { c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Could not claim a broadcast job"});return }
		var shareJob bson.M
		shareErr:=db.Collection("telegram_share_jobs").FindOneAndUpdate(ctx,bson.M{"$or":bson.A{bson.M{"status":"queued"},bson.M{"status":"processing","lease_until":bson.M{"$lte":now}}}},bson.M{"$set":bson.M{"status":"processing","lease_until":now.Add(2*time.Minute)},"$inc":bson.M{"attempts":1}},options.FindOneAndUpdate().SetSort(bson.D{{Key:"created_at",Value:1}}).SetReturnDocument(options.After)).Decode(&shareJob)
		if shareErr==mongo.ErrNoDocuments { c.JSON(http.StatusOK,gin.H{"ok":true,"broadcast":"idle","share":"idle","invites":"swept"});return }
		if shareErr!=nil { c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Could not claim a share job"});return }
		shareErr=s.processShareJob(ctx,db,shareJob)
		if shareErr!=nil { status:="queued";update:=bson.M{"status":status,"last_error":truncateWebhookError(shareErr.Error()),"lease_until":time.Now().UTC()};if shareErr==errShareMore{update=bson.M{"status":status,"lease_until":time.Now().UTC()}};_,_=db.Collection("telegram_share_jobs").UpdateOne(ctx,bson.M{"_id":shareJob["_id"]},bson.M{"$set":update});if shareErr==errShareMore{c.JSON(http.StatusOK,gin.H{"ok":true,"share":"continued"});return};c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Share batch will be retried"});return }
		_,shareErr=db.Collection("telegram_share_jobs").UpdateOne(ctx,bson.M{"_id":shareJob["_id"]},bson.M{"$set":bson.M{"status":"processed","processed_at":time.Now().UTC()},"$unset":bson.M{"lease_until":"","last_error":""}})
		if shareErr!=nil{c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Share completion could not be persisted"});return}
		c.JSON(http.StatusOK,gin.H{"ok":true,"share":"processed","invites":"swept"});return
	}
	if err=s.processBroadcastJob(ctx,db,job);err!=nil {
		update:=bson.M{"status":"queued","last_error":truncateWebhookError(err.Error()),"lease_until":time.Now().UTC()}
		if err==errBroadcastMore { update=bson.M{"status":"queued","lease_until":time.Now().UTC()} }
		_,_=coll.UpdateOne(ctx,bson.M{"_id":job.ID},bson.M{"$set":update})
		if err==errBroadcastMore { c.JSON(http.StatusOK,gin.H{"ok":true,"broadcast":"continued"});return }
		c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Broadcast batch will be retried"});return
	}
	_,err=coll.UpdateOne(ctx,bson.M{"_id":job.ID},bson.M{"$set":bson.M{"status":"processed","processed_at":time.Now().UTC()},"$unset":bson.M{"lease_until":"","last_error":""}})
	if err!=nil { c.JSON(http.StatusServiceUnavailable,gin.H{"error":"Broadcast completion could not be persisted"});return }
	c.JSON(http.StatusOK,gin.H{"ok":true,"broadcast":"processed"})
}
