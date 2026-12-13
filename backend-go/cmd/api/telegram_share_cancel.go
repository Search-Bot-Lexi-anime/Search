package main

import (
 "context"
 "time"

 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
)

// Only this owner's queued/processing /share exports are cancelled.
// A background queue callback observes status=cancelled before each post.
func(s *apiServer)cancelOwnerShare(ctx context.Context,db *mongo.Database,ownerID int64)(int64,error){
 result,err:=db.Collection("telegram_share_jobs").UpdateMany(ctx,
  bson.M{"owner_id":ownerID,"status":bson.M{"$in":bson.A{"queued","processing"}}},
  bson.M{"$set":bson.M{"status":"cancelled","cancelled_at":time.Now().UTC()}})
 if err!=nil{return 0,err}
 return result.ModifiedCount,nil
}
