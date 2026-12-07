package main

import (
 "context"
 "encoding/json"
 "fmt"
 "io"
 "math"
 "net/http"
 "net/url"
 "os"
 "sort"
 "strconv"
 "strings"
 "time"
 "github.com/gin-gonic/gin"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
)

type visualHTTPClient struct{client *http.Client}
func newVisualHTTPClient()*visualHTTPClient{return &visualHTTPClient{client:&http.Client{Timeout:14*time.Second}}}
func(v *visualHTTPClient)get(ctx context.Context,endpoint string,headers map[string]string,out any)error{
 req,err:=http.NewRequestWithContext(ctx,http.MethodGet,endpoint,nil);if err!=nil{return fmt.Errorf("invalid provider request")}
 req.Header.Set("User-Agent","LexiAnimeCatalog/1.0");req.Header.Set("Accept","application/json");for k,value:=range headers{req.Header.Set(k,value)}
 resp,err:=v.client.Do(req);if err!=nil{return fmt.Errorf("provider request failed")};defer resp.Body.Close()
 if resp.StatusCode<200||resp.StatusCode>=300{return fmt.Errorf("provider returned HTTP %d",resp.StatusCode)};return json.NewDecoder(io.LimitReader(resp.Body,4<<20)).Decode(out)
}
func visualNormalize(s string)string{
 s=strings.ToLower(strings.TrimSpace(s));var b strings.Builder;space:=false
 for _,r:=range s{if (r>='a'&&r<='z')||(r>='0'&&r<='9'){b.WriteRune(r);space=false}else if r>127{b.WriteRune(r);space=false}else if !space&&b.Len()>0{b.WriteByte(' ');space=true}};return strings.TrimSpace(b.String())
}
func visualSimilarity(a,b string)int{
 a,b=visualNormalize(a),visualNormalize(b);if a==""||b==""{return 0};ar,br:=[]rune(a),[]rune(b);prev:=make([]int,len(br)+1);for j:=range prev{prev[j]=j}
 for i,x:=range ar{cur:=make([]int,len(br)+1);cur[0]=i+1;for j,y:=range br{cost:=0;if x!=y{cost=1};cur[j+1]=minInt(cur[j]+1,prev[j+1]+1,prev[j]+cost)};prev=cur}
 n:=len(ar);if len(br)>n{n=len(br)};return int(math.Round(float64(n-prev[len(br)])/float64(n)*100))
}
func minInt(values ...int)int{m:=values[0];for _,v:=range values[1:]{if v<m{m=v}};return m}
func visualAliases(anime bson.M)[]string{
 values:=[]string{};for _,key:=range []string{"title","anilist_query","title_english","title_romaji","title_japanese"}{if s,ok:=anime[key].(string);ok&&strings.TrimSpace(s)!=""{values=append(values,strings.TrimSpace(s))}}
 if rows,ok:=anime["alt_titles"].(bson.A);ok{for _,v:=range rows{if s,ok:=v.(string);ok&&strings.TrimSpace(s)!=""{values=append(values,strings.TrimSpace(s))}}}
 if rows,ok:=anime["alt_titles"].([]any);ok{for _,v:=range rows{if s,ok:=v.(string);ok&&strings.TrimSpace(s)!=""{values=append(values,strings.TrimSpace(s))}}};return values
}
func bestVisualMatch(aliases []string,candidate,original string)int{best:=0;for _,alias:=range aliases{if n:=visualSimilarity(alias,candidate);n>best{best=n};if n:=visualSimilarity(alias,original);n>best{best=n}};return best}
type tmdbSearchResult struct{ID int64 `json:"id"`;Name string `json:"name"`;Title string `json:"title"`;OriginalName string `json:"original_name"`;OriginalTitle string `json:"original_title"`;Language string `json:"original_language"`;Countries []string `json:"origin_country"`;Genres []int `json:"genre_ids"`;Popularity float64 `json:"popularity"`;Poster string `json:"poster_path"`;Backdrop string `json:"backdrop_path"`}
type tmdbImage struct{Path string `json:"file_path"`;Width int `json:"width"`;Ratio float64 `json:"aspect_ratio"`;Votes float64 `json:"vote_average"`}
type tmdbImages struct{Posters []tmdbImage `json:"posters"`;Backdrops []tmdbImage `json:"backdrops"`;Logos []tmdbImage `json:"logos"`}
type kitsuVisualResponse struct{Data []struct{Attributes struct{CanonicalTitle string `json:"canonicalTitle"`;Titles map[string]string `json:"titles"`;PosterImage map[string]string `json:"posterImage"`;CoverImage map[string]string `json:"coverImage"`} `json:"attributes"`} `json:"data"`}
type jikanVisualResponse struct{Data []struct{MALID int `json:"mal_id"`;Title string `json:"title"`;English string `json:"title_english"`;Japanese string `json:"title_japanese"`;Titles []struct{Title string `json:"title"`} `json:"titles"`} `json:"data"`}
type jikanPicturesResponse struct{Data []struct{Webp map[string]string `json:"webp"`;JPG map[string]string `json:"jpg"`} `json:"data"`}
type visualFallback struct{Gallery []bson.M;Poster string;Banner string;Mobile string;Source string}
func visualPortraitURL(source string)string{if !strings.HasPrefix(source,"https://"){return ""};q:=url.Values{"url":{source},"w":{"1200"},"h":{"1600"},"fit":{"cover"},"output":{"webp"},"q":{"92"}};return "https://wsrv.nl/?"+q.Encode()}
func pickVisualURL(m map[string]string,keys ...string)string{for _,k:=range keys{if v:=strings.TrimSpace(m[k]);strings.HasPrefix(v,"https://"){return v}};return ""}
func discoverFallbackVisuals(ctx context.Context,client *visualHTTPClient,aliases []string,title string)visualFallback{
 out:=visualFallback{Gallery:[]bson.M{}};seen:=map[string]bool{}
 add:=func(raw,label,source string){raw=strings.TrimSpace(raw);if !strings.HasPrefix(raw,"https://")||seen[raw]{return};seen[raw]=true;out.Gallery=append(out.Gallery,bson.M{"url":raw,"label":label,"source":source});if out.Source==""{out.Source=source}else if !strings.Contains(out.Source,source){out.Source+="+"+source}}
 kitsuURL:="https://kitsu.io/api/edge/anime?"+url.Values{"filter[text]":{title},"page[limit]":{"5"}}.Encode();var kitsu kitsuVisualResponse
 if client.get(ctx,kitsuURL,map[string]string{"Accept":"application/vnd.api+json"},&kitsu)==nil{
  bestScore:=0;best:=-1;for i,item:=range kitsu.Data{names:=[]string{item.Attributes.CanonicalTitle};for _,v:=range item.Attributes.Titles{names=append(names,v)};score:=bestVisualMatch(aliases,strings.Join(names," "),"");for _,name:=range names{if n:=bestVisualMatch(aliases,name,"");n>score{score=n}};if score>bestScore{bestScore,best=score,i}}
  if best>=0&&bestScore>=88{a:=kitsu.Data[best].Attributes;out.Poster=pickVisualURL(a.PosterImage,"original","large","medium");out.Banner=pickVisualURL(a.CoverImage,"original","large","small");add(out.Poster,"Official Poster","kitsu");add(out.Banner,"Wide Anime Visual","kitsu");if out.Poster!=""{out.Mobile=visualPortraitURL(out.Poster)}}
 }
 if len(out.Gallery)<10||out.Mobile==""{
  q:=url.Values{"q":{title},"limit":{"5"}};var search jikanVisualResponse
  if client.get(ctx,"https://api.jikan.moe/v4/anime?"+q.Encode(),nil,&search)==nil{
   bestScore:=0;malID:=0;for _,item:=range search.Data{names:=[]string{item.Title,item.English,item.Japanese};for _,v:=range item.Titles{names=append(names,v.Title)};score:=0;for _,name:=range names{if n:=bestVisualMatch(aliases,name,"");n>score{score=n}};if score>bestScore{bestScore,malID=score,item.MALID}}
   if malID>0&&bestScore>=88{var pictures jikanPicturesResponse;if client.get(ctx,fmt.Sprintf("https://api.jikan.moe/v4/anime/%d/pictures",malID),nil,&pictures)==nil{for _,picture:=range pictures.Data{image:=pickVisualURL(picture.Webp,"large_image_url","image_url");if image==""{image=pickVisualURL(picture.JPG,"large_image_url","image_url")};add(image,"Anime Key Visual","jikan");if out.Poster==""&&image!=""{out.Poster=image}else if out.Mobile==""&&image!=""&&image!=out.Poster{out.Mobile=visualPortraitURL(image)}}}}
  }
 }
 if out.Mobile==""&&out.Poster!=""{out.Mobile=visualPortraitURL(out.Poster)};if len(out.Gallery)>40{out.Gallery=out.Gallery[:40]};return out
}
func tmdbURL(path string,width int)string{
 if path==""{return ""};q:=url.Values{"url":{"https://image.tmdb.org/t/p/original/"+strings.TrimLeft(path,"/")},"w":{strconv.Itoa(width)},"fit":{"inside"},"output":{"webp"},"q":{"92"}};return "https://wsrv.nl/?"+q.Encode()
}
func chooseTMDBImage(items []tmdbImage,ratio float64)*tmdbImage{
 valid:=[]tmdbImage{};for _,x:=range items{if x.Path!=""&&x.Width>0{valid=append(valid,x)}};if len(valid)==0{return nil}
 sort.SliceStable(valid,func(i,j int)bool{a,b:=valid[i],valid[j];as,bs:=float64(a.Width)-math.Abs(a.Ratio-ratio)*300,float64(b.Width)-math.Abs(b.Ratio-ratio)*300;if as==bs{return a.Votes>b.Votes};return as>bs});return &valid[0]
}
type visualRefreshError struct{Code int;Message string}
func(e *visualRefreshError)Error()string{return e.Message}
func(s *apiServer)refreshCatalogVisuals(c *gin.Context){
 if !s.isOwner(c){c.JSON(403,gin.H{"error":"Owner authentication required"});return};db,ok:=s.requireDatabase(c);if !ok{return};ctx,cancel:=context.WithTimeout(c.Request.Context(),35*time.Second);defer cancel()
 result,err:=s.refreshAnimeVisuals(ctx,db,c.Param("anime_id"));if err!=nil{code:=503;if e,ok:=err.(*visualRefreshError);ok{code=e.Code};c.JSON(code,gin.H{"error":err.Error()});return};c.JSON(200,result)
}
func(s *apiServer)refreshAnimeVisuals(ctx context.Context,db *mongo.Database,id string)(gin.H,error){
 var anime bson.M;if err:=db.Collection("web_anime_catalog").FindOne(ctx,bson.M{"anime_id":id,"is_hub":bson.M{"$ne":true}}).Decode(&anime);err!=nil{if err==mongo.ErrNoDocuments{return nil,&visualRefreshError{404,"Anime not found"}};return nil,&visualRefreshError{503,"Catalogue lookup failed"}}
 apiKey:=strings.TrimSpace(os.Getenv("TMDB_API"));if apiKey==""{return nil,&visualRefreshError{503,"TMDB_API is not configured"}};aliases:=visualAliases(anime);if len(aliases)==0{return nil,&visualRefreshError{422,"Anime has no searchable title"}}
 httpClient:=newVisualHTTPClient();headers:=map[string]string{};auth:=url.Values{};if strings.HasPrefix(apiKey,"eyJ"){headers["Authorization"]="Bearer "+apiKey}else{auth.Set("api_key",apiKey)}
 type match struct{result tmdbSearchResult;kind string;score int;anime bool;japanese bool};matches:=[]match{}
 pinnedID,_:=strconv.ParseInt(fmt.Sprint(anime["tmdb_id"]),10,64);pinnedKind:=strings.ToLower(fmt.Sprint(anime["tmdb_media_type"]))
 if pinnedID>0&&(pinnedKind=="tv"||pinnedKind=="movie"){matches=append(matches,match{result:tmdbSearchResult{ID:pinnedID},kind:pinnedKind,score:100,anime:true,japanese:true})}else{
  for _,alias:=range aliases[:minInt(len(aliases),6)]{for _,kind:=range []string{"tv","movie"}{
   q:=url.Values{};for k,vs:=range auth{for _,v:=range vs{q.Add(k,v)}};q.Set("query",alias);q.Set("include_adult","false");var payload struct{Results []tmdbSearchResult `json:"results"`}
   if httpClient.get(ctx,"https://api.themoviedb.org/3/search/"+kind+"?"+q.Encode(),headers,&payload)!=nil{continue}
   for _,item:=range payload.Results{candidate:=item.Name;if candidate==""{candidate=item.Title};original:=item.OriginalName;if original==""{original=item.OriginalTitle};score:=bestVisualMatch(aliases,candidate,original);genre:=false;for _,g:=range item.Genres{if g==16{genre=true}};jp:=item.Language=="ja"||item.Language=="zh";for _,country:=range item.Countries{if country=="JP"||country=="CN"{jp=true}};if score>=88&&genre&&jp{matches=append(matches,match{item,kind,score,genre,jp})}}
  }}
  sort.SliceStable(matches,func(i,j int)bool{if matches[i].score==matches[j].score{return matches[i].result.Popularity>matches[j].result.Popularity};return matches[i].score>matches[j].score})
 }
 var selected *match;if len(matches)>0{selected=&matches[0]}
 if selected==nil{
  fallback:=discoverFallbackVisuals(ctx,httpClient,aliases,aliases[0]);if len(fallback.Gallery)==0{return nil,&visualRefreshError{422,"No confidently verified anime artwork was found; existing artwork was left unchanged"}}
  update:=bson.M{"visuals_updated_at":time.Now().UTC(),"visual_source":fallback.Source,"gallery":fallback.Gallery}
  if fallback.Poster!=""{update["poster_url"]=fallback.Poster};if fallback.Banner!=""{update["banner_url"]=fallback.Banner};if fallback.Mobile!=""{update["mobile_banner_url"]=fallback.Mobile}
  if _,err:=db.Collection("web_anime_catalog").UpdateOne(ctx,bson.M{"anime_id":id},bson.M{"$set":update});err!=nil{return nil,&visualRefreshError{503,"Could not save refreshed visuals"}}
  return gin.H{"ok":true,"anime_id":id,"poster_url":fallback.Poster,"banner_url":fallback.Banner,"mobile_banner_url":fallback.Mobile,"logo_url":"","visual_count":len(fallback.Gallery),"gallery":fallback.Gallery,"source":fallback.Source},nil
 }
 q:=url.Values{};for k,vs:=range auth{for _,v:=range vs{q.Add(k,v)}};q.Set("include_image_language","en,null");var images tmdbImages
 if httpClient.get(ctx,fmt.Sprintf("https://api.themoviedb.org/3/%s/%d/images?%s",selected.kind,selected.result.ID,q.Encode()),headers,&images)!=nil{return nil,&visualRefreshError{502,"TMDB image lookup failed"}}
 poster:=chooseTMDBImage(images.Posters,2.0/3.0);backdrop:=chooseTMDBImage(images.Backdrops,16.0/9.0);logo:=chooseTMDBImage(images.Logos,0);posterURL,backdropURL,logoURL:="","",""
 if poster!=nil{posterURL=tmdbURL(poster.Path,2000)};if backdrop!=nil{backdropURL=tmdbURL(backdrop.Path,3840)};if logo!=nil{logoURL=tmdbURL(logo.Path,2000)}
 visuals:=[]bson.M{};seen:=map[string]bool{};add:=func(raw,label string){if raw==""||!strings.HasPrefix(raw,"https://")||seen[raw]{return};seen[raw]=true;visuals=append(visuals,bson.M{"url":raw,"label":label,"source":"tmdb"})}
 add(posterURL,"Official Poster");add(backdropURL,"Official Backdrop");for _,item:=range images.Backdrops{add(tmdbURL(item.Path,3840),"Cinematic Backdrop")};for _,item:=range images.Posters{add(tmdbURL(item.Path,2000),"Official Poster")};add(logoURL,"Title Logo")
 mobile:="";for _,item:=range images.Posters{if item.Path!=""&&item.Width>=500&&item.Ratio>=0.62&&item.Ratio<=0.90&&(poster==nil||item.Path!=poster.Path){mobile=tmdbURL(item.Path,1200);break}}
 source:="tmdb";if len(visuals)<10||mobile==""{
  fallback:=discoverFallbackVisuals(ctx,httpClient,aliases,aliases[0]);for _,item:=range fallback.Gallery{raw:=fmt.Sprint(item["url"]);if raw==""||seen[raw]{continue};seen[raw]=true;visuals=append(visuals,item)}
  if posterURL==""{posterURL=fallback.Poster};if backdropURL==""{backdropURL=fallback.Banner};if mobile==""{mobile=fallback.Mobile};if fallback.Source!=""{source+="+"+fallback.Source}
 }
 if len(visuals)>40{visuals=visuals[:40]};update:=bson.M{"visuals_updated_at":time.Now().UTC(),"tmdb_id":selected.result.ID,"tmdb_media_type":selected.kind,"visual_source":source,"gallery":visuals}
 if posterURL!=""{update["poster_url"]=posterURL};if backdropURL!=""{update["banner_url"]=backdropURL};if logoURL!=""{update["logo_url"]=logoURL};if mobile!=""{update["mobile_banner_url"]=mobile}
 if _,err:=db.Collection("web_anime_catalog").UpdateOne(ctx,bson.M{"anime_id":id},bson.M{"$set":update});err!=nil{return nil,&visualRefreshError{503,"Could not save refreshed visuals"}}
 return gin.H{"ok":true,"anime_id":id,"poster_url":posterURL,"banner_url":backdropURL,"mobile_banner_url":mobile,"logo_url":logoURL,"visual_count":len(visuals),"gallery":visuals,"source":source,"tmdb_id":selected.result.ID},nil
}
