package main

import (
 "archive/zip"
 "bytes"
 "context"
 "errors"
 "fmt"
 "io"
 "strings"
 "time"

 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

// A whole ZIP is uploaded only after all this anime's images have been staged.
// Staging keeps large galleries resumable across Vercel function invocations.
const stageAssetMaxBytes=12<<20

func completeAnimeAssets(anime bson.M) []exportAsset {
 assets:=[]exportAsset{}
 add:=func(label,path,raw string) {
  if strings.TrimSpace(raw)==""{return}
  assets=append(assets,exportAsset{Label:label,Path:path,URL:raw})
 }
 add("Desktop Banner","Desktop_Banner",configText(anime,"banner_url"))
 add("Mobile Banner","Mobile_Banner",configText(anime,"mobile_banner_url"))
 var gallery []any
 switch items:=anime["gallery"].(type){
 case bson.A:for _,x:=range items{gallery=append(gallery,x)}
 case []any:gallery=items
 }
 for i,x:=range gallery {
  item:=bson.M{}
  switch v:=x.(type) {
  case bson.M:item=v
  case map[string]any:item=bson.M(v)
  case string:item=bson.M{"url":v}
  }
  url:=configText(item,"url");if url==""{url=configText(item,"image_url")}
  if url==""{continue}
  label:=configText(item,"label");if label==""{label="Artwork"}
  add("Gallery: "+label,fmt.Sprintf("Gallery/Gallery_%02d_%s",i+1,safeExportName(label)),url)
 }
 return assets
}

// Include the anime name AND image role in each filename so images remain
// recognizable even after extraction outside their containing ZIP folder.
func archiveAssetPath(title string,asset exportAsset,ext string)string{
 folder:=safeExportName(title)
 if strings.HasPrefix(asset.Path,"Gallery/"){
  return folder+"/Gallery/"+folder+"_"+strings.TrimPrefix(asset.Path,"Gallery/")+ext
 }
 return folder+"/"+folder+"_"+asset.Path+ext
}
func stagedAssetKey(jobID any,animeID string,index int)string{
 return fmt.Sprintf("%v:%s:%03d",jobID,animeID,index)
}
func stageImageBytes(value any)[]byte{
 switch v:=value.(type){case primitive.Binary:return v.Data;case []byte:return v}
 return nil
}

func(s *apiServer)processFullAssetArchiveJob(ctx context.Context,db *mongo.Database,job bson.M)error{
 jobID:=job["_id"];active:=configText(job,"active_anime_id");last:=configText(job,"last_anime_id")
 filter:=bson.M{"is_hub":bson.M{"$ne":true}}
 if active!=""{filter["anime_id"]=active}else if last!=""{filter["anime_id"]=bson.M{"$gt":last}}
 var anime bson.M
 err:=db.Collection("web_anime_catalog").FindOne(ctx,filter,options.FindOne().SetSort(bson.D{{Key:"anime_id",Value:1}})).Decode(&anime)
 if errors.Is(err,mongo.ErrNoDocuments){return nil}
 if err!=nil{return err}
 id:=configText(anime,"anime_id");title:=configText(anime,"title");if title==""{title=id}
 assets:=completeAnimeAssets(anime);idx:=int(jobInt64(job["asset_offset"]))
 if active==""{idx=0}
 if idx<0||idx>len(assets){return errors.New("invalid export checkpoint")}
 col:=db.Collection("telegram_asset_export_chunks")
 if idx<len(assets){
  client:=newAssetHTTPClient();defer client.CloseIdleConnections()
  end:=idx+3
  for idx<len(assets)&&idx<end&&jobTimeRemaining(ctx,12*time.Second){
   asset:=assets[idx]
   downloadCtx,cancel:=context.WithTimeout(ctx,5*time.Second)
   data,extension,downloadErr:=downloadExportAsset(downloadCtx,client,asset.URL,true)
   cancel()
   reason:=""
   if downloadErr!=nil{reason=downloadErr.Error()}else if len(data)>stageAssetMaxBytes{reason="image exceeds staging size limit";data=nil}
   fields:=bson.M{"job_id":jobID,"anime_id":id,"index":idx,"label":asset.Label,"path":asset.Path,"extension":extension,"error":reason,"data":data}
   if _,err=col.UpdateOne(ctx,bson.M{"_id":stagedAssetKey(jobID,id,idx)},bson.M{"$setOnInsert":fields},options.Update().SetUpsert(true));err!=nil{return err}
   idx++
  }
  if _,err=db.Collection("telegram_asset_jobs").UpdateOne(ctx,bson.M{"_id":jobID},bson.M{"$set":bson.M{"active_anime_id":id,"asset_offset":idx}});err!=nil{return err}
  return errAssetMore
 }
 var archive bytes.Buffer
 zipWriter:=zip.NewWriter(&archive)
 folder:=safeExportName(title)
 manifest:=[]string{"Anime: "+title,"Images: Desktop Banner, Mobile Banner, and gallery",""}
 included,skipped:=0,0
 for i,asset:=range assets{
  var saved bson.M
  if err=col.FindOne(ctx,bson.M{"_id":stagedAssetKey(jobID,id,i)}).Decode(&saved);err!=nil{_ =zipWriter.Close();return fmt.Errorf("incomplete archive staging: %w",err)}
  if issue:=configText(saved,"error");issue!=""{manifest=append(manifest,"SKIPPED "+asset.Label+": "+issue);skipped++;continue}
  data:=stageImageBytes(saved["data"])
  if len(data)==0{manifest=append(manifest,"SKIPPED "+asset.Label+": no image bytes");skipped++;continue}
  if archive.Len()+len(data)+(128<<10)>=maxArchiveBytes{manifest=append(manifest,"SKIPPED "+asset.Label+": Telegram ZIP size limit");skipped++;continue}
  ext:=configText(saved,"extension");if ext==""{ext=".jpg"}
  filename:=archiveAssetPath(title,asset,ext)
  part,e:=zipWriter.CreateHeader(&zip.FileHeader{Name:filename,Method:zip.Store})
  if e!=nil{_ =zipWriter.Close();return e}
  if _,e=part.Write(data);e!=nil{_ =zipWriter.Close();return e}
  manifest=append(manifest,filename+" — "+asset.Label);included++
 }
 manifest=append(manifest,"",fmt.Sprintf("Images included: %d; images unavailable: %d",included,skipped))
 part,err:=zipWriter.Create("ASSET_MANIFEST.txt");if err!=nil{_ =zipWriter.Close();return err}
 if _,err=io.WriteString(part,strings.Join(manifest,"\n"));err!=nil{_ =zipWriter.Close();return err}
 if err=zipWriter.Close();err!=nil{return err}
 if err=s.sendArchive(ctx,jobInt64(job["chat_id"]),folder+"_Assets.zip",fmt.Sprintf("%s: %d images, %d unavailable",title,included,skipped),archive.Bytes());err!=nil{return err}
 _,err=db.Collection("telegram_asset_jobs").UpdateOne(ctx,bson.M{"_id":jobID},bson.M{"$set":bson.M{"last_anime_id":id,"active_anime_id":"","asset_offset":0},"$inc":bson.M{"processed":1,"part":1,"downloaded":included,"skipped":skipped}})
 if err!=nil{return err}
 cleanupCtx,cancel:=context.WithTimeout(context.WithoutCancel(ctx),3*time.Second);defer cancel()
 _,_=col.DeleteMany(cleanupCtx,bson.M{"job_id":jobID,"anime_id":id})
 return errAssetMore
}
