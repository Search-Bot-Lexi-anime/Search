package main
import (
 "os"
 "strings"
 "testing"
)
func TestGoWebhookNeverCreatesIndexesPerUpdate(t *testing.T){
 data,err:=os.ReadFile("telegram_webhook.go");if err!=nil{t.Fatal(err)}
 source:=string(data)
 start:=strings.Index(source,"func claimTelegramUpdate")
 if start<0{t.Fatal("claim missing")}
 next:=strings.Index(source[start:],"func (s *apiServer) processTelegramUpdate")
 if next<0{t.Fatal("next function missing")}
 if strings.Contains(source[start:start+next],"CreateOne("){t.Fatal("per-update createIndexes adds latency")}
}
func TestLegacyBotOnlyRegistersOnStart(t *testing.T){
 data,err:=os.ReadFile("telegram_bot.go");if err!=nil{t.Fatal(err)}
 src:=string(data);if strings.Count(src,"db.Collection(\"users\").UpdateOne")!=1{t.Fatal("redundant user writes per private message")}
}
