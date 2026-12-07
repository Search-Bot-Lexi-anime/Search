package main

import (
 "context"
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
