package main

import (
 "bytes"
 "context"
 "crypto/hmac"
 "crypto/rand"
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net/http"
 "net/url"
 "os"
 "regexp"
 "strings"
 "time"
 "github.com/gin-gonic/gin"
)

const workerQueueTopic="lexi-go-jobs"
const workerCloudEvent="com.vercel.queue.v2beta"
type queueTokenContextKey struct{}
type workerWake struct{ Version int `json:"version"`; Kind string `json:"kind"`; Key string `json:"key"`; Issued int64 `json:"issued"`; Signature string `json:"signature"` }
type queueDelivery struct{ Topic string; Consumer string; ID string; Receipt string; Payload []byte }

func queueSignature(w workerWake,secret string)string{h:=hmac.New(sha256.New,[]byte(secret));fmt.Fprintf(h,"%d\n%s\n%s\n%d",w.Version,w.Kind,w.Key,w.Issued);return hex.EncodeToString(h.Sum(nil))}
func validWake(w workerWake,secret string,now time.Time)bool{
 if secret==""||w.Version!=1||(w.Kind!="worker"&&w.Kind!="probe")||w.Key==""||len(w.Key)>256||strings.ContainsAny(w.Key,"\r\n")||w.Issued>now.Unix()+60||now.Unix()-w.Issued>7*86400{return false}
 expected,err:=hex.DecodeString(queueSignature(w,secret));if err!=nil{return false};provided,err:=hex.DecodeString(w.Signature);return err==nil&&hmac.Equal(expected,provided)
}
func queueEnabled()bool{return os.Getenv("GO_QUEUE_ENABLED")=="1"}
func queueToken(ctx context.Context)string{if value,ok:=ctx.Value(queueTokenContextKey{}).(string);ok&&value!=""{return value};return os.Getenv("VERCEL_OIDC_TOKEN")}
func queueBaseURL()string{return "https://iad1.vercel-queue.com"}
func(s *apiServer)queueRequest(ctx context.Context,method,path string,body []byte,headers map[string]string)([]byte,int,error){
 token:=queueToken(ctx);if token==""{return nil,0,errors.New("Vercel queue identity is unavailable")}
 req,err:=http.NewRequestWithContext(ctx,method,queueBaseURL()+path,bytes.NewReader(body));if err!=nil{return nil,0,errors.New("queue request is invalid")}
 req.Header.Set("Authorization","Bearer "+token);req.Header.Set("Content-Type","application/json")
 if deployment:=os.Getenv("VERCEL_DEPLOYMENT_ID");deployment!=""{req.Header.Set("Vqs-Deployment-Id",deployment)}
 for k,v:=range headers{req.Header.Set(k,v)}
 client:=s.queueClient;if client==nil{client=&http.Client{Timeout:8*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}}
 resp,err:=client.Do(req);if err!=nil{return nil,0,errors.New("Vercel queue transport failed")};defer resp.Body.Close()
 data,err:=io.ReadAll(io.LimitReader(resp.Body,(1<<20)+1));if err!=nil||len(data)>1<<20{return nil,resp.StatusCode,errors.New("Vercel queue response is invalid")}
 if resp.StatusCode<200||resp.StatusCode>=300{return data,resp.StatusCode,fmt.Errorf("Vercel queue returned HTTP %d",resp.StatusCode)}
 return data,resp.StatusCode,nil
}
func(s *apiServer)publishWake(ctx context.Context,key,kind string,delay int)error{
 secret:=os.Getenv("CRON_SECRET");if secret==""{return errors.New("CRON_SECRET is required for signed queue messages")}
 w:=workerWake{Version:1,Kind:kind,Key:key,Issued:time.Now().Unix()};w.Signature=queueSignature(w,secret)
 body,err:=json.Marshal(w);if err!=nil{return err}
 // Fresh delivery IDs allow /exportassets to re-wake a persisted job even
 // after a previous queue delivery exhausted its retries. The signed job key
 // stays stable; the Vercel queue idempotency key must NOT stay stable.
 nonce:=make([]byte,16);if _,err:=rand.Read(nonce);err!=nil{return errors.New("queue nonce unavailable")}
 headers:=map[string]string{"Vqs-Idempotency-Key":hex.EncodeToString(nonce),"Vqs-Retention-Seconds":"604800"};if delay>0{headers["Vqs-Delay-Seconds"]=fmt.Sprint(delay)}
 _,_,err=s.queueRequest(ctx,http.MethodPost,"/api/v3/topic/"+workerQueueTopic,body,headers);return err
}
func(s *apiServer)wakeJobs(ctx context.Context,key string)error{
 if inProcessWorkersEnabled(){return nil}
 if !queueEnabled(){return errors.New("durable queue processing is not enabled; the job is retained safely")}
 return s.publishWake(ctx,key,"worker",0)
}
func safeQueueName(v string)bool{return len(v)>0&&len(v)<=256&&regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`).MatchString(v)}
func queuePath(d queueDelivery)string{return "/api/v3/topic/"+url.PathEscape(d.Topic)+"/consumer/"+url.PathEscape(d.Consumer)}

// Queue callbacks and normal requests share the same standalone Go function.
// Publicly forged CloudEvents cannot process jobs: the payload must carry a
// valid server-side MAC, and structured deliveries are leased through Queue API.
func(s *apiServer)queueMiddleware()gin.HandlerFunc{return func(c *gin.Context){
 token:=c.GetHeader("X-Vercel-Oidc-Token");if os.Getenv("VERCEL")!=""&&token!=""{c.Request=c.Request.WithContext(context.WithValue(c.Request.Context(),queueTokenContextKey{},token))}
 if c.Request.Method!=http.MethodPost {c.Next();return}
 binary:=c.GetHeader("Ce-Type")==workerCloudEvent
 structured:=strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")),"application/cloudevents+json")
 if !binary&&!structured{c.Next();return};c.Abort()
 if !queueEnabled(){c.JSON(503,gin.H{"error":"Queue processing is not enabled"});return}
 ctx,cancel:=context.WithTimeout(c.Request.Context(),48*time.Second);defer cancel()
 raw,err:=io.ReadAll(http.MaxBytesReader(c.Writer,c.Request.Body,64<<10));if err!=nil{c.JSON(400,gin.H{"error":"Invalid queue event"});return}
 d:=queueDelivery{}
 if binary{
  if c.GetHeader("Ce-Vqsregion")!="iad1"{c.JSON(400,gin.H{"error":"Unexpected queue region"});return}
  d=queueDelivery{Topic:c.GetHeader("Ce-Vqstopicname"),Consumer:c.GetHeader("Ce-Vqsconsumergroup"),ID:c.GetHeader("Ce-Id"),Receipt:c.GetHeader("Ce-Vqsreceipthandle"),Payload:raw}
 }else{
  var event struct{Type string `json:"type"`;Region string `json:"vqsRegion"`;Data struct{Queue string `json:"queueName"`;Consumer string `json:"consumerGroup"`;ID string `json:"messageId"`} `json:"data"`}
  if json.Unmarshal(raw,&event)!=nil||event.Type!=workerCloudEvent||event.Region!="iad1"{c.JSON(400,gin.H{"error":"Invalid queue event"});return}
  d=queueDelivery{Topic:event.Data.Queue,Consumer:event.Data.Consumer,ID:event.Data.ID}
 }
 if d.Topic!=workerQueueTopic||!safeQueueName(d.Consumer)||!safeQueueName(d.ID){c.JSON(400,gin.H{"error":"Unexpected queue source"});return}
 if !binary{
  data,status,err:=s.queueRequest(ctx,http.MethodPost,queuePath(d)+"/id/"+url.PathEscape(d.ID),nil,map[string]string{"Accept":"application/x-ndjson","Vqs-Visibility-Timeout-Seconds":"90"})
  if status==204||status==404||status==410{c.Status(204);return};if err!=nil{c.JSON(503,gin.H{"error":"Queue lease unavailable"});return}
  var message struct{MessageID string `json:"messageId"`;Receipt string `json:"receiptHandle"`;Body string `json:"body"`}
  if json.Unmarshal(bytes.TrimSpace(data),&message)!=nil||message.MessageID!=d.ID||message.Receipt==""{c.JSON(502,gin.H{"error":"Queue delivery is invalid"});return}
  d.Receipt=message.Receipt;d.Payload,err=base64.StdEncoding.DecodeString(message.Body);if err!=nil{c.JSON(400,gin.H{"error":"Queue payload is invalid"});return}
 }
 var wake workerWake;if json.Unmarshal(d.Payload,&wake)!=nil||!validWake(wake,os.Getenv("CRON_SECRET"),time.Now()){c.JSON(403,gin.H{"error":"Queue signature rejected"});return}
 if wake.Kind=="probe"{log.Printf("queue_probe_processed id=%s",d.ID)}else{
  workCtx,stop:=context.WithTimeout(ctx,36*time.Second);result,err:=s.processScheduledJobs(workCtx);stop()
  if err!=nil{c.JSON(503,gin.H{"error":"Durable batch will be retried"});return}
  if result.More{if err:=s.publishWake(ctx,"continue:"+d.ID,"worker",2);err!=nil{c.JSON(503,gin.H{"error":"Continuation could not be queued"});return}}
 }
 if d.Receipt!=""{if _,_,err:=s.queueRequest(ctx,http.MethodDelete,queuePath(d)+"/"+url.PathEscape(d.ID),nil,map[string]string{"Vqs-Receipt-Handle":d.Receipt});err!=nil{c.JSON(503,gin.H{"error":"Queue acknowledgement failed"});return}}
 c.JSON(200,gin.H{"ok":true,"queue":wake.Kind})
}}
