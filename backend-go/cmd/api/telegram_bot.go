package main

import (
 "context"
 "errors"
 "fmt"
 "os"
 "regexp"
 "sort"
 "strconv"
 "strings"
 "time"
 "unicode"
 "golang.org/x/text/unicode/norm"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

type tgUser struct{ID int64 `json:"id"`;IsBot bool `json:"is_bot"`;FirstName string `json:"first_name"`;LastName string `json:"last_name"`;Username string `json:"username"`}
type tgChat struct{ID int64 `json:"id"`;Type string `json:"type"`}
type tgMessage struct{
 MessageID int64 `json:"message_id"`
 PinnedMessage *tgMessage `json:"pinned_message,omitempty"`
 From *tgUser `json:"from"`
 Chat tgChat `json:"chat"`
 Text string `json:"text"`
 Caption string `json:"caption"`
 Photo []tgMedia `json:"photo,omitempty"`
 Animation *tgMedia `json:"animation,omitempty"`
 ChatShared *tgChatShared `json:"chat_shared,omitempty"`
 CaptionEntities []tgEntity `json:"caption_entities,omitempty"`
 ReplyToMessage *tgMessage `json:"reply_to_message"`
 ReplyMarkup tgReplyMarkup `json:"reply_markup"`
 ForwardFromChat *tgChat `json:"forward_from_chat"`
 ForwardFromMessageID int64 `json:"forward_from_message_id"`
 ForwardOrigin struct{Type string `json:"type"`;Chat struct{ID int64 `json:"id"`} `json:"chat"`;MessageID int64 `json:"message_id"`} `json:"forward_origin"`
 Entities []tgEntity `json:"entities"`
}
type tgCallback struct{ID string `json:"id"`;From tgUser `json:"from"`;Message *tgMessage `json:"message"`;Data string `json:"data"`}
type tgSentMessage struct{MessageID int64 `json:"message_id"`}
type tgWebAppInfo struct{URL string `json:"url" bson:"url"`}
type tgKeyboardButton struct{Text string `json:"text" bson:"text"`;URL string `json:"url,omitempty" bson:"url,omitempty"`;WebApp *tgWebAppInfo `json:"web_app,omitempty" bson:"webapp,omitempty"`;CallbackData string `json:"callback_data,omitempty" bson:"callbackdata,omitempty"`}
type tgReplyMarkup struct{InlineKeyboard [][]tgKeyboardButton `json:"inline_keyboard" bson:"inlinekeyboard"`}
type botSession struct{
 Button int `bson:"button,omitempty" json:"button,omitempty"`
 Page int `bson:"page,omitempty" json:"page,omitempty"`
 RequestIDs []int32 `bson:"request_ids,omitempty" json:"request_ids,omitempty"`
 Stage string `bson:"stage" json:"stage"`
 Names []string `bson:"names,omitempty" json:"names,omitempty"`
 AnimeID string `bson:"anime_id,omitempty" json:"anime_id,omitempty"`
 ChatID int64 `bson:"chat_id" json:"chat_id"`
 MessageID int64 `bson:"message_id,omitempty" json:"message_id,omitempty"`
 PromptID int64 `bson:"prompt_id,omitempty" json:"prompt_id,omitempty"`
 UpdatedAt time.Time `bson:"updated_at" json:"updated_at"`
}
func(s *apiServer)sendText(ctx context.Context,chatID int64,text string,markup any)error{
 payload:=map[string]any{"chat_id":chatID,"text":text,"parse_mode":"HTML","disable_web_page_preview":true};if markup!=nil{payload["reply_markup"]=markup};return s.telegram(ctx,"sendMessage",payload,nil)
}
func(s *apiServer)editText(ctx context.Context,chatID,messageID int64,text string,markup any)error{
 payload:=map[string]any{"chat_id":chatID,"message_id":messageID,"text":text,"parse_mode":"HTML","disable_web_page_preview":true};if markup!=nil{payload["reply_markup"]=markup}
 err:=s.telegram(ctx,"editMessageText",payload,nil);if err!=nil&&strings.Contains(strings.ToLower(err.Error()),"message is not modified"){return nil};return err
}
func(s *apiServer)answerCallback(ctx context.Context,id,text string,alert bool)error{
 err:=s.telegram(ctx,"answerCallbackQuery",map[string]any{"callback_query_id":id,"text":text,"show_alert":alert},nil)
 if err!=nil&&(strings.Contains(strings.ToLower(err.Error()),"query is too old")||strings.Contains(strings.ToLower(err.Error()),"query id is invalid")){return nil};return err
}
func(s *apiServer)botOwner(id int64)bool{_,ok:=s.owners[strconv.FormatInt(id,10)];return ok}
func(s *apiServer)saveSession(ctx context.Context,db *mongo.Database,userID int64,session botSession)error{
 session.UpdatedAt=time.Now().UTC();_,err:=db.Collection("owner_sessions").UpdateOne(ctx,bson.M{"_id":fmt.Sprintf("go:%d",userID)},bson.M{"$set":bson.M{"data":session,"expires_at":session.UpdatedAt.Add(24*time.Hour),"updated_at":session.UpdatedAt}},options.Update().SetUpsert(true));return err
}
func(s *apiServer)getSession(ctx context.Context,db *mongo.Database,userID int64)(botSession,bool){
 var doc struct{Data botSession `bson:"data"`;Expires time.Time `bson:"expires_at"`};err:=db.Collection("owner_sessions").FindOne(ctx,bson.M{"_id":fmt.Sprintf("go:%d",userID)}).Decode(&doc)
 if err!=nil||(!doc.Expires.IsZero()&&doc.Expires.Before(time.Now())){return botSession{},false};return doc.Data,true
}
func(s *apiServer)clearSession(ctx context.Context,db *mongo.Database,userID int64){_,_=db.Collection("owner_sessions").DeleteOne(ctx,bson.M{"_id":fmt.Sprintf("go:%d",userID)})}
func splitBotCommand(text string)(string,string){
 fields:=strings.Fields(strings.TrimSpace(text));if len(fields)==0{return "",""};command:=strings.TrimPrefix(fields[0],"/");if i:=strings.Index(command,"@");i>=0{command=command[:i]}
 arg:="";if len(fields)>1{arg=strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text),fields[0]))};return strings.ToLower(command),arg
}
func(s *apiServer)processBotMessage(ctx context.Context,db *mongo.Database,m tgMessage)(handlerErr error){
 if m.PinnedMessage!=nil { return s.cleanupBroadcastPinNotice(ctx,db,m) }
 if m.Chat.ID==0{return nil}
 if m.Chat.Type=="channel" {
  query:=strings.TrimSpace(m.Text);if query==""{query=strings.TrimSpace(m.Caption)}
  if query==""||strings.HasPrefix(query,"/"){return nil}
  return s.deliverAnimeMatch(ctx,db,m.Chat.ID,query)
 }
 if m.From==nil||m.From.IsBot{return nil};userID:=m.From.ID
 if m.ChatShared!=nil{return s.acceptShareSelection(ctx,db,m)}
 text:=strings.TrimSpace(m.Text);if text==""{text=strings.TrimSpace(m.Caption)}
 if strings.HasPrefix(text,"/"){
  command,arg:=splitBotCommand(text)
  if s.botOwner(userID)&&m.Chat.Type=="private"&&m.MessageID>0&&legacyDeleteCommand(command){
   defer func(){
    if handlerErr!=nil{return}
    cleanupCtx,cancel:=context.WithTimeout(context.WithoutCancel(ctx),950*time.Millisecond);defer cancel()
    _=s.telegram(cleanupCtx,"deleteMessage",bson.M{"chat_id":m.Chat.ID,"message_id":m.MessageID},nil)
   }()
  }
  switch command{
  case "start":if m.Chat.Type!="private"{return nil}
   if _,err:=db.Collection("users").UpdateOne(ctx,bson.M{"_id":fmt.Sprintf("user:%d",userID)},bson.M{"$set":bson.M{"UID":userID},"$setOnInsert":bson.M{"PR":"|"},"$unset":bson.M{"active":""}},options.Update().SetUpsert(true));err!=nil{return err}
   if s.botOwner(userID){s.clearSession(ctx,db,userID)}
   return s.sendStartPage(ctx,db,m)
  case "commands","settings":if !s.botOwner(userID)||m.Chat.Type!="private"{return nil};s.clearSession(ctx,db,userID);return s.sendSettingsHome(ctx,m.Chat.ID)
  case "add":
   if m.Chat.Type!="private"{return nil};if !s.botOwner(userID){return s.sendText(ctx,m.Chat.ID,legacyUI("This command is available to owners only."),nil)}
   _,err:=s.sendLegacyOwnerPanel(ctx,db,userID,m.Chat.ID,"<b><i>ADD ANIME</i></b>\n\n<i>Send all alternate anime names, separated by commas or new lines. Matching will connect every alias to the saved post.</i>",tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{legacyBack("back to settings","settings:home")}}},"add_names")
   return err
  case "all_ids":if m.Chat.Type!="private"||!s.botOwner(userID){return nil};return s.sendAllCatalogueIDs(ctx,db,m.Chat.ID)
  case "anime_list":if m.Chat.Type!="private"||!s.botOwner(userID){return nil};return s.sendAnimeCatalogueList(ctx,db,m.Chat.ID)
  case "cancel":
   if m.Chat.Type!="private"||!s.botOwner(userID){return nil}
   cancelled,err:=s.cancelOwnerShare(ctx,db,userID);if err!=nil{return err}
   s.clearSession(ctx,db,userID)
   if cancelled==0{return s.sendText(ctx,m.Chat.ID,"No active /share export to cancel.",nil)}
   return s.sendText(ctx,m.Chat.ID,fmt.Sprintf("Cancelled %d active /share export(s). No further saved anime posts will be queued for delivery.",cancelled),nil)
  case "show":if m.Chat.Type!="private"{return nil};if !s.botOwner(userID){return s.sendText(ctx,m.Chat.ID,legacyUI("This command is available to owners only."),nil)};s.clearSession(ctx,db,userID);return s.showAnimePage(ctx,db,m.Chat.ID,0)
  case "broadcast","pbroadcast":
   if m.Chat.Type!="private"{return nil};if !s.botOwner(userID){return s.sendText(ctx,m.Chat.ID,legacyUI("This command is available to owners only."),nil)}
   pin:=command=="pbroadcast"
   title,body:="BROADCAST","Send the message to broadcast. Its media, formatting and inline buttons will be copied. You have 30 seconds."
   if pin{title,body="PIN BROADCAST","Send the message to broadcast and pin. Its media, formatting and inline buttons will be copied. You have 30 seconds."}
   if m.ReplyToMessage!=nil{if pin{body="Broadcasting and pinning replied message..."}else{body="Broadcasting replied message..."}}
   session,err:=s.sendLegacyOwnerPanel(ctx,db,userID,m.Chat.ID,"<b><i>"+title+"</i></b>\n\n"+body,tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{legacyBack("back to settings","settings:home")}}},"broadcast_wait")
   if err!=nil{return err}
   if m.ReplyToMessage!=nil{
    if err:=s.enqueueBroadcast(ctx,db,m.ReplyToMessage.Chat.ID,m.ReplyToMessage.MessageID,pin,m.ReplyToMessage.ReplyMarkup,deterministicJobID(command,m.Chat.ID,m.MessageID),strconv.FormatInt(m.Chat.ID,10),strconv.FormatInt(session.MessageID,10));err!=nil{return err}
    s.clearSession(ctx,db,userID)
    return nil
   }
   session.AnimeID=strconv.FormatBool(pin)
   return s.saveSession(ctx,db,userID,session)
  case "setstart":if !s.botOwner(userID)||m.Chat.Type!="private"{return nil};s.clearSession(ctx,db,userID);return s.showStartSettings(ctx,db,m.Chat.ID,0)
  case "share":
   if !s.botOwner(userID)||m.Chat.Type!="private"{return nil}
   if strings.TrimSpace(arg)==""{return s.openSharePicker(ctx,db,m)};destination,err:=strconv.ParseInt(strings.TrimSpace(arg),10,64)
   if err!=nil||destination==0{return s.sendText(ctx,m.Chat.ID,"Usage: /share <destination_chat_id> (for example, -1001234567890).",nil)}
   if err:=s.enqueueShare(ctx,db,userID,destination,deterministicJobID("share",m.Chat.ID,m.MessageID));err!=nil{return s.sendText(ctx,m.Chat.ID,"Share could not be queued: "+escapeHTML(err.Error()),nil)}
   return s.sendText(ctx,m.Chat.ID,"Share export queued. Saved anime posts will be copied to the destination in batches.",nil)
  case "exportposters","exportassets","expostassets":
   if !s.botOwner(userID)||m.Chat.Type!="private"{return nil}
   message:="Poster export starting. Preparing separate ZIP parts (maximum 45 MiB each)."
   if command=="expostassets"{command="exportassets"}
   if command=="exportassets"{message="Preparing original-quality anime assets. I’ll send one ZIP per anime."}
   panel,err:=s.sendLegacyOwnerPanel(ctx,db,userID,m.Chat.ID,message,nil,"")
   if err!=nil{return err}
   if err:=s.enqueueAssetJob(ctx,db,m,command,panel.MessageID);err!=nil{
    if errors.Is(err,errAssetWakeDeferred){
     // MongoDB already contains this export. The next command retries its
     // queue trigger instead of creating duplicate ZIP work.
     return s.editText(ctx,m.Chat.ID,panel.MessageID,legacyUI("Asset export saved. The worker could not be started right now. Send /exportassets again to resume this export."),nil)
    }
    _=s.editText(ctx,m.Chat.ID,panel.MessageID,legacyUI("Asset export could not be saved. Please try again."),nil)
    return err
   }
   return nil
  default:return nil
  }
 }
 if s.botOwner(userID)&&m.Chat.Type=="private"{
  if session,ok:=s.getSession(ctx,db,userID);ok{
   if handled,err:=s.handleStartInput(ctx,db,m,session);handled{return err};if handled,err:=s.handleAnimeEditInput(ctx,db,m,session);handled{return err}
   switch session.Stage{
   case "fixed_label":
    label:=strings.TrimSpace(text);if !boundedLabel(label){return s.sendLegacyOwnerPrompt(ctx,db,userID,session,"Send a button label between 1 and 64 characters.")}
    _,err:=db.Collection("bot_settings").UpdateOne(ctx,bson.M{"_id":"result_buttons"},bson.M{"$set":bson.M{"fixed_button_text":label}},options.Update().SetUpsert(true));if err!=nil{return err};s.finishLegacyOwnerInput(ctx,db,m,session);return s.showResultSettings(ctx,db,m.Chat.ID,session.MessageID,true)
   case "custom_label":
    label:=strings.TrimSpace(text);if !boundedLabel(label){return s.sendLegacyOwnerPrompt(ctx,db,userID,session,"Send a custom button label between 1 and 64 characters.")};session.Stage="custom_url";session.Names=[]string{label};return s.sendLegacyOwnerPrompt(ctx,db,userID,session,"Now Send Link For Custom Button.")
   case "custom_url":
    if !validButtonURL(text){return s.sendLegacyOwnerPrompt(ctx,db,userID,session,"Send a valid http:// or https:// link.")};label:="Custom";if len(session.Names)>0{label=session.Names[0]}
    _,err:=db.Collection("bot_settings").UpdateOne(ctx,bson.M{"_id":"result_buttons"},bson.M{"$set":bson.M{"custom_enabled":true,"custom_button_text":label,"custom_button_url":text}},options.Update().SetUpsert(true));if err!=nil{return err};s.finishLegacyOwnerInput(ctx,db,m,session);return s.showResultSettings(ctx,db,m.Chat.ID,session.MessageID,false)
   case "add_names":
    names:=splitAliases(text);if len(names)==0{return s.sendLegacyOwnerPrompt(ctx,db,userID,session,"<i>Send at least one anime name.</i>")}
    index,err:=s.loadBotSearchIndex(ctx,db);if err!=nil{return err}
    duplicates:=[]string{};unique:=map[string]botSearchRecord{}
    for _,name:=range names{
     if row,ok:=matchCachedAnime(name,index);ok{
      duplicates=append(duplicates,name)
      unique[row.ID]=row
     }
    }
    if len(unique)>0{
     for _,matched:=range unique{
      postID,e:=strconv.ParseInt(matched.ID,10,64);if e!=nil||postID<=0{continue}
      payload:=bson.M{"chat_id":m.Chat.ID,"from_chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID,"protect_content":!s.botOwner(m.Chat.ID)}
      if keyboard:=resultMarkupFromCache(index.Buttons,matched.Link,matched.Key);keyboard!=nil{payload["reply_markup"]=keyboard}
      _=s.telegram(ctx,"copyMessage",payload,nil)
     }
     s.finishLegacyOwnerInput(ctx,db,m,session)
     panel:="<b><u>ALREADY EXISTS</u></b>\n\n<i>This anime is already saved: "+escapeHTML(strings.Join(duplicates,", "))+"</i>\n"+
      "<i>The existing saved post has been sent to you. No duplicate was added.</i>"
     return s.editText(ctx,m.Chat.ID,session.MessageID,panel,nil)
    }
    session.Stage="add_post";session.Names=names;return s.sendLegacyOwnerPrompt(ctx,db,userID,session,"Now send the original anime post. The bot will add the Fixed Button automatically.")
   case "broadcast_wait":
    pin:=session.AnimeID=="true";kind:="broadcast";if pin{kind="pbroadcast"}
    if err:=s.enqueueBroadcast(ctx,db,m.Chat.ID,m.MessageID,pin,m.ReplyMarkup,deterministicJobID(kind,m.Chat.ID,m.MessageID),strconv.FormatInt(m.Chat.ID,10),strconv.FormatInt(session.MessageID,10));err!=nil{return err}
    s.clearSession(ctx,db,userID);return nil
   case "add_post":
    var copied struct{Result struct{MessageID int64 `json:"message_id"`} `json:"result"`}
    if err:=s.telegram(ctx,"copyMessage",map[string]any{"chat_id":os.Getenv("DATA_CHANNEL"),"from_chat_id":m.Chat.ID,"message_id":m.MessageID},&copied);err!=nil{return s.sendText(ctx,m.Chat.ID,"Could not copy this post to the data channel. Please try again.",nil)}
    if copied.Result.MessageID==0{return fmt.Errorf("Telegram copyMessage returned no message_id")};session.Stage="add_url";session.AnimeID=strconv.FormatInt(copied.Result.MessageID,10)
    return s.sendLegacyOwnerPrompt(ctx,db,userID,session,"Now send the link for Fixed Button.")
   case "add_url":
    if !validButtonURL(text){return s.sendLegacyOwnerPrompt(ctx,db,userID,session,"<i>Send a valid http:// or https:// link for the Fixed Button.</i>")};postID,err:=strconv.ParseInt(session.AnimeID,10,64);if err!=nil{return fmt.Errorf("invalid staged data-channel post ID")}
    var cfg struct{FixedButtonText string `bson:"fixed_button_text"`};_=db.Collection("bot_settings").FindOne(ctx,bson.M{"_id":"result_buttons"}).Decode(&cfg);label:=fixedButtonLabel(bson.M{"fixed_button_text":cfg.FixedButtonText})
    markup:=tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:label,URL:text}}}}
    if err:=s.telegram(ctx,"editMessageReplyMarkup",map[string]any{"chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID,"reply_markup":markup},nil);err!=nil{return s.sendText(ctx,m.Chat.ID,"Could not set the Fixed Button on the copied post. Please retry.",nil)}
    _,err=db.Collection("anime").UpdateOne(ctx,bson.M{"id":session.AnimeID},bson.M{"$setOnInsert":bson.M{"id":session.AnimeID,"key":strings.Join(session.Names,", "),"link":text,"created_at":time.Now().UTC()}},options.Update().SetUpsert(true))
    if err!=nil{return err};s.invalidateBotSearchIndex();s.finishLegacyOwnerInput(ctx,db,m,session);return s.editText(ctx,m.Chat.ID,session.MessageID,"✨ Anime record and Fixed Button link saved successfully.",nil)
   }
  }
 }
 if text==""{return nil};return s.deliverAnimeMatchForMessage(ctx,db,m,text)
}
func splitAliases(value string)[]string{
 parts:=regexp.MustCompile(`[,;\n]+`).Split(value,-1);out:=[]string{};seen:=map[string]bool{}
 for _,part:=range parts{v:=strings.TrimSpace(part);if v!=""&&!seen[strings.ToLower(v)]{seen[strings.ToLower(v)]=true;out=append(out,v);if len(out)>=30{break}}};return out
}
// Public channel posts and private/group searches use exactly the same
// twenty-second catalogue snapshot as the Python bot at 9242119.
func(s *apiServer)deliverAnimeMatch(ctx context.Context,db *mongo.Database,chatID int64,query string)error{
 return s.deliverAnimeMatchForMessage(ctx,db,tgMessage{Chat:tgChat{ID:chatID}},query)
}
func(s *apiServer)deliverAnimeMatchForMessage(ctx context.Context,db *mongo.Database,m tgMessage,query string)error{
 index,err:=s.loadBotSearchIndex(ctx,db);if err!=nil{return err}
 found,ok:=matchCachedAnime(query,index);if !ok{return nil}
 postID,err:=strconv.ParseInt(found.ID,10,64);if err!=nil||postID<=0{return nil}
 copyPayload:=map[string]any{"chat_id":m.Chat.ID,"from_chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID,"protect_content":!s.botOwner(m.Chat.ID)}
 if markup:=resultMarkupFromCache(index.Buttons,found.Link,found.Key);markup!=nil{copyPayload["reply_markup"]=markup}
 if m.MessageID>0{copyPayload["reply_parameters"]=map[string]any{"message_id":m.MessageID,"allow_sending_without_reply":true}}
 if m.Chat.Type!="private"||m.From==nil||!s.botOwner(m.From.ID){
  return s.telegram(ctx,"copyMessage",copyPayload,nil)
 }
 var copied struct{Result tgSentMessage `json:"result"`}
 if err:=s.telegram(ctx,"copyMessage",copyPayload,&copied);err!=nil{return err}
 rows:=tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
  {{Text:legacySmallCaps("replace"),CallbackData:"replace:"+found.ID}},
  {legacyBack("back to settings","settings:home")},
 }}
 panel:="<b><i>ANIME SETTINGS</i></b>\n<b>NAMES</b>\n"+escapeHTML(found.Key)+
  "\n\n<b>MANAGEMENT</b>\nUse the button below to replace the assigned anime message."
 msg:=map[string]any{"chat_id":m.Chat.ID,"text":panel,"parse_mode":"HTML","disable_web_page_preview":true,"reply_markup":rows}
 if copied.Result.MessageID>0{msg["reply_parameters"]=map[string]any{"message_id":copied.Result.MessageID,"allow_sending_without_reply":true}}
 return s.telegram(ctx,"sendMessage",msg,nil)
}
func cleanBotQuery(value string)string{
 value=norm.NFKC.String(strings.ToLower(value));var b strings.Builder;for _,r:=range value{if unicode.IsLetter(r)||unicode.IsNumber(r)||unicode.IsSpace(r){b.WriteRune(r)}else{b.WriteRune(' ')}};return strings.Join(strings.Fields(b.String())," ")
}
func minInt(values ...int) int {
 if len(values)==0 { return 0 }
 minimum:=values[0]
 for _,value:=range values[1:] { if value<minimum { minimum=value } }
 return minimum
}

func searchWords(value string)[]string{out:=[]string{};for _,word:=range strings.Fields(value){if len([]rune(word))>=3{out=append(out,word)}};return out}
func editRatio(a,b string)float64{
 ar,br:=[]rune(a),[]rune(b);if len(ar)+len(br)==0{return 100};if len(ar)==0||len(br)==0{return 0};prev:=make([]int,len(br)+1);for j:=range prev{prev[j]=j}
 for i,ra:=range ar{cur:=make([]int,len(br)+1);cur[0]=i+1;for j,rb:=range br{cost:=0;if ra!=rb{cost=1};cur[j+1]=minInt(cur[j]+1,prev[j+1]+1,prev[j]+cost)};prev=cur};return 100*float64(len(ar)+len(br)-prev[len(br)])/float64(len(ar)+len(br))
}
func tokenSortRatio(a,b string)float64{aw,bw:=strings.Fields(a),strings.Fields(b);sort.Strings(aw);sort.Strings(bw);return editRatio(strings.Join(aw," "),strings.Join(bw," "))}
func wRatio(a,b string)float64{base:=editRatio(a,b);partial:=partialRatio(a,b)*0.90;sorted:=tokenSortRatio(a,b)*0.95;return maxScore(base,partial,sorted)}
func partialRatio(a,b string)float64{
 ar,br:=[]rune(a),[]rune(b);if len(ar)>len(br){ar,br=br,ar};if len(ar)==0{return 0};if len(ar)==len(br){return editRatio(string(ar),string(br))}
 best:=0.0;for i:=0;i+len(ar)<=len(br);i++{score:=editRatio(string(ar),string(br[i:i+len(ar)]));if score>best{best=score};if best==100{return best}};return best
}
func maxScore(values ...float64)float64{best:=0.0;for _,v:=range values{if v>best{best=v}};return best}
func normalizeSearch(v string)string{return cleanBotQuery(v)}
func tokenOverlap(a,b string)int{aw,bw:=strings.Fields(cleanBotQuery(a)),strings.Fields(cleanBotQuery(b));if len(aw)==0{return 0};hit:=0;for _,x:=range aw{for _,y:=range bw{if x==y{hit++;break}}};return hit*100/len(aw)}
func resultButtonMarkup(ctx context.Context,db *mongo.Database,link string)any{
 rows:=[][]tgKeyboardButton{};var cfg struct{Fixed string `bson:"fixed_button_text"`;CustomEnabled bool `bson:"custom_enabled"`;CustomText string `bson:"custom_button_text"`;CustomURL string `bson:"custom_button_url"`}
 _=db.Collection("bot_settings").FindOne(ctx,bson.M{"_id":"result_buttons"}).Decode(&cfg);fixed:=strings.TrimSpace(cfg.Fixed);if fixed==""{fixed="· ᴡᴀᴛᴄʜ ɴᴏᴡ ·"}
 if validButtonURL(link){rows=append(rows,[]tgKeyboardButton{{Text:legacyLabelText(fixed),URL:link}})}
 if cfg.CustomEnabled&&validButtonURL(cfg.CustomURL)&&strings.TrimSpace(cfg.CustomText)!=""{rows=append(rows,[]tgKeyboardButton{{Text:legacyLabelText(cfg.CustomText),URL:cfg.CustomURL}})}
 if len(rows)==0{return nil};return tgReplyMarkup{InlineKeyboard:rows}
}
func buildAnimePage(ctx context.Context,db *mongo.Database,page int)(string,tgReplyMarkup,error){
 if page<0{page=0}
 total,err:=db.Collection("anime").CountDocuments(ctx,bson.M{});if err!=nil{return "",tgReplyMarkup{},err}
 pages:=int((total+9)/10);if pages<1{pages=1};if page>=pages{page=pages-1}
 cur,err:=db.Collection("anime").Find(ctx,bson.M{},options.Find().SetProjection(bson.M{"_id":0,"id":1,"key":1}).SetSort(bson.D{{Key:"key",Value:1}}).SetSkip(int64(page*10)).SetLimit(10))
 if err!=nil{return "",tgReplyMarkup{},err};defer cur.Close(ctx)
 buttons:=[][]tgKeyboardButton{}
 for cur.Next(ctx){var row struct{ID string `bson:"id"`;Key string `bson:"key"`};if err:=cur.Decode(&row);err!=nil{return "",tgReplyMarkup{},err}
  first:=strings.TrimSpace(strings.SplitN(row.Key,",",2)[0])
  buttons=append(buttons,[]tgKeyboardButton{{Text:shortRunes(legacySmallCaps(first),64),CallbackData:"anime:"+row.ID+":"+strconv.Itoa(page)}})
 }
 if err:=cur.Err();err!=nil{return "",tgReplyMarkup{},err}
 nav:=[]tgKeyboardButton{}
 if page>0{nav=append(nav,tgKeyboardButton{Text:legacySmallCaps("previous"),CallbackData:"page:"+strconv.Itoa(page-1)})}
 if (page+1)*10<int(total){nav=append(nav,tgKeyboardButton{Text:legacySmallCaps("next"),CallbackData:"page:"+strconv.Itoa(page+1)})}
 if len(nav)>0{buttons=append(buttons,nav)}
 buttons=append(buttons,[]tgKeyboardButton{legacyBack("back to settings","settings:home")})
 return legacySavedPageText(page,int(total),false),tgReplyMarkup{InlineKeyboard:buttons},nil
}
func(s *apiServer)showAnimePage(ctx context.Context,db *mongo.Database,chatID int64,page int)error{text,markup,err:=buildAnimePage(ctx,db,page);if err!=nil{return err};if page==0{total,_:=db.Collection("anime").CountDocuments(ctx,bson.M{});text=legacySavedPageText(0,int(total),true)};return s.sendText(ctx,chatID,text,markup)}
func(s *apiServer)processBotCallback(ctx context.Context,db *mongo.Database,q tgCallback)error{
 if q.Message==nil{return s.answerCallback(ctx,q.ID,"Message unavailable",true)}
 if q.Data=="start:about"||q.Data=="start:back"{return s.publicStartCallback(ctx,db,q)}
 if q.Message.Chat.Type!="private"{return s.answerCallback(ctx,q.ID,"Settings are available only in private chat.",true)}
 if !s.botOwner(q.From.ID){return s.answerCallback(ctx,q.ID,"Owner only.",true)};parts:=strings.Split(q.Data,":")
 switch parts[0]{
 case "settings":
  if len(parts)<2{return s.answerCallback(ctx,q.ID,"Invalid action",true)}
  switch parts[1]{
  case "home":s.clearSession(ctx,db,q.From.ID);_=s.answerCallback(ctx,q.ID,"",false);return s.showSettingsHome(ctx,q.Message.Chat.ID,q.Message.MessageID)
  case "add":
   // Python 9242119 keeps the Settings panel visible and sends a separate
   // owner prompt; never turn the settings panel itself into the input prompt.
   _=s.answerCallback(ctx,q.ID,"",false)
   return s.sendLegacyOwnerPrompt(ctx,db,q.From.ID,botSession{Stage:"add_names",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID},"<b><i>ADD ANIME</i></b>\n\n<i>Send all alternate anime names, separated by commas or new lines. Matching will connect every alias to the saved post.</i>")
  case "show":
   s.clearSession(ctx,db,q.From.ID);_=s.answerCallback(ctx,q.ID,"",false)
   _,markup,err:=buildAnimePage(ctx,db,0);if err!=nil{return err}
   total,err:=db.Collection("anime").CountDocuments(ctx,bson.M{});if err!=nil{return err}
   return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,legacySavedPageText(0,int(total),true),markup)
  case "start":_=s.answerCallback(ctx,q.ID,"",false);s.clearSession(ctx,db,q.From.ID);return s.showStartSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID)
  case "broadcast","pbroadcast":
   _=s.answerCallback(ctx,q.ID,"",false);pin:=parts[1]=="pbroadcast";if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:"broadcast_wait",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID,AnimeID:strconv.FormatBool(pin)});err!=nil{return err}
   prompt:="<b><i>BROADCAST</i></b>\n\n<i>Send the message to broadcast. You have 30 seconds.</i>"
   if pin{prompt="<b><i>PIN BROADCAST</i></b>\n\n<i>Send the message to broadcast and pin. You have 30 seconds.</i>"}
   return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,prompt,tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{legacyBack("back to settings","settings:home")}}})
  case "results":_=s.answerCallback(ctx,q.ID,"",false);return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,false)
  default:return s.answerCallback(ctx,q.ID,"Unknown settings action.",true)
  }
 case "startcfg":return s.startSettingsCallback(ctx,db,q)
 case "resultcfg":return s.resultSettingsCallback(ctx,db,q)
 case "anime_link_edit","replace":return s.animeEditCallback(ctx,db,q)
 case "page":
  if len(parts)!=2{return s.answerCallback(ctx,q.ID,"Invalid page",true)};page,err:=strconv.Atoi(parts[1]);if err!=nil||page<0||page>10000{return s.answerCallback(ctx,q.ID,"Invalid page",true)}
  text,markup,err:=buildAnimePage(ctx,db,page);if err!=nil{return err};_=s.answerCallback(ctx,q.ID,"",false);return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,text,markup)
 case "anime":
  s.clearSession(ctx,db,q.From.ID);if len(parts)<2{return s.answerCallback(ctx,q.ID,"Invalid anime",true)};var row bson.M
  err:=db.Collection("anime").FindOne(ctx,bson.M{"id":parts[1]}).Decode(&row);if err!=nil{return s.answerCallback(ctx,q.ID,"Record not found",true)}
  key:=fmt.Sprint(row["key"]);link:=fmt.Sprint(row["link"]);page:="0";if len(parts)>2{page=parts[2]};_=s.answerCallback(ctx,q.ID,"",false)
  return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,legacyAnimeDetailText(key,strings.TrimSpace(link)!=""),tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
   {{Text:legacySmallCaps("edit fixed link"),CallbackData:"anime_link_edit:"+parts[1]+":"+page}},
   {{Text:legacySmallCaps("replace"),CallbackData:"replace:"+parts[1]}},
   {legacyBack("back","page:"+page)},
  }})
 case "deliver":
  if len(parts)<2{return s.answerCallback(ctx,q.ID,"Invalid anime",true)};var row struct{ID string `bson:"id"`};if err:=db.Collection("anime").FindOne(ctx,bson.M{"id":parts[1]}).Decode(&row);err!=nil{return s.answerCallback(ctx,q.ID,"Record not found",true)}
  postID,_:=strconv.ParseInt(row.ID,10,64);if err:=s.telegram(ctx,"copyMessage",map[string]any{"chat_id":q.Message.Chat.ID,"from_chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID},nil);err!=nil{return err};return s.answerCallback(ctx,q.ID,"Sent",false)
 default:return s.answerCallback(ctx,q.ID,"Unknown action",true)
 }
}
func escapeHTML(v string)string{r:=strings.NewReplacer("&","&amp;","<","&lt;",">","&gt;","\"","&quot;");return r.Replace(v)}
