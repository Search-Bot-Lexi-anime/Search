package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestProductionGoWebhookCutoverKeepsPendingUpdates(t *testing.T){
 t.Setenv("VERCEL_ENV","production")
 t.Setenv("GO_WEBHOOK_CUTOVER","1")
 t.Setenv("GO_WEBHOOK_ORIGIN","https://search-searchbot0.vercel.app")
 t.Setenv("WEB_APP_URL","https://search.sharebot33029.workers.dev/app")
 seen:=[]string{}
 webhookReads:=0
 client:=&http.Client{Transport:safetyRoundTripper(func(req *http.Request)(*http.Response,error){
  method:=req.URL.Path[strings.LastIndex(req.URL.Path,"/")+1:]
  seen=append(seen,method)
  var body map[string]any
  _=json.NewDecoder(req.Body).Decode(&body)
  result:=`{"ok":true,"result":true}`
  switch method{
  case "getWebhookInfo":
   webhookReads++
   if webhookReads==1{result=`{"ok":true,"result":{"url":"https://search-searchbot0.vercel.app/telegram/webhook","allowed_updates":["callback_query"]}}`}else{result=`{"ok":true,"result":{"url":"https://search-searchbot0.vercel.app/telegram/webhook","allowed_updates":["message","edited_message","channel_post","callback_query","chat_join_request","chat_member"]}}`}
  case "setWebhook":
   if body["url"]!="https://search-searchbot0.vercel.app/telegram/webhook"||body["secret_token"]!="safe-secret"||body["drop_pending_updates"]!=false{t.Fatalf("unsafe webhook registration: %#v",body)}
   values,ok:=body["allowed_updates"].([]any);if !ok||len(values)!=6{t.Fatalf("missing update coverage: %#v",body)}
  case "getChatMenuButton":result=`{"ok":true,"result":{"type":"default"}}`
  case "getMyCommands":result=`{"ok":true,"result":[]}`
  case "setMyCommands":
   commands,ok:=body["commands"].([]any);if !ok||len(commands)!=1{t.Fatalf("bad original public command menu: %#v",body)}
   cmd,_:=commands[0].(map[string]any);if cmd["command"]!="start"{t.Fatalf("missing original start command: %#v",body)}
  case "setChatMenuButton":
   menu,ok:=body["menu_button"].(map[string]any);if !ok||menu["type"]!="web_app"||menu["text"]!="Index"{t.Fatalf("bad Mini App menu: %#v",body)}
   app,_:=menu["web_app"].(map[string]any);if app["url"]!="https://search.sharebot33029.workers.dev/app"{t.Fatalf("wrong mini app: %#v",body)}
  default:t.Fatalf("unexpected Telegram method: %s",method)
  }
  return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(result)),Header:make(http.Header)},nil
 })}
 s:=&apiServer{botToken:"TEST_BOT_TOKEN",webhookSecret:"safe-secret",telegramClient:client}
 if err:=s.syncProductionTelegram(context.Background());err!=nil{t.Fatal(err)}
 if len(seen)!=7||webhookReads!=2{t.Fatalf("missing status verification: %v",seen)}
}

func TestGoWebhookCutoverRequiresProductionAndSecret(t *testing.T){
 t.Setenv("GO_WEBHOOK_CUTOVER","1")
 t.Setenv("VERCEL_ENV","preview")
 if goWebhookCutoverEnabled(){t.Fatal("preview must never claim production bot")}
 s:=&apiServer{}
 if err:=s.syncProductionTelegram(context.Background());err==nil{t.Fatal("preview could sync webhook")}
 t.Setenv("VERCEL_ENV","production")
 t.Setenv("CRON_SECRET","test-only-cron-secret")
 handler:=newRouterWithWebhookDependencies(nil,"Search","","",nil)
 req:=httptest.NewRequest("POST","/internal/telegram/activate",strings.NewReader("{}"))
 recorder:=httptest.NewRecorder()
 handler.ServeHTTP(recorder,req)
 if recorder.Code!=403{t.Fatalf("untrusted request accepted: %d",recorder.Code)}
}

func TestGoWebhookOriginMustBeHTTPS(t *testing.T){
 t.Setenv("GO_WEBHOOK_ORIGIN","http://localhost")
 if _,err:=goWebhookURL();err==nil{t.Fatal("accepted insecure webhook URL")}
 t.Setenv("GO_WEBHOOK_ORIGIN","https://search-searchbot0.vercel.app")
 if got,err:=goWebhookURL();err!=nil||got!="https://search-searchbot0.vercel.app/telegram/webhook"{t.Fatalf("bad webhook origin: %q %v",got,err)}
}
