package main

import (
 "context"
 "crypto/hmac"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "log"
 "net/http"
 "net/url"
 "os"
 "regexp"
 "strconv"
 "strings"
 "sync"
 "time"
 "github.com/gin-gonic/gin"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

type apiServer struct {
 client *mongo.Client
 telegramClient *http.Client
 profileMu sync.Mutex
 profileData tgUser
 profileExpiresAt time.Time
 home homeCache
 botIndexMu sync.Mutex
 botIndex *botSearchIndex
 queueClient *http.Client
 dbName string
 botToken string
 webhookSecret string
 owners map[string]struct{}
}
func newRouter() *gin.Engine { return newRouterWithDependencies(nil,"Search","",nil) }
func newRouterWithDependencies(client *mongo.Client,dbName,botToken string,owners map[string]struct{}) *gin.Engine {
 return newRouterWithWebhookDependencies(client,dbName,botToken,"",owners)
}
func newRouterWithWebhookDependencies(client *mongo.Client,dbName,botToken,webhookSecret string,owners map[string]struct{}) *gin.Engine {
 if strings.TrimSpace(dbName)==""{dbName="Search"}
 s:=&apiServer{client:client,dbName:dbName,botToken:botToken,webhookSecret:webhookSecret,owners:owners}
 r:=gin.New();r.Use(gin.Recovery(),s.queueMiddleware())
 r.GET("/health",func(c *gin.Context){c.Header("Cache-Control","no-store");c.JSON(http.StatusOK,gin.H{"ok":true,"service":"lexi-anime-go","status":"healthy"})})
 r.GET("/ready",s.ready)
 r.POST("/telegram/webhook",s.telegramWebhook)
 r.POST("/internal/telegram/activate",s.activateTelegramWebhook)
 r.GET("/internal/worker",s.runScheduledWorker)
 r.POST("/internal/queue-batch",s.runQueueBatch)
 r.GET("/api/home-sync",s.syncHome)
 r.GET("/api/animes",s.listAnimes)
 r.GET("/api/anime/:anime_id",s.getAnime)
 r.GET("/api/search",s.searchAnime)
 r.GET("/api/catalog-selections",s.catalogSelections)
 r.POST("/api/get-channel-link",s.createChannelLink)
 r.GET("/api/saved",s.getSavedTitles)
 r.PUT("/api/saved",s.devicePreferenceOnly)
 r.POST("/api/activity",s.devicePreferenceOnly)
 r.GET("/api/admin/access",s.adminAccess)
 r.GET("/api/admin/catalog",s.adminCatalog)
 r.POST("/api/admin/catalog",s.invalidateHomeAfter(s.createCatalog))
 r.PUT("/api/admin/catalog/:anime_id",s.invalidateHomeAfter(s.updateCatalog))
 r.PUT("/api/admin/catalog/:anime_id/visuals",s.invalidateHomeAfter(s.updateCatalogVisuals))
 r.DELETE("/api/admin/catalog/:anime_id",s.invalidateHomeAfter(s.deleteCatalog))
 r.PUT("/api/admin/catalog-selections",s.invalidateHomeAfter(s.updateCatalogSelections))
 return r
}
func(s *apiServer)database()*mongo.Database{if s.client==nil{return nil};return s.client.Database(s.dbName)}
func(s *apiServer)ready(c *gin.Context){
 c.Header("Cache-Control","no-store")
 if strings.TrimSpace(s.botToken)==""{c.JSON(503,gin.H{"ok":false,"status":"not_configured","message":"BOT_TOKEN is required for Telegram invite operations."});return}
 if s.client==nil{c.JSON(503,gin.H{"ok":false,"status":"not_configured","message":"MONGODB_URI is required before this service can accept traffic."});return}
 // Initial TLS/authentication can exceed two seconds on a cold instance.
 ctx,cancel:=context.WithTimeout(c.Request.Context(),8*time.Second);defer cancel()
 if err:=s.client.Ping(ctx,nil);err!=nil{c.JSON(503,gin.H{"ok":false,"status":"dependency_unavailable"});return}
 // Explicitly enabled production cutover: a successful readiness request
 // reconciles Telegram webhook and menu via the same tested Go process.
 // This is intentionally disabled in previews and when the release flag is 0.
 if goWebhookCutoverEnabled(){
  activationCtx,stop:=context.WithTimeout(c.Request.Context(),20*time.Second)
  err:=s.syncProductionTelegram(activationCtx);stop()
  if err!=nil{c.JSON(503,gin.H{"ok":false,"status":"telegram_activation_failed"});return}
 }
 c.JSON(200,gin.H{"ok":true,"status":"ready","database":s.dbName,"telegram_go":goWebhookCutoverEnabled()})
}
func(s *apiServer)requireDatabase(c *gin.Context)(*mongo.Database,bool){db:=s.database();if db==nil{c.JSON(503,gin.H{"error":"MongoDB is not configured"});return nil,false};return db,true}
func publicProjection()bson.M{return bson.M{"_id":0,"seasons.telegram_channel_id":0,"seasons.chat_id":0,"chat_id":0}}
func parseBoundedInt(raw string,fallback,min,max int)(int,bool){if raw==""{return fallback,true};n,err:=strconv.Atoi(raw);return n,err==nil&&n>=min&&n<=max}
func(s *apiServer)listAnimes(c *gin.Context){
 db,ok:=s.requireDatabase(c);if !ok{return}
 query:=strings.TrimSpace(c.Query("q"));if len(query)>80{query=query[:80]}
 category:=strings.ToLower(strings.TrimSpace(c.Query("category")));filter:=bson.M{}
 if query!=""{pattern:=primitive.Regex{Pattern:regexp.QuoteMeta(query),Options:"i"};filter["$or"]=bson.A{bson.M{"title":pattern},bson.M{"alt_titles":pattern}}}
 if category!=""&&category!="all"{filter["categories"]=category}
 page,validPage:=parseBoundedInt(c.Query("page"),1,1,10000);limit,validLimit:=parseBoundedInt(c.Query("limit"),100,1,100)
 if !validPage||!validLimit{c.JSON(400,gin.H{"error":"page and limit must be valid positive integers"});return}
 collection:=db.Collection("web_anime_catalog");ctx,cancel:=context.WithTimeout(c.Request.Context(),8*time.Second);defer cancel()
 // The web app only needs the limit+1 continuation flag, not an expensive full count on every page.
 if c.Query("total")!="0"{total,err:=collection.CountDocuments(ctx,filter);if err!=nil{c.JSON(503,gin.H{"error":"Catalogue query failed"});return};c.Header("X-Total-Count",strconv.FormatInt(total,10))}
 opts:=options.Find().SetProjection(publicProjection()).SetSort(bson.D{{Key:"title",Value:1},{Key:"anime_id",Value:1}}).SetSkip(int64((page-1)*limit)).SetLimit(int64(limit+1))
 cursor,err:=collection.Find(ctx,filter,opts);if err!=nil{c.JSON(503,gin.H{"error":"Catalogue query failed"});return};defer cursor.Close(ctx)
 rows:=make([]bson.M,0,limit+1)
 for cursor.Next(ctx){var row bson.M;if cursor.Decode(&row)!=nil{c.JSON(500,gin.H{"error":"Catalogue decode failed"});return};rows=append(rows,row)}
 if cursor.Err()!=nil{c.JSON(503,gin.H{"error":"Catalogue query failed"});return};hasMore:=len(rows)>limit;if hasMore{rows=rows[:limit]}
 c.Header("Cache-Control","no-store");c.Header("X-Page",strconv.Itoa(page));c.Header("X-Page-Size",strconv.Itoa(limit));c.Header("X-Has-More",strconv.FormatBool(hasMore));if hasMore{c.Header("X-Next-Page",strconv.Itoa(page+1))};c.JSON(200,rows)
}
func(s *apiServer)getAnime(c *gin.Context){
 db,ok:=s.requireDatabase(c);if !ok{return};id:=strings.TrimSpace(c.Param("anime_id"));if id==""||len(id)>100{c.JSON(400,gin.H{"error":"Invalid anime ID"});return}
 ctx,cancel:=context.WithTimeout(c.Request.Context(),4*time.Second);defer cancel();var anime bson.M
 err:=db.Collection("web_anime_catalog").FindOne(ctx,bson.M{"anime_id":id,"is_hub":bson.M{"$ne":true}},options.FindOne().SetProjection(publicProjection())).Decode(&anime)
 if errors.Is(err,mongo.ErrNoDocuments){c.JSON(404,gin.H{"error":"Anime not found"});return};if err!=nil{c.JSON(503,gin.H{"error":"Anime details are temporarily unavailable"});return}
 c.Header("Cache-Control","public, max-age=60, stale-while-revalidate=300");c.JSON(200,anime)
}
func(s *apiServer)searchAnime(c *gin.Context){
 db,ok:=s.requireDatabase(c);if !ok{return};query:=strings.TrimSpace(c.Query("q"));if len(query)>100{query=query[:100]}
 if len([]rune(query))<2{c.JSON(200,gin.H{"query":query,"results":[]any{},"total":0,"engine":"none","has_more":false});return}
 limit,valid:=parseBoundedInt(c.Query("limit"),30,1,50);if !valid{c.JSON(400,gin.H{"error":"limit must be a valid positive integer"});return}
 category:=strings.ToLower(strings.TrimSpace(c.Query("category")));filters:=bson.M{"is_hub":bson.M{"$ne":true}}
 if category!=""&&category!="all"&&category!="catalog"{if category=="ongoing"{filters["$or"]=bson.A{bson.M{"is_ongoing":true},bson.M{"status":"RELEASING"},bson.M{"categories":"ongoing"}}}else{filters["categories"]=category}}
 if raw:=strings.TrimSpace(c.Query("year"));raw!=""{year,err:=strconv.Atoi(raw);if err!=nil{c.JSON(400,gin.H{"error":"year must be numeric"});return};filters["year"]=year}
 for _,key:=range []string{"format","status"}{if value:=strings.TrimSpace(c.Query(key));value!=""{filters[key]=value}}
 paths:=[]string{"title","alt_titles","title_english","title_romaji","title_japanese","title_hindi","search_aliases","anilist_query"};should:=bson.A{}
 for _,path:=range paths{boost:=5;if path=="title"||path=="title_english"||path=="title_romaji"{boost=8};should=append(should,bson.M{"autocomplete":bson.M{"query":query,"path":path,"fuzzy":bson.M{"maxEdits":1,"prefixLength":1,"maxExpansions":50},"score":bson.M{"boost":bson.M{"value":boost}}}})}
 should=append(should,bson.M{"text":bson.M{"query":query,"path":paths,"fuzzy":bson.M{"maxEdits":1,"prefixLength":1,"maxExpansions":50},"score":bson.M{"boost":bson.M{"value":4}}}})
 pipeline:=mongo.Pipeline{
  {{Key:"$search",Value:bson.M{"index":"lexi_anime_search","compound":bson.M{"should":should,"minimumShouldMatch":1}}}},
  {{Key:"$match",Value:filters}},{{Key:"$addFields",Value:bson.M{"search_score":bson.M{"$meta":"searchScore"}}}},
  {{Key:"$match",Value:bson.M{"search_score":bson.M{"$gte":35}}}},{{Key:"$sort",Value:bson.D{{Key:"search_score",Value:-1},{Key:"title",Value:1}}}},
  {{Key:"$limit",Value:limit+1}},{{Key:"$project",Value:publicProjection()}},
 }
 ctx,cancel:=context.WithTimeout(c.Request.Context(),5*time.Second);defer cancel()
 cur,err:=db.Collection("web_anime_catalog").Aggregate(ctx,pipeline,options.Aggregate().SetMaxTime(1800*time.Millisecond))
 if err==nil{defer cur.Close(ctx);rows:=make([]bson.M,0,limit+1);for cur.Next(ctx){var row bson.M;if cur.Decode(&row)!=nil{rows=nil;break};rows=append(rows,row)}
  if cur.Err()==nil&&rows!=nil{hasMore:=len(rows)>limit;if hasMore{rows=rows[:limit]};c.JSON(200,gin.H{"query":query,"results":rows,"total":len(rows),"engine":"atlas-search","has_more":hasMore});return}}
 fallback,findErr:=db.Collection("web_anime_catalog").Find(ctx,filters,options.Find().SetProjection(publicProjection()).SetLimit(2500))
 if findErr!=nil{c.JSON(503,gin.H{"error":"Search is temporarily unavailable"});return};defer fallback.Close(ctx)
 candidates:=make([]bson.M,0,2500);for fallback.Next(ctx){var row bson.M;if fallback.Decode(&row)!=nil{continue};candidates=append(candidates,row)}
 if fallback.Err()!=nil{c.JSON(503,gin.H{"error":"Search is temporarily unavailable"});return}
 rows,hasMore,total:=rankFuzzyCandidates(query,candidates,limit);c.JSON(200,gin.H{"query":query,"results":rows,"total":total,"engine":"go-fuzzy-fallback","has_more":hasMore})
}
func idsFromRows(ctx context.Context,collection *mongo.Collection,filter bson.M,sort bson.D,limit int64)([]string,error){
 opts:=options.Find().SetProjection(bson.M{"_id":0,"anime_id":1}).SetSort(sort);if limit>0{opts.SetLimit(limit)}
 cur,err:=collection.Find(ctx,filter,opts);if err!=nil{return nil,err};defer cur.Close(ctx);ids:=[]string{}
 for cur.Next(ctx){var row struct{AnimeID string `bson:"anime_id"`};if err:=cur.Decode(&row);err!=nil{return nil,err};if row.AnimeID!=""{ids=append(ids,row.AnimeID)}};return ids,cur.Err()
}
func(s *apiServer)catalogSelections(c *gin.Context){
 db,ok:=s.requireDatabase(c);if !ok{return};ctx,cancel:=context.WithTimeout(c.Request.Context(),8*time.Second);defer cancel();catalog:=db.Collection("web_anime_catalog");var saved bson.M
 err:=db.Collection("web_catalog_settings").FindOne(ctx,bson.M{"_id":"home_sections"}).Decode(&saved)
 if err!=nil&&!errors.Is(err,mongo.ErrNoDocuments){c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}
 defaults:=map[string][]string{}
 if errors.Is(err,mongo.ErrNoDocuments){
  var e error
  defaults["ongoing_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true},"$or":bson.A{bson.M{"is_ongoing":true},bson.M{"status":"RELEASING"}}},bson.D{{Key:"title",Value:1}},0);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}
  defaults["trending_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true},"is_trending":true},bson.D{{Key:"rating",Value:-1},{Key:"title",Value:1}},0);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}
  defaults["hero_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true},"is_featured":true},bson.D{{Key:"title",Value:1}},10);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}
  if len(defaults["hero_ids"])==0{n:=len(defaults["trending_ids"]);if n>6{n=6};defaults["hero_ids"]=defaults["trending_ids"][:n]}
  defaults["new_anime_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true}},bson.D{{Key:"year",Value:-1},{Key:"title",Value:1}},0);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}
  defaults["top_pick_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true}},bson.D{{Key:"rating",Value:-1},{Key:"title",Value:1}},0);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}
  defaults["movie_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true},"format":"Movie"},bson.D{{Key:"title",Value:1}},0);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}
 }
 if !errors.Is(err,mongo.ErrNoDocuments){
  var e error
  if _,exists:=saved["new_anime_ids"];!exists{defaults["new_anime_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true}},bson.D{{Key:"year",Value:-1},{Key:"title",Value:1}},0);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}}
  if _,exists:=saved["top_pick_ids"];!exists{defaults["top_pick_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true}},bson.D{{Key:"rating",Value:-1},{Key:"title",Value:1}},0);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}}
  if _,exists:=saved["movie_ids"];!exists{defaults["movie_ids"],e=idsFromRows(ctx,catalog,bson.M{"is_hub":bson.M{"$ne":true},"format":"Movie"},bson.D{{Key:"title",Value:1}},0);if e!=nil{c.JSON(503,gin.H{"error":"Catalogue settings unavailable"});return}}
 }
 result:=gin.H{"has_saved":!errors.Is(err,mongo.ErrNoDocuments)};keys:=[]string{"ongoing_ids","trending_ids","new_anime_ids","top_pick_ids","hero_ids","movie_ids"}
 for _,key:=range keys{if saved!=nil{if value,exists:=saved[key];exists{result[key]=value;continue}};if values,exists:=defaults[key];exists{result[key]=values}else{result[key]=[]string{}}};c.JSON(200,result)
}
func parseTelegramOwner(raw,token string,owners map[string]struct{})bool{
 if raw==""||token==""||len(owners)==0{return false};values,err:=url.ParseQuery(raw);if err!=nil{return false};supplied:=values.Get("hash");values.Del("hash")
 authDate,err:=strconv.ParseInt(values.Get("auth_date"),10,64);if err!=nil{return false};now:=time.Now().Unix();if authDate>now+60||now-authDate>86400||supplied==""{return false}
 keys:=make([]string,0,len(values));for key:=range values{keys=append(keys,key)};sortStrings(keys)
 lines:=make([]string,0,len(keys));for _,key:=range keys{for _,value:=range values[key]{lines=append(lines,key+"="+value)}}
 secretMac:=hmac.New(sha256.New,[]byte("WebAppData"));secretMac.Write([]byte(token));secret:=secretMac.Sum(nil)
 checkMac:=hmac.New(sha256.New,secret);checkMac.Write([]byte(strings.Join(lines,"\n")));expected:=hex.EncodeToString(checkMac.Sum(nil))
 if !hmac.Equal([]byte(expected),[]byte(strings.ToLower(supplied))){return false};var user struct{ID json.Number `json:"id"`};if json.Unmarshal([]byte(values.Get("user")),&user)!=nil{return false};_,ok:=owners[user.ID.String()];return ok
}
func sortStrings(values []string){for i:=1;i<len(values);i++{for j:=i;j>0&&values[j]<values[j-1];j--{values[j],values[j-1]=values[j-1],values[j]}}}
func(s *apiServer)isOwner(c *gin.Context)bool{return parseTelegramOwner(c.GetHeader("X-Telegram-Init-Data"),s.botToken,s.owners)}
func(s *apiServer)adminAccess(c *gin.Context){c.JSON(200,gin.H{"is_owner":s.isOwner(c)})}
func(s *apiServer)adminCatalog(c *gin.Context){
 if !s.isOwner(c){c.JSON(403,gin.H{"error":"Owner authentication required"});return};db,ok:=s.requireDatabase(c);if !ok{return}
 ctx,cancel:=context.WithTimeout(c.Request.Context(),8*time.Second);defer cancel();cur,err:=db.Collection("web_anime_catalog").Find(ctx,bson.M{"is_hub":bson.M{"$ne":true}},options.Find().SetProjection(bson.M{"_id":0}).SetSort(bson.D{{Key:"title",Value:1}}).SetLimit(1000))
 if err!=nil{c.JSON(503,gin.H{"error":"Catalogue query failed"});return};defer cur.Close(ctx);rows:=[]bson.M{}
 for cur.Next(ctx){var row bson.M;if cur.Decode(&row)!=nil{c.JSON(500,gin.H{"error":"Catalogue decode failed"});return};rows=append(rows,row)}
 if cur.Err()!=nil{c.JSON(503,gin.H{"error":"Catalogue query failed"});return};c.JSON(200,rows)
}
func loadOwnerIDs() map[string]struct{} {
 owners := map[string]struct{}{}
 for _, value := range os.Environ() {
  parts := strings.SplitN(value,"=",2)
  if len(parts)!=2 { continue }
  name := parts[0]
  if name=="OWNER_ID" || name=="OWNER_IDS" || (strings.HasPrefix(name,"OWNER_ID_") && len(name)>9) {
   for _, id := range strings.Split(parts[1],",") {
    id = strings.TrimSpace(id)
    if _, err := strconv.ParseInt(id,10,64); err==nil { owners[id]=struct{}{} }
   }
  }
 }
 return owners
}
func main(){
 if os.Getenv("GIN_MODE")==""{gin.SetMode(gin.ReleaseMode)};addr:=os.Getenv("ADDR");if addr==""{if port:=os.Getenv("PORT");port!=""{addr=":"+port}else{addr=":8080"}}
 dbName:=os.Getenv("DATABASE_NAME");if dbName==""{dbName="Search"};var client *mongo.Client
 if uri:=strings.TrimSpace(os.Getenv("MONGODB_URI"));uri!=""{
  ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
  connected,err:=mongo.Connect(ctx,options.Client().ApplyURI(uri).SetAppName("Search-Bot-Lexi-anime-Go").SetServerSelectionTimeout(5*time.Second).SetConnectTimeout(5*time.Second).SetSocketTimeout(10*time.Second).SetMaxPoolSize(20).SetRetryWrites(true));cancel()
  if err!=nil{log.Print("MongoDB initial connection failed; readiness will remain closed (credentials withheld)")}else{client=connected}}
 api:=newRouterWithWebhookDependencies(client,dbName,os.Getenv("BOT_TOKEN"),os.Getenv("WEBHOOK_SECRET"),loadOwnerIDs())
 workerCtx,stopWorkers:=context.WithCancel(context.Background());defer stopWorkers()
 workerServer:=&apiServer{client:client,dbName:dbName,botToken:os.Getenv("BOT_TOKEN"),webhookSecret:os.Getenv("WEBHOOK_SECRET"),owners:loadOwnerIDs()}
 if inProcessWorkersEnabled(){go runInviteRevokeWorker(workerCtx,workerServer);go runBroadcastWorker(workerCtx,workerServer)}
 server:=&http.Server{Addr:addr,Handler:api,ReadHeaderTimeout:5*time.Second,ReadTimeout:15*time.Second,WriteTimeout:55*time.Second,IdleTimeout:60*time.Second}
 log.Printf("Lexi Anime Go API listening on %s",addr);if err:=server.ListenAndServe();err!=nil&&err!=http.ErrServerClosed{log.Fatal(err)}
}
