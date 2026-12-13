package main

// One cache snapshot per warm Vercel function process, matching the 20-second
// Python 9242119 catalogue TTL. Avoid a full MongoDB scan, regex/alias rebuild
// and custom-button lookup on every Telegram message.
import (
 "context"
 "errors"
 "strings"
 "time"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

type botSearchAlias struct{ Text string; Words []string }
type botSearchRecord struct{ ID string; Key string; Link string; Aliases []botSearchAlias }
type botSearchIndex struct{
 LoadedAt time.Time
 Records []botSearchRecord
 Exact map[string]int
 Buttons bson.M
}
const legacyBotSearchCacheTTL=20*time.Second

func appendBotAlias(row *botSearchRecord,seen map[string]bool,raw string){
 value:=cleanBotQuery(raw)
 if value==""||seen[value]{return}
 seen[value]=true
 row.Aliases=append(row.Aliases,botSearchAlias{Text:value,Words:searchWords(value)})
}
func webAliasStrings(doc bson.M)[]string{
 result:=[]string{}
 for _,key:=range []string{"title_english","title_romaji","title_japanese","title_hindi","anilist_query"}{
  if v,ok:=doc[key].(string);ok&&strings.TrimSpace(v)!=""{result=append(result,v)}
 }
 for _,key:=range []string{"alt_titles","search_aliases"}{
  switch v:=doc[key].(type){
  case []string:result=append(result,v...)
  case []any:for _,x:=range v{if s,ok:=x.(string);ok{result=append(result,s)}}
  case bson.A:for _,x:=range v{if s,ok:=x.(string);ok{result=append(result,s)}}
  }
 }
 return result
}
func (s *apiServer) loadBotSearchIndex(ctx context.Context,db *mongo.Database)(*botSearchIndex,error){
 s.botIndexMu.Lock();defer s.botIndexMu.Unlock()
 if s.botIndex!=nil&&time.Since(s.botIndex.LoadedAt)<legacyBotSearchCacheTTL{return s.botIndex,nil}
 cur,err:=db.Collection("anime").Find(ctx,bson.M{},options.Find().SetProjection(bson.M{"_id":0,"id":1,"key":1,"link":1}).SetBatchSize(350))
 if err!=nil{return nil,err};defer cur.Close(ctx)
 type rawAnime struct{ID string `bson:"id"`;Key string `bson:"key"`;Link string `bson:"link"`}
 entries:=[]botSearchRecord{}
 for cur.Next(ctx){var a rawAnime;if err:=cur.Decode(&a);err!=nil{return nil,err};if a.ID!=""{entries=append(entries,botSearchRecord{ID:a.ID,Key:a.Key,Link:a.Link})}}
 if err:=cur.Err();err!=nil{return nil,err}
 // Python's lookup only matched a web title against an existing Telegram alias.
 // This is a single light read instead of a $lookup for every saved anime.
 webAliases:=map[string][][]string{}
 web,webErr:=db.Collection("web_anime_catalog").Find(ctx,bson.M{},options.Find().SetProjection(
  bson.M{"_id":0,"title":1,"alt_titles":1,"search_aliases":1,"title_english":1,"title_romaji":1,"title_japanese":1,"title_hindi":1,"anilist_query":1}).SetBatchSize(300))
 if webErr==nil{
  for web.Next(ctx){var item bson.M;if web.Decode(&item)!=nil{continue};title,_:=item["title"].(string);name:=cleanBotQuery(title)
   if name!=""{webAliases[name]=append(webAliases[name],webAliasStrings(item))}
  }
  if err:=web.Err();err!=nil{web.Close(ctx);return nil,err};web.Close(ctx)
 }else if !errors.Is(webErr,mongo.ErrNoDocuments){ // The web alias source is optional for bot search.
  // Keep the original saved Telegram names usable if web catalogue is unavailable.
 }
 index:=&botSearchIndex{LoadedAt:time.Now(),Records:entries,Exact:make(map[string]int,len(entries)*2)}
 for i:=range index.Records{
  row:=&index.Records[i];seen:=map[string]bool{}
  for _,raw:=range strings.Split(row.Key,","){
   appendBotAlias(row,seen,raw)
   for _,additional:=range webAliases[cleanBotQuery(raw)]{
    for _,alias:=range additional{appendBotAlias(row,seen,alias)}
   }
  }
  for _,candidate:=range row.Aliases{if _,found:=index.Exact[candidate.Text];!found{index.Exact[candidate.Text]=i}}
 }
 cfg,cfgErr:=loadBotConfig(ctx,db,"result_buttons");if cfgErr!=nil{return nil,cfgErr}
 index.Buttons=cfg
 s.botIndex=index
 return index,nil
}
func matchCachedAnime(query string,index *botSearchIndex)(botSearchRecord,bool){
 if index==nil{return botSearchRecord{},false}
 q:=cleanBotQuery(query);if q==""{return botSearchRecord{},false}
 if i,ok:=index.Exact[q];ok{return index.Records[i],true}
 qWords:=searchWords(q);best:=-1;bestScore,bestCoverage:=-1.0,0.0
 for i,row:=range index.Records{
  for _,alias:=range row.Aliases{
   if len(qWords)==0||len(alias.Words)==0{continue}
   matched:=0
   for _,qw:=range qWords{
    for _,cw:=range alias.Words{
     if qw==cw||(len([]rune(qw))>=4&&len([]rune(cw))>=4&&editRatio(qw,cw)>=88){matched++;break}
    }
   }
   coverage:=float64(matched)/float64(len(qWords))
   if len(qWords)==1&&(len([]rune(qWords[0]))<4||coverage<1){continue}
   if len(qWords)>1&&coverage<0.67{continue}
   score:=maxScore(wRatio(q,alias.Text),editRatio(q,alias.Text),tokenSortRatio(q,alias.Text))
   if len(qWords)==1&&score<90||len(qWords)>1&&score<82{continue}
   if coverage>bestCoverage||(coverage==bestCoverage&&score>bestScore){best,bestScore,bestCoverage=i,score,coverage}
  }
 }
 if best<0{return botSearchRecord{},false}
 return index.Records[best],true
}
func resultMarkupFromCache(cfg bson.M,link,savedNames string)any{
 rows:=[][]tgKeyboardButton{}
 fixed:=configText(cfg,"fixed_button_text")
 if fixed==""{fixed="· ᴡᴀᴛᴄʜ ɴᴏᴡ ·"}
 if validButtonURL(link){
  // Saved aliases are comma-separated in anime.key. Show the first saved
  // name above the original fixed button, with exactly the same anime link.
  firstName:=legacyLabelText(strings.TrimSpace(strings.SplitN(savedNames,",",2)[0]))
  if firstName!=""{rows=append(rows,[]tgKeyboardButton{{Text:firstName,URL:link}})}
  if fixed=legacyLabelText(fixed);fixed!=""{rows=append(rows,[]tgKeyboardButton{{Text:fixed,URL:link}})}
 }
 if cfg["custom_enabled"]==true{
  text:=legacyLabelText(configText(cfg,"custom_button_text"));url:=configText(cfg,"custom_button_url")
  if text!=""&&validButtonURL(url){rows=append(rows,[]tgKeyboardButton{{Text:text,URL:url}})}
 }
 if len(rows)==0{return nil}
 return tgReplyMarkup{InlineKeyboard:rows}
}
func(s *apiServer)invalidateBotSearchIndex(){s.botIndexMu.Lock();s.botIndex=nil;s.botIndexMu.Unlock()}
