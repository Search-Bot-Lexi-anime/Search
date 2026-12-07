package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type savedTitlesRequest struct { AnimeIDs []string `json:"anime_ids"` }

func (s *apiServer) getSavedTitles(c *gin.Context) {
	userID := telegramUserID(c.GetHeader("X-Telegram-Init-Data"), s.botToken)
	if userID == "" { c.JSON(http.StatusUnauthorized,gin.H{"error":"Open Lexi Anime inside Telegram to sync saved titles"}); return }
	db,ok:=s.requireDatabase(c);if !ok{return}
	ctx,cancel:=context.WithTimeout(c.Request.Context(),5*time.Second);defer cancel()
	var doc struct { AnimeIDs []string `bson:"anime_ids"` }
	err:=db.Collection("web_user_saved").FindOne(ctx,bson.M{"_id":userID}).Decode(&doc)
	if err!=nil&&!errorsIsNoDocuments(err){c.JSON(503,gin.H{"error":"Saved titles are temporarily unavailable"});return}
	if doc.AnimeIDs==nil{doc.AnimeIDs=[]string{}}
	c.Header("Cache-Control","no-store")
	c.JSON(200,gin.H{"anime_ids":doc.AnimeIDs})
}

func (s *apiServer) putSavedTitles(c *gin.Context) {
	userID := telegramUserID(c.GetHeader("X-Telegram-Init-Data"), s.botToken)
	if userID == "" { c.JSON(http.StatusUnauthorized,gin.H{"error":"Open Lexi Anime inside Telegram to sync saved titles"}); return }
	var input savedTitlesRequest
	if err:=c.ShouldBindJSON(&input);err!=nil{c.JSON(400,gin.H{"error":"anime_ids must be a list"});return}
	if len(input.AnimeIDs)>1000{c.JSON(400,gin.H{"error":"You can save up to 1000 anime titles"});return}
	ids:=make([]string,0,len(input.AnimeIDs));seen:=map[string]bool{}
	for _,id:=range input.AnimeIDs{id=strings.TrimSpace(id);if id==""||len(id)>100||seen[id]{continue};seen[id]=true;ids=append(ids,id)}
	sort.Strings(ids)
	db,ok:=s.requireDatabase(c);if !ok{return}
	ctx,cancel:=context.WithTimeout(c.Request.Context(),6*time.Second);defer cancel()
	if len(ids)>0{
		cur,err:=db.Collection("web_anime_catalog").Find(ctx,bson.M{"anime_id":bson.M{"$in":ids},"is_hub":bson.M{"$ne":true}},options.Find().SetProjection(bson.M{"_id":0,"anime_id":1}))
		if err!=nil{c.JSON(503,gin.H{"error":"Could not validate saved titles"});return}
		found:=map[string]bool{};for cur.Next(ctx){var row struct{ID string `bson:"anime_id"`};if cur.Decode(&row)==nil{found[row.ID]=true}}
		if err:=cur.Err();err!=nil{_ = cur.Close(ctx);c.JSON(503,gin.H{"error":"Could not validate saved titles"});return};_ = cur.Close(ctx)
		valid:=make([]string,0,len(ids));for _,id:=range ids{if found[id]{valid=append(valid,id)}};ids=valid
	}
	_,err:=db.Collection("web_user_saved").UpdateOne(ctx,bson.M{"_id":userID},bson.M{"$set":bson.M{"anime_ids":ids,"updated_at":time.Now().UTC()}},options.Update().SetUpsert(true))
	if err!=nil{c.JSON(503,gin.H{"error":"Could not save your titles"});return}
	c.Header("Cache-Control","no-store")
	c.JSON(200,gin.H{"ok":true,"anime_ids":ids})
}

func errorsIsNoDocuments(err error) bool { return err==mongo.ErrNoDocuments }
