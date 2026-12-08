package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "fmt"
 "os"
 "testing"
 "time"
)

// This explicit deployment check publishes only a signed probe: it must not
// drain jobs, change MongoDB records, send messages, or register a webhook.
func TestNativeQueueProbe(t *testing.T){
 if os.Getenv("LEXI_RUN_QUEUE_PROBE")!="1"{t.Skip("native queue probe is opt-in")}
 s:=&apiServer{}
 ctx,cancel:=context.WithTimeout(context.Background(),12*time.Second);defer cancel()
 key:=fmt.Sprintf("probe:%s:%d",os.Getenv("VERCEL_DEPLOYMENT_ID"),time.Now().Unix())
 if err:=s.publishWake(ctx,key,"probe",15);err!=nil{t.Fatal(err)}
 t.Log("Native signed queue probe published; confirm queue_probe_processed in runtime logs before enabling production workers")
}

type queueRoundTripper func(*http.Request)(*http.Response,error)
func(f queueRoundTripper)RoundTrip(r *http.Request)(*http.Response,error){return f(r)}
func TestQueueRetryPublishesNewDeliveryId(t *testing.T){
 t.Setenv("CRON_SECRET","test-cron-secret")
 t.Setenv("VERCEL_OIDC_TOKEN","test-oidc-token")
 ids:=[]string{}
 server:=&apiServer{queueClient:&http.Client{Transport:queueRoundTripper(func(req *http.Request)(*http.Response,error){
  ids=append(ids,req.Header.Get("Vqs-Idempotency-Key"))
  var wake workerWake
  if err:=json.NewDecoder(req.Body).Decode(&wake);err!=nil{t.Fatal(err)}
  if wake.Key!="existing-export-job"||!validWake(wake,"test-cron-secret",time.Now()){t.Fatal("invalid signed wake")}
  return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader("{}")),Header:http.Header{}},nil
 })}}
 for i:=0;i<2;i++{
  if err:=server.publishWake(context.Background(),"existing-export-job","worker",0);err!=nil{t.Fatal(err)}
 }
 if len(ids)!=2||ids[0]==""||ids[0]==ids[1]{t.Fatalf("retry must create a fresh queue delivery: %v",ids)}
}
