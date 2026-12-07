package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "net/url"
 "os"
 "strings"
 "testing"
 "time"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

// Opt-in service checks run inside the hosting environment. Credentials never
// leave that environment. No writes, messages, webhook changes or job consumption.
func TestProductionDependencies(t *testing.T) {
 if os.Getenv("LEXI_RUN_INTEGRATION")!="1" { t.Skip("read-only service checks are opt-in") }
 uri,token:=strings.TrimSpace(os.Getenv("MONGODB_URI")),strings.TrimSpace(os.Getenv("BOT_TOKEN"))
 if uri==""||token=="" { t.Fatal("MONGODB_URI and BOT_TOKEN must be configured") }
 ctx,cancel:=context.WithTimeout(context.Background(),60*time.Second);defer cancel()
 client,err:=mongo.Connect(ctx,options.Client().ApplyURI(uri).SetServerSelectionTimeout(8*time.Second))
 if err!=nil { t.Fatal("MongoDB configuration failed; credentials withheld") }
 defer func(){c,done:=context.WithTimeout(context.Background(),3*time.Second);defer done();_=client.Disconnect(c)}()
 if client.Ping(ctx,nil)!=nil {t.Fatal("MongoDB ping failed; credentials withheld")}
 name:=strings.TrimSpace(os.Getenv("DATABASE_NAME"));if name=="" {name="Search"}
 count,err:=client.Database(name).Collection("web_anime_catalog").CountDocuments(ctx,bson.M{})
 if err!=nil {t.Fatal("Catalogue read failed; credentials withheld")}
 t.Logf("MongoDB ping and catalogue read passed (%d records)",count)
 router:=newRouterWithWebhookDependencies(client,name,token,os.Getenv("WEBHOOK_SECRET"),loadOwnerIDs())
 for _,path:=range []string{"/health","/ready","/api/animes?page=1&limit=2","/api/search?q=naruto","/api/catalog-selections","/api/admin/access"}{
  req:=httptest.NewRequest(http.MethodGet,path,nil).WithContext(ctx);w:=httptest.NewRecorder();router.ServeHTTP(w,req)
  if w.Code!=200||!json.Valid(w.Body.Bytes()){t.Errorf("Read-only route %s failed with HTTP %d",path,w.Code)}else{t.Logf("Read-only route %s passed (HTTP 200 JSON)",path)}
 }
 var me struct{OK bool `json:"ok"`;Result struct{IsBot bool `json:"is_bot"`} `json:"result"`}
 if callTelegram(ctx,token,"getMe",map[string]any{},&me)!=nil||!me.OK||!me.Result.IsBot {t.Fatal("Telegram getMe failed; credentials withheld")}
 t.Log("Telegram getMe passed")
 var wh struct{Result struct{URL string `json:"url"`;Pending int `json:"pending_update_count"`} `json:"result"`}
 if callTelegram(ctx,token,"getWebhookInfo",map[string]any{},&wh)!=nil {t.Fatal("Telegram getWebhookInfo failed; credentials withheld")}
 parsed,err:=url.Parse(wh.Result.URL);if err!=nil {t.Fatal("Webhook URL invalid; value withheld")}
 // Never log a webhook path: legacy deployments sometimes use a secret in it.
 t.Logf("Webhook unchanged: configured=%t host=%s pending=%d",wh.Result.URL!="",parsed.Hostname(),wh.Result.Pending)
}
