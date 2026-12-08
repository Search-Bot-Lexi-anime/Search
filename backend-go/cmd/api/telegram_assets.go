package main

import (
 "archive/zip"
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "image"
 "image/color"
 "image/draw"
 _ "image/gif"
 "image/jpeg"
 _ "image/png"
 "io"
 "mime/multipart"
 "net"
 "net/http"
 "net/url"
 "regexp"
 "strconv"
 "strings"
 "time"
 "unicode"
 _ "golang.org/x/image/bmp"
 _ "golang.org/x/image/tiff"
 _ "golang.org/x/image/webp"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

var errAssetMore=errors.New("asset job has more work")
const maxAssetBytes=16<<20
const maxArchiveBytes=48<<20

type exportAsset struct{Label,URL,Path string}
func originalAssetURL(raw string)(string,error){
 u,err:=url.Parse(strings.TrimSpace(raw));if err!=nil{return "",errors.New("invalid asset URL")}
 if u.Hostname()=="wsrv.nl"||u.Hostname()=="www.wsrv.nl"{raw=u.Query().Get("url");u,err=url.Parse(raw);if err!=nil{return "",errors.New("invalid source URL")}}
 if (u.Scheme!="https"&&u.Scheme!="http")||u.Hostname()==""||u.User!=nil||(u.Port()!=""&&u.Port()!="443"&&u.Port()!="80"){return "",errors.New("unsupported asset URL")}
 if ip:=net.ParseIP(u.Hostname());ip!=nil&&!publicAssetIP(ip){return "",errors.New("private asset addresses are forbidden")}
 if strings.EqualFold(u.Hostname(),"localhost")||strings.HasSuffix(strings.ToLower(u.Hostname()),".localhost"){return "",errors.New("local asset addresses are forbidden")}
 if u.Hostname()=="image.tmdb.org"{u.Path=regexp.MustCompile(`(/t/p/)(?:w[0-9]+|h[0-9]+|original)/`).ReplaceAllString(u.Path,"${1}original/")}
 u.Fragment="";return u.String(),nil
}
func publicAssetIP(ip net.IP)bool{
 if ip==nil||!ip.IsGlobalUnicast()||ip.IsPrivate()||ip.IsLoopback()||ip.IsLinkLocalUnicast()||ip.IsLinkLocalMulticast()||ip.IsUnspecified(){return false}
 for _,raw:=range []string{"100.64.0.0/10","192.0.0.0/24","192.0.2.0/24","198.18.0.0/15","198.51.100.0/24","203.0.113.0/24","240.0.0.0/4","2001:db8::/32"}{_,block,_:=net.ParseCIDR(raw);if block.Contains(ip){return false}}
 return true
}
func newAssetHTTPClient()*http.Client{
 tr:=http.DefaultTransport.(*http.Transport).Clone();tr.Proxy=nil
 tr.DialContext=func(ctx context.Context,network,address string)(net.Conn,error){
  host,port,err:=net.SplitHostPort(address);if err!=nil{return nil,err};ips,err:=net.DefaultResolver.LookupIPAddr(ctx,host);if err!=nil{return nil,errors.New("asset DNS lookup failed")}
  if len(ips)==0{return nil,errors.New("asset host has no addresses")};for _,ip:=range ips{if !publicAssetIP(ip.IP){return nil,errors.New("asset host resolves to a private address")}}
  dialer:=net.Dialer{Timeout:4*time.Second};for _,ip:=range ips{conn,err:=dialer.DialContext(ctx,network,net.JoinHostPort(ip.IP.String(),port));if err==nil{return conn,nil}}
  return nil,errors.New("asset connection failed")
 }
 return &http.Client{Transport:tr,Timeout:6*time.Second,CheckRedirect:func(r *http.Request,via []*http.Request)error{if len(via)>=4{return errors.New("too many asset redirects")};_,err:=originalAssetURL(r.URL.String());return err}}
}
func downloadExportAsset(ctx context.Context,client *http.Client,raw string,convertJPEG bool)([]byte,string,error){
 source,err:=originalAssetURL(raw);if err!=nil{return nil,"",err}
 req,err:=http.NewRequestWithContext(ctx,http.MethodGet,source,nil);if err!=nil{return nil,"",errors.New("asset request is invalid")};req.Header.Set("User-Agent","LexiAnimeAssetExporter/1.0");req.Header.Set("Accept","image/*")
 response,err:=client.Do(req);if err!=nil{return nil,"",errors.New("asset request failed")};defer response.Body.Close()
 if response.StatusCode!=200||!strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")),"image/"){return nil,"",errors.New("asset source did not return an image")}
 data,err:=io.ReadAll(io.LimitReader(response.Body,maxAssetBytes+1));if err!=nil||len(data)>maxAssetBytes{return nil,"",errors.New("asset exceeds the bounded download limit")}
 cfg,format,err:=image.DecodeConfig(bytes.NewReader(data));if err!=nil{return nil,"",errors.New("unsupported or invalid image")}
 if cfg.Width<=0||cfg.Height<=0||int64(cfg.Width)*int64(cfg.Height)>24_000_000{return nil,"",errors.New("image exceeds the safe pixel limit")}
 extension:=map[string]string{"jpeg":".jpg","png":".png","gif":".gif","webp":".webp","bmp":".bmp","tiff":".tiff"}[format]
 if !convertJPEG{return data,extension,nil}
 decoded,_,err:=image.Decode(bytes.NewReader(data));if err!=nil{return nil,"",errors.New("image decode failed")}
 canvas:=image.NewRGBA(decoded.Bounds());draw.Draw(canvas,canvas.Bounds(),&image.Uniform{C:color.White},image.Point{},draw.Src);draw.Draw(canvas,canvas.Bounds(),decoded,decoded.Bounds().Min,draw.Over)
 var encoded bytes.Buffer;if err:=jpeg.Encode(&encoded,canvas,&jpeg.Options{Quality:95});err!=nil{return nil,"",err};if encoded.Len()>maxAssetBytes{return nil,"",errors.New("JPEG exceeds archive image limit")};return encoded.Bytes(),".jpg",nil
}
func safeExportName(value string)string{
 var b strings.Builder;for _,r:=range value{if unicode.IsLetter(r)||unicode.IsDigit(r)||r=='.'||r=='-'{b.WriteRune(r)}else{b.WriteByte('_')}}
 value=strings.Trim(b.String(),"._");value=shortRunes(value,100);if value==""{return "Anime"};return value
}
func catalogueAssets(anime bson.M)[]exportAsset{
 assets:=[]exportAsset{};seen:=map[string]bool{};visual:=0
 add:=func(label,raw string){if raw==""{return};source,err:=originalAssetURL(raw);if err!=nil||seen[source]{return};seen[source]=true;path:="";switch label{case "Poster":path="Poster.jpg";case "Banner":path="Banner.jpg";default:visual++;path=fmt.Sprintf("Visuals/Visual_%02d.jpg",visual)};assets=append(assets,exportAsset{label,source,path})}
 add("Poster",configText(anime,"poster_url"));add("Banner",configText(anime,"banner_url"));add("Logo",configText(anime,"logo_url"))
 data,_:=json.Marshal(anime["gallery"]);var gallery []json.RawMessage;_=json.Unmarshal(data,&gallery)
 for _,raw:=range gallery{var item struct{URL string `json:"url"`;Label string `json:"label"`};if json.Unmarshal(raw,&item)==nil{if item.Label==""{item.Label="Visual"};add(item.Label,item.URL)}else{var link string;if json.Unmarshal(raw,&link)==nil{add("Visual",link)}}}
 return assets
}
func(s *apiServer)sendArchive(ctx context.Context,chatID int64,filename,caption string,data []byte)(err error){
 if len(data)>maxArchiveBytes{return errors.New("archive is too large")};defer func(){err=redactTelegramError(err,s.botToken)}()
 var body bytes.Buffer;writer:=multipart.NewWriter(&body);_=writer.WriteField("chat_id",strconv.FormatInt(chatID,10));_=writer.WriteField("caption",shortRunes(caption,900));part,err:=writer.CreateFormFile("document",filename);if err!=nil{return err};if _,err=part.Write(data);err!=nil{return err};if err=writer.Close();err!=nil{return err}
 req,err:=http.NewRequestWithContext(ctx,http.MethodPost,"https://api.telegram.org/bot"+s.botToken+"/sendDocument",&body);if err!=nil{return err};req.Header.Set("Content-Type",writer.FormDataContentType());client:=s.telegramClient;if client==nil{client=&http.Client{Timeout:32*time.Second}}
 response,err:=client.Do(req);if err!=nil{return err};defer response.Body.Close();var result struct{OK bool `json:"ok"`};if json.NewDecoder(io.LimitReader(response.Body,1<<20)).Decode(&result)!=nil||!result.OK||response.StatusCode!=200{return errors.New("Telegram archive upload failed")};return nil
}
var errAssetWakeDeferred=errors.New("asset export persisted but the worker wake could not be confirmed")
// Persisted work survives a queue outage. Retry the wake with a fresh queue
// delivery ID without creating another anime export or discarding checkpoints.
func(s *apiServer)wakeAssetExport(ctx context.Context,key string)error{
 wakeCtx,cancel:=context.WithTimeout(context.WithoutCancel(ctx),6*time.Second);defer cancel()
 if err:=s.wakeJobs(wakeCtx,key);err!=nil{return errAssetWakeDeferred}
 return nil
}
func(s *apiServer)enqueueAssetJob(ctx context.Context,db *mongo.Database,m tgMessage,kind string,panelIDs ...int64)error{
 if kind!="exportposters"&&kind!="exportassets"{return errors.New("unknown asset operation")}
 jobs:=db.Collection("telegram_asset_jobs")
 // A webhook may have persisted a job before the queue was enabled. Reuse it
 // instead of creating a second 141-anime export when the owner retries.
 pending:=bson.M{"kind":kind,"owner_id":m.From.ID,"status":bson.M{"$in":bson.A{"queued","processing"}}}
 var previous bson.M
 lookupErr:=jobs.FindOne(ctx,pending,options.FindOne().SetSort(bson.D{{Key:"created_at",Value:1}})).Decode(&previous)
 if lookupErr==nil {
  if len(panelIDs)>0&&panelIDs[0]>0 {
   updated,err:=jobs.UpdateOne(ctx,bson.M{"_id":previous["_id"],"status":bson.M{"$in":bson.A{"queued","processing"}}},bson.M{"$set":bson.M{"panel_message_id":panelIDs[0],"panel_chat_id":m.Chat.ID}})
   if err!=nil{return err}
   if updated.MatchedCount==1{return s.wakeAssetExport(ctx,fmt.Sprint(previous["_id"]))}
   // The previous export finished between the lookup and update.
  }else{return s.wakeAssetExport(ctx,fmt.Sprint(previous["_id"]))}
 }
 if !errors.Is(lookupErr,mongo.ErrNoDocuments){return lookupErr}
 id:=deterministicJobID(kind,m.Chat.ID,m.MessageID)
 fields:=bson.M{"kind":kind,"owner_id":m.From.ID,"chat_id":m.Chat.ID,"status":"queued","created_at":time.Now().UTC(),"part":0,"processed":0,"skipped":0}
 if len(panelIDs)>0&&panelIDs[0]>0{fields["panel_message_id"]=panelIDs[0];fields["panel_chat_id"]=m.Chat.ID}
 if err:=insertDurableJob(ctx,db.Collection("telegram_asset_jobs"),id,fields);err!=nil{return err};return s.wakeAssetExport(ctx,id)
}
func(s *apiServer)processAssetJob(ctx context.Context,db *mongo.Database,job bson.M)error{
 if configText(job,"kind")=="exportassets"{return s.processFullAssetArchiveJob(ctx,db,job)}
 kind:=configText(job,"kind");last:=configText(job,"last_anime_id");active:=configText(job,"active_anime_id");filter:=bson.M{"is_hub":bson.M{"$ne":true}}
 if active!=""{filter["anime_id"]=active}else if last!=""{filter["anime_id"]=bson.M{"$gt":last}}
 var anime bson.M;err:=db.Collection("web_anime_catalog").FindOne(ctx,filter,options.FindOne().SetSort(bson.D{{Key:"anime_id",Value:1}})).Decode(&anime)
 if errors.Is(err,mongo.ErrNoDocuments){return nil};if err!=nil{return err};id:=configText(anime,"anime_id")
 if kind!="exportposters"&&kind!="exportassets"{return errors.New("unknown asset job")}
 assets:=catalogueAssets(anime);if kind=="exportposters"{assets=[]exportAsset{{Label:"Poster",URL:configText(anime,"poster_url")}}}
 index:=int(jobInt64(job["asset_offset"]));if active==""{index=0};if index>len(assets){index=len(assets)}
 var archive bytes.Buffer;bundle:=zip.NewWriter(&archive);manifest:=[]string{};downloaded,skipped:=0,0;partNumber:=jobInt64(job["part"])+1
 seen:=map[string]bool{};if values,ok:=job["seen_hashes"].(bson.A);ok{for _,v:=range values{if h,ok:=v.(string);ok{seen[h]=true}}};newHashes:=[]string{}
 client:=newAssetHTTPClient();defer client.CloseIdleConnections()
 start:=index
 for index<len(assets)&&index-start<3&&jobTimeRemaining(ctx,19*time.Second){
  asset:=assets[index];downloadCtx,cancel:=context.WithTimeout(ctx,5*time.Second);data,ext,downloadErr:=downloadExportAsset(downloadCtx,client,asset.URL,kind=="exportassets");cancel()
  if downloadErr!=nil{manifest=append(manifest,"SKIPPED\t"+asset.Label+"\t"+downloadErr.Error());skipped++;index++;continue}
  hash:=sha256.Sum256(data);digest:=hex.EncodeToString(hash[:]);if kind=="exportposters"&&seen[digest]{index++;skipped++;continue}
  if archive.Len()+len(data)+(64<<10)>maxArchiveBytes{if downloaded==0{return errors.New("image does not fit a bounded ZIP part")};break}
  path:=asset.Path;if kind=="exportposters"{path=safeExportName(configText(anime,"title"))+"_Poster"+ext}
  writer,err:=bundle.CreateHeader(&zip.FileHeader{Name:path,Method:zip.Store});if err!=nil{return err};if _,err=writer.Write(data);err!=nil{return err}
  manifest=append(manifest,path+"\t"+asset.Label+"\t"+asset.URL);newHashes=append(newHashes,digest);downloaded++;index++
 }
 if index==start&&index<len(assets){_=bundle.Close();return errAssetMore}
 writer,err:=bundle.Create("ASSET_MANIFEST.txt");if err!=nil{return err};_,_=io.WriteString(writer,strings.Join(manifest,"\n"));if err=bundle.Close();err!=nil{return err}
 if downloaded>0{
  filename:=fmt.Sprintf("Anime_Catalogue_Posters_Part_%02d.zip",partNumber)
  if kind=="exportassets"{filename=safeExportName(configText(anime,"title"))+fmt.Sprintf("_Part_%02d.zip",jobInt64(job["anime_part"])+1)}
  if err:=s.sendArchive(ctx,jobInt64(job["chat_id"]),filename,fmt.Sprintf("%s: %d images, %d skipped",configText(anime,"title"),downloaded,skipped),archive.Bytes());err!=nil{return err}
 }
 fields:=bson.M{"part":partNumber,"active_anime_id":id,"asset_offset":index,"anime_part":jobInt64(job["anime_part"])+1}
 if index>=len(assets){fields["last_anime_id"]=id;fields["active_anime_id"]="";fields["asset_offset"]=0;fields["anime_part"]=0}
 update:=bson.M{"$set":fields,"$inc":bson.M{"downloaded":downloaded,"skipped":skipped}}
 if index>=len(assets){update["$inc"].(bson.M)["processed"]=1}
 if kind=="exportposters"&&len(newHashes)>0{update["$addToSet"]=bson.M{"seen_hashes":bson.M{"$each":newHashes}}}
 saveCtx,cancel:=context.WithTimeout(context.WithoutCancel(ctx),3*time.Second);defer cancel();_,err=db.Collection("telegram_asset_jobs").UpdateOne(saveCtx,bson.M{"_id":job["_id"]},update);if err!=nil{return err}
 return errAssetMore
}

func legacyAssetSummary(kind string,job bson.M)string{
 if kind=="exportposters"{
  return fmt.Sprintf("Poster export finished. %d ZIP parts sent; %d posters processed; %d skipped.",
   jobInt64(job["part"]),jobInt64(job["processed"]),jobInt64(job["skipped"]))
 }
 return fmt.Sprintf("Finished — Asset export finished. Sent %d anime ZIP files; %d images unavailable.",
  jobInt64(job["processed"]),jobInt64(job["skipped"]))
}
