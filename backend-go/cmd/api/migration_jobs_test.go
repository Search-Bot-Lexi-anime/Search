package main

import (
 "bytes"
 "context"
 "encoding/base64"
 "encoding/json"
 "errors"
 "image"
 "image/color"
 "image/png"
 "io"
 "net"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
 "github.com/gin-gonic/gin"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func TestSignedQueueWakeRejectsTampering(t *testing.T){
 now:=time.Now();w:=workerWake{Version:1,Kind:"probe",Key:"probe:test",Issued:now.Unix()};w.Signature=queueSignature(w,"TEST_ONLY")
 if !validWake(w,"TEST_ONLY",now){t.Fatal("signed wake rejected")};if validWake(w,"OTHER",now){t.Fatal("wrong key accepted")}
 w.Kind="worker";if validWake(w,"TEST_ONLY",now){t.Fatal("tampered purpose accepted")};w.Kind="probe"
 if validWake(w,"TEST_ONLY",now.Add(8*24*time.Hour)){t.Fatal("expired wake accepted")}
}
func TestQueueProbeAcknowledgesWithoutDatabase(t *testing.T){
 t.Setenv("GO_QUEUE_ENABLED","1");t.Setenv("CRON_SECRET","TEST_ONLY");t.Setenv("VERCEL_OIDC_TOKEN","TEST_OIDC")
 wake:=workerWake{Version:1,Kind:"probe",Key:"safe-probe",Issued:time.Now().Unix()};wake.Signature=queueSignature(wake,"TEST_ONLY");raw,_:=json.Marshal(wake)
 acknowledgements:=0;s:=&apiServer{queueClient:&http.Client{Transport:safetyRoundTripper(func(r *http.Request)(*http.Response,error){if r.Method!="DELETE"||r.Header.Get("Vqs-Receipt-Handle")!="receipt"||r.Header.Get("Authorization")!="Bearer TEST_OIDC"{t.Fatal("invalid acknowledgement")};acknowledgements++;return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(`{}`)),Header:make(http.Header)},nil})}}
 r:=gin.New();r.Use(s.queueMiddleware());r.POST("/internal/queue",func(c *gin.Context){t.Fatal("queue fell through")})
 request:=httptest.NewRequest("POST","/internal/queue",bytes.NewReader(raw));for k,v:=range map[string]string{"Ce-Type":workerCloudEvent,"Ce-Vqsregion":"iad1","Ce-Vqstopicname":workerQueueTopic,"Ce-Vqsconsumergroup":"consumer","Ce-Id":"message-1","Ce-Vqsreceipthandle":"receipt"}{request.Header.Set(k,v)}
 response:=httptest.NewRecorder();r.ServeHTTP(response,request);if response.Code!=200||acknowledgements!=1{t.Fatal(response.Code,response.Body.String(),acknowledgements)}
 request=httptest.NewRequest("POST","/internal/queue",strings.NewReader(`{"version":1,"kind":"worker","key":"forged","signature":"bad"}`));for k,v:=range map[string]string{"Ce-Type":workerCloudEvent,"Ce-Vqsregion":"iad1","Ce-Vqstopicname":workerQueueTopic,"Ce-Vqsconsumergroup":"consumer","Ce-Id":"message-2"}{request.Header.Set(k,v)};response=httptest.NewRecorder();r.ServeHTTP(response,request);if response.Code!=403||acknowledgements!=1{t.Fatal("forged request reached queue")}
}
func TestQueueStructuredEventReceivesThenAcknowledges(t *testing.T){
 t.Setenv("GO_QUEUE_ENABLED","1");t.Setenv("CRON_SECRET","TEST_ONLY");t.Setenv("VERCEL_OIDC_TOKEN","TEST_OIDC")
 wake:=workerWake{Version:1,Kind:"probe",Key:"structured",Issued:time.Now().Unix()};wake.Signature=queueSignature(wake,"TEST_ONLY");raw,_:=json.Marshal(wake)
 calls:=[]string{};s:=&apiServer{queueClient:&http.Client{Transport:safetyRoundTripper(func(r *http.Request)(*http.Response,error){calls=append(calls,r.Method);body:=`{}`;if r.Method=="POST"{b,_:=json.Marshal(map[string]any{"messageId":"message-1","receiptHandle":"receipt","body":base64.StdEncoding.EncodeToString(raw)});body=string(b)};return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(body)),Header:make(http.Header)},nil})}}
 r:=gin.New();r.Use(s.queueMiddleware());request:=httptest.NewRequest("POST","/internal/queue",strings.NewReader(`{"type":"com.vercel.queue.v2beta","vqsRegion":"iad1","data":{"queueName":"lexi-go-jobs","consumerGroup":"consumer","messageId":"message-1"}}`));request.Header.Set("Content-Type","application/cloudevents+json");response:=httptest.NewRecorder();r.ServeHTTP(response,request)
 if response.Code!=200||strings.Join(calls,",")!="POST,DELETE"{t.Fatal(response.Code,calls,response.Body.String())}
}
func TestQueuePublishKeepsCredentialsOutOfErrors(t *testing.T){
 t.Setenv("CRON_SECRET","TEST_ONLY");t.Setenv("VERCEL_OIDC_TOKEN","TEST_SECRET_OIDC")
 s:=&apiServer{queueClient:&http.Client{Transport:safetyRoundTripper(func(r *http.Request)(*http.Response,error){if len(r.Header.Get("Vqs-Idempotency-Key"))!=32{t.Fatal("idempotency key absent")};return nil,errors.New("TEST_SECRET_OIDC")})}}
 err:=s.publishWake(context.Background(),"job:1","probe",0);if err==nil||strings.Contains(err.Error(),"TEST_SECRET_OIDC"){t.Fatal("transport leaked credentials")}
}
func TestBroadcastDoesNotSkipTransientRecipient(t *testing.T){
 mt:=mtest.New(t,mtest.NewOptions().ClientType(mtest.Mock));mt.Run("retry_same_recipient",func(mt *mtest.T){
  mt.AddMockResponses(mtest.CreateCursorResponse(0,mt.DB.Name()+".users",mtest.FirstBatch,bson.D{{Key:"_id",Value:"user:1"},{Key:"active",Value:true}},bson.D{{Key:"_id",Value:"user:2"},{Key:"UID",Value:999},{Key:"PR",Value:"|"}},bson.D{{Key:"_id",Value:"user:3"}}),mtest.CreateSuccessResponse(bson.E{Key:"n",Value:1},bson.E{Key:"nModified",Value:1}))
  recipients:=[]int64{};s:=&apiServer{botToken:"TEST_ONLY",telegramClient:&http.Client{Transport:safetyRoundTripper(func(r *http.Request)(*http.Response,error){var p struct{ID int64 `json:"chat_id"`};_=json.NewDecoder(r.Body).Decode(&p);recipients=append(recipients,p.ID);body:=`{"ok":true,"result":{"message_id":1}}`;status:=200;if p.ID==2{body=`{"ok":false,"description":"Too Many Requests: retry after 10"}`;status=429};return &http.Response{StatusCode:status,Body:io.NopCloser(strings.NewReader(body)),Header:make(http.Header)},nil})}}
  err:=s.processBroadcastJob(context.Background(),mt.DB,broadcastJob{ID:"job:1",SourceChatID:9,SourceMessageID:9,LegacyReady:true});if err==nil{mt.Fatal("transient error discarded")};if len(recipients)!=2||recipients[1]!=2{mt.Fatal(recipients)}
  updates:=0;for _,event:=range mt.GetAllStartedEvents(){if event.CommandName=="find"{filter:=event.Command.Lookup("filter").Document();if filter.Lookup("active").Document().Lookup("$ne").Boolean(){mt.Fatal("must include missing active but exclude false",filter)}};if event.CommandName=="update"{updates++;if !strings.Contains(event.Command.String(),"user:1")||strings.Contains(event.Command.String(),"user:2"){mt.Fatal("checkpoint advanced before delivery")}}};if updates!=1{mt.Fatal("unexpected checkpoints",updates)}
 })
}
func TestPermanentBroadcastErrors(t *testing.T){if !broadcastRecipientPermanent(errors.New("Forbidden: bot was blocked by the user")){t.Fatal("blocked recipient retried forever")};for _,v:=range []string{"Too Many Requests: retry after 5","context deadline exceeded","Bad Gateway"}{if broadcastRecipientPermanent(errors.New(v)){t.Fatal("transient error treated as permanent")}}}
func TestSharePickerRejectsStaleAndCrossChat(t *testing.T){
 now:=time.Now();session:=botSession{Stage:"share_select",ChatID:4,UpdatedAt:now,RequestIDs:[]int32{8,9}};m:=tgMessage{From:&tgUser{ID:4},Chat:tgChat{ID:4,Type:"private"},ChatShared:&tgChatShared{RequestID:8,ChatID:-100}}
 if !shareSelectionAllowed(session,m,now){t.Fatal("valid selection rejected")};if shareSelectionAllowed(session,m,now.Add(16*time.Minute)){t.Fatal("stale selection accepted")};m.Chat.ID=5;if shareSelectionAllowed(session,m,now){t.Fatal("cross-chat selection accepted")}
}
func TestExportURLsAndPublicAddresses(t *testing.T){
 for _,raw:=range []string{"http://127.0.0.1/a","http://169.254.169.254/latest/meta-data","https://user:secret@example.com/a","file:///etc/passwd","http://localhost/a","http://10.0.0.1/a","https://example.com:8080/a"}{if _,err:=originalAssetURL(raw);err==nil{t.Fatalf("accepted unsafe URL %q",raw)}}
 for _,raw:=range []string{"127.0.0.1","10.0.0.1","100.64.0.1","169.254.1.1","::1","fc00::1"}{if publicAssetIP(net.ParseIP(raw)){t.Fatal("private address accepted",raw)}}
 got,err:=originalAssetURL("https://wsrv.nl/?url=https%3A%2F%2Fimage.tmdb.org%2Ft%2Fp%2Fw500%2Fsample.jpg&w=100");if err!=nil||got!="https://image.tmdb.org/t/p/original/sample.jpg"{t.Fatal(got,err)}
 if strings.ContainsAny(safeExportName("../../my/title\\bad"),"/\\"){t.Fatal("archive traversal")}
}
func TestExportJPEGIsActuallyJPEG(t *testing.T){
 img:=image.NewRGBA(image.Rect(0,0,2,2));img.Set(0,0,color.RGBA{R:255,A:255});var pngData bytes.Buffer;_=png.Encode(&pngData,img)
 client:=&http.Client{Transport:safetyRoundTripper(func(r *http.Request)(*http.Response,error){return &http.Response{StatusCode:200,Header:http.Header{"Content-Type":[]string{"image/png"}},Body:io.NopCloser(bytes.NewReader(pngData.Bytes()))},nil})}
 raw,ext,err:=downloadExportAsset(context.Background(),client,"https://example.com/photo",true);if err!=nil||ext!=".jpg"||len(raw)<2||raw[0]!=0xff||raw[1]!=0xd8{t.Fatal("not JPEG",ext,err)}
 raw,ext,err=downloadExportAsset(context.Background(),client,"https://example.com/photo",false);if err!=nil||ext!=".png"||!bytes.Equal(raw,pngData.Bytes()){t.Fatal("original poster altered",ext,err)}
}
