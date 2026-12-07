package main

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "os"
 "strings"
 "time"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

// The separate Vercel queue transport launches this mode. A normal server or
// test process never executes it, and the production webhook is not modified.
func init() {
 if len(os.Args) != 2 || os.Args[1] != "queue-worker" { return }
 if err := queueWorkerMain(os.Stdin); err != nil {
  fmt.Fprintln(os.Stderr, "go_worker_batch_failed")
  os.Exit(1)
 }
 os.Exit(0)
}

func queueWorkerMain(input io.Reader) error {
 var envelope struct { Wake workerWake `json:"wake"`; MessageID string `json:"message_id"` }
 decoder := json.NewDecoder(io.LimitReader(input, 65537))
 if decoder.Decode(&envelope) != nil || !safeQueueName(envelope.MessageID) { return errors.New("invalid queue input") }
 if !queueEnabled() || !validWake(envelope.Wake, os.Getenv("CRON_SECRET"), time.Now()) { return errors.New("queue authentication failed") }
 if envelope.Wake.Kind == "probe" { fmt.Println("queue_probe_processed"); return nil }
 uri := strings.TrimSpace(os.Getenv("MONGODB_URI"))
 if uri == "" { return errors.New("MongoDB is not configured") }
 ctx, cancel := context.WithTimeout(context.Background(), 38*time.Second)
 defer cancel()
 client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetAppName("Lexi-Go-Queue").SetServerSelectionTimeout(5*time.Second).SetConnectTimeout(5*time.Second).SetMaxPoolSize(5))
 if err != nil { return errors.New("MongoDB connection failed") }
 defer func() { shutdown, stop := context.WithTimeout(context.Background(), time.Second); defer stop(); _ = client.Disconnect(shutdown) }()
 name := os.Getenv("DATABASE_NAME"); if name == "" { name = "Search" }
 server := &apiServer{client: client, dbName: name, botToken: os.Getenv("BOT_TOKEN"), owners: loadOwnerIDs()}
 work, stop := context.WithTimeout(ctx, 29*time.Second)
 result, err := server.processScheduledJobs(work)
 stop()
 if err != nil { return errors.New("job batch failed") }
 if result.More {
  if err := server.publishWake(ctx, "continue:"+envelope.MessageID, "worker", 2); err != nil { return errors.New("job continuation failed") }
 }
 fmt.Println("go_worker_batch_processed")
 return nil
}
