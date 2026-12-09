package main

import (
 "context"
 "crypto/subtle"
 "errors"
 "net/url"
 "os"
 "strings"
 "time"

 "github.com/gin-gonic/gin"
)

var telegramGoUpdateTypes=[]string{"message","edited_message","channel_post","callback_query","chat_join_request","chat_member"}

func goWebhookCutoverEnabled()bool{
 return os.Getenv("GO_WEBHOOK_CUTOVER")=="1"&&os.Getenv("VERCEL_ENV")=="production"
}

func goWebhookURL()(string,error){
 raw:=strings.TrimSpace(os.Getenv("GO_WEBHOOK_ORIGIN"))
 if raw==""{raw="https://search-searchbot0.vercel.app"}
 u,err:=url.Parse(raw)
 if err!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.RawQuery!=""||u.Fragment!=""||u.Path!=""&&u.Path!="/"{return "",errors.New("GO_WEBHOOK_ORIGIN must be an HTTPS origin")}
 return u.Scheme+"://"+u.Host+"/telegram/webhook",nil
}

func goTelegramWebAppURL()(string,error){
 raw:=strings.TrimSpace(os.Getenv("WEB_APP_URL"))
 if raw==""{return "",errors.New("WEB_APP_URL is not configured")}
 u,err:=url.Parse(raw)
 if err!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.RawQuery!=""||u.Fragment!=""{return "",errors.New("WEB_APP_URL must be an HTTPS URL")}
 if strings.TrimRight(u.Path,"/")==""{u.Path="/app"}
 return u.String(),nil
}

// Exactly one hosting environment can own webhook changes. A preview and a
// development process must never claim production Telegram traffic.
func (s *apiServer)syncProductionTelegram(ctx context.Context)error{
 if !goWebhookCutoverEnabled(){return errors.New("Go webhook cutover is disabled outside production")}
 if s.botToken==""||s.webhookSecret==""{return errors.New("Telegram credentials are not configured")}
 origin,err:=goWebhookURL();if err!=nil{return err}
 app,err:=goTelegramWebAppURL();if err!=nil{return err}
 var webhook struct{Result struct{URL string `json:"url"`;AllowedUpdates []string `json:"allowed_updates"`} `json:"result"`}
 if err=s.telegram(ctx,"getWebhookInfo",map[string]any{},&webhook);err!=nil{return errors.New("Telegram webhook status check failed")}
 updatesMatch:=len(webhook.Result.AllowedUpdates)==len(telegramGoUpdateTypes)
 if updatesMatch{for i,value:=range telegramGoUpdateTypes{if webhook.Result.AllowedUpdates[i]!=value{updatesMatch=false;break}}}
 if webhook.Result.URL!=origin||!updatesMatch{
  payload:=map[string]any{"url":origin,"secret_token":s.webhookSecret,"allowed_updates":telegramGoUpdateTypes,"drop_pending_updates":false}
  if err=s.telegram(ctx,"setWebhook",payload,nil);err!=nil{return errors.New("Telegram setWebhook failed")}
  webhook=struct{Result struct{URL string `json:"url"`;AllowedUpdates []string `json:"allowed_updates"`} `json:"result"`}{}
  if err=s.telegram(ctx,"getWebhookInfo",map[string]any{},&webhook);err!=nil||webhook.Result.URL!=origin{return errors.New("Telegram webhook registration could not be verified")}
  verified:=len(webhook.Result.AllowedUpdates)==len(telegramGoUpdateTypes)
  if verified{for i,value:=range telegramGoUpdateTypes{if webhook.Result.AllowedUpdates[i]!=value{verified=false;break}}}
  if !verified{return errors.New("Telegram webhook update types could not be verified")}
 }
 var menu struct{Result struct{Type string `json:"type"`;Text string `json:"text"`;WebApp struct{URL string `json:"url"`} `json:"web_app"`} `json:"result"`}
 if err=s.telegram(ctx,"getChatMenuButton",map[string]any{},&menu);err!=nil{return errors.New("Telegram menu check failed")}
 if menu.Result.Type!="web_app"||menu.Result.Text!="Index"||menu.Result.WebApp.URL!=app{
  if err=s.telegram(ctx,"setChatMenuButton",map[string]any{"menu_button":map[string]any{"type":"web_app","text":"Index","web_app":map[string]string{"url":app}}},nil);err!=nil{return errors.New("Telegram menu setup failed")}
 }
 if err:=s.syncLegacyCommandMenus(ctx);err!=nil{return err}
 return nil
}

func (s *apiServer)activateTelegramWebhook(c *gin.Context){
 secret:=strings.TrimSpace(os.Getenv("CRON_SECRET"))
 provided:=strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"),"Bearer "))
 if secret==""||subtle.ConstantTimeCompare([]byte(secret),[]byte(provided))!=1{c.JSON(403,gin.H{"error":"Unauthorized"});return}
 if !goWebhookCutoverEnabled(){c.JSON(409,gin.H{"error":"Production Go webhook cutover is not enabled"});return}
 ctx,stop:=context.WithTimeout(c.Request.Context(),22*time.Second);defer stop()
 if err:=s.syncProductionTelegram(ctx);err!=nil{c.JSON(503,gin.H{"error":err.Error()});return}
 c.Header("Cache-Control","no-store")
 c.JSON(200,gin.H{"ok":true,"webhook":"verified","menu":"verified"})
}
