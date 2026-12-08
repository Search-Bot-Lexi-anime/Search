package main

import (
 "context"
 "errors"
 "fmt"
 "html"
 "net/http"
 "os"
 "net/url"
 "regexp"
 "sort"
 "strconv"
 "strings"
 "time"
 "unicode"
 "unicode/utf16"
 "unicode/utf8"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

const defaultStartCaption = "<b><i>Welcome, {mention}!</i></b>\n<i>I'm {bot_name}, your anime search companion. Search an anime name to find it if it is available.</i>\n\n<i>Made for <a href=\"https://t.me/lexianime\">Lexi Anime</a> fans \u2728</i>"
type tgMedia struct { FileID string `json:"file_id"` }
type tgEntity struct {
 Type string `json:"type"`; Offset int `json:"offset"`; Length int `json:"length"`
 URL string `json:"url,omitempty"`; Language string `json:"language,omitempty"`
 User *tgUser `json:"user,omitempty"`; CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}
type tgChatShared struct { RequestID int32 `json:"request_id"`; ChatID int64 `json:"chat_id"` }

// A per-server transport keeps tests isolated without changing production credentials.
func (s *apiServer) telegram(ctx context.Context, method string, payload, target any) error {
 client:=s.telegramClient; if client==nil {client=&http.Client{Timeout:12*time.Second}}
 return callTelegramWithClient(ctx,client,s.botToken,method,payload,target)
}
func configText(cfg bson.M,key string)string{v,_:=cfg[key].(string);return strings.TrimSpace(v)}
func shortRunes(v string,n int)string{r:=[]rune(v);if len(r)>n{return string(r[:n])};return v}
func validButtonURL(value string)bool{
 if value==""||strings.IndexFunc(value,func(r rune)bool{return unicode.IsSpace(r)||unicode.IsControl(r)})>=0{return false}
 u,err:=url.Parse(value);return err==nil&&(u.Scheme=="https"||u.Scheme=="http")&&u.Hostname()!=""&&u.User==nil
}
func loadBotConfig(ctx context.Context,db *mongo.Database,key string)(bson.M,error){
 cfg:=bson.M{};err:=db.Collection("bot_settings").FindOne(ctx,bson.M{"_id":key}).Decode(&cfg)
 if errors.Is(err,mongo.ErrNoDocuments){return cfg,nil};return cfg,err
}
func saveBotConfig(ctx context.Context,db *mongo.Database,key string,update bson.M)error{
 _,err:=db.Collection("bot_settings").UpdateOne(ctx,bson.M{"_id":key},update,options.Update().SetUpsert(true));return err
}
func botMiniAppURL()string{
 raw:=strings.TrimSpace(os.Getenv("WEB_APP_URL"));if raw==""||!validButtonURL(raw){return ""}
 u,err:=url.Parse(raw);if err!=nil||u.Scheme!="https"||u.User!=nil||u.Fragment!=""||u.RawQuery!=""{return ""}
 return u.String()
}
func startMarkup(cfg bson.M)tgReplyMarkup{
 rows:=[][]tgKeyboardButton{}
 for first:=1;first<=3;first+=2{
  row:=[]tgKeyboardButton{}
  for n:=first;n<=first+1;n++{
   key:="button"+strconv.Itoa(n)
   text,link:=configText(cfg,key+"_text"),configText(cfg,key+"_url")
   if text!=""&&validButtonURL(link){row=append(row,tgKeyboardButton{Text:shortRunes(text,64),URL:link})}
  }
  if len(row)>0{rows=append(rows,row)}
 }
 if cfg["about_enabled"]!=false{rows=append(rows,[]tgKeyboardButton{{Text:legacySmallCaps("about"),CallbackData:"start:about"}})}
 return tgReplyMarkup{InlineKeyboard:rows}
}
func renderStartCaption(template string,user,bot tgUser)string{
 if template==""{template=defaultStartCaption}
 name:=strings.TrimSpace(user.FirstName+" "+user.LastName);if name==""{name="there"};name=escapeHTML(name)
 botName:=escapeHTML(strings.TrimSpace(bot.FirstName+" "+bot.LastName));if botName==""{botName="Lexi Anime"}
 mention:=name;if user.ID!=0{mention=fmt.Sprintf("<a href=\"tg://user?id=%d\">%s</a>",user.ID,name)}
 // Single-pass substitution prevents user names from injecting template variables.
 return strings.NewReplacer("{bot_name}",botName,"{bot_mention}",botName,"{user_name}",name,"{mention}",mention,"{first_name}",escapeHTML(user.FirstName),"{anime}","<a href=\"https://t.me/lexianime\">Lexi Anime</a>").Replace(template)
}
func(s *apiServer)botProfile(ctx context.Context)(tgUser,error){
 s.profileMu.Lock();defer s.profileMu.Unlock()
 if s.profileData.ID!=0&&time.Now().Before(s.profileExpiresAt){return s.profileData,nil}
 var r struct{Result tgUser `json:"result"`}
 if err:=s.telegram(ctx,"getMe",bson.M{},&r);err!=nil{return tgUser{},err}
 s.profileData=r.Result;s.profileExpiresAt=time.Now().Add(20*time.Minute)
 return r.Result,nil
}
func(s *apiServer)sendStartPage(ctx context.Context,db *mongo.Database,m tgMessage)error{
 // Start the DB settings read and Telegram bot-profile request together.
 // On cold Vercel invocations these are independent network round trips.
 profile:=make(chan struct{bot tgUser;err error},1)
 go func(){bot,err:=s.botProfile(ctx);profile<-struct{bot tgUser;err error}{bot,err}}()
 cfg,cfgErr:=loadBotConfig(ctx,db,"start_message")
 profileResult:=<-profile
 if cfgErr!=nil{return cfgErr};if profileResult.err!=nil{return profileResult.err}
 bot:=profileResult.bot
 user:=tgUser{};if m.From!=nil{user=*m.From};body:=renderStartCaption(configText(cfg,"text"),user,bot)
 p:=bson.M{"chat_id":m.Chat.ID,"parse_mode":"HTML","reply_markup":startMarkup(cfg),"protect_content":!s.botOwner(m.Chat.ID)}
 media,id:=configText(cfg,"media_type"),configText(cfg,"media_file_id")
 if id!=""&&(media=="photo"||media=="animation"){p[media]=id;p["caption"]=body;method:="sendPhoto";if media=="animation"{method="sendAnimation"};return s.telegram(ctx,method,p,nil)}
 p["text"]=body;p["disable_web_page_preview"]=true;return s.telegram(ctx,"sendMessage",p,nil)
}
func(s *apiServer)editStartPage(ctx context.Context,m tgMessage,text string,markup any)error{
 if len(m.Photo)==0&&m.Animation==nil{return s.editText(ctx,m.Chat.ID,m.MessageID,text,markup)}
 return s.telegram(ctx,"editMessageCaption",bson.M{"chat_id":m.Chat.ID,"message_id":m.MessageID,"caption":text,"parse_mode":"HTML","reply_markup":markup},nil)
}
func(s *apiServer)publicStartCallback(ctx context.Context,db *mongo.Database,q tgCallback)error{
 if q.Message==nil||q.Message.Chat.Type!="private"{return s.answerCallback(ctx,q.ID,"Open the bot in a private chat.",true)}
 cfg,err:=loadBotConfig(ctx,db,"start_message");if err!=nil{return err};if q.Data=="start:about"&&cfg["about_enabled"]==false{return s.answerCallback(ctx,q.ID,"About is disabled.",true)}
 bot,err:=s.botProfile(ctx);if err!=nil{return err};_=s.answerCallback(ctx,q.ID,"",false)
 if q.Data=="start:back"{return s.editStartPage(ctx,*q.Message,renderStartCaption(configText(cfg,"text"),q.From,bot),startMarkup(cfg))}
 body:=legacyAboutText(bot)

 return s.editStartPage(ctx,*q.Message,body,tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:legacySmallCaps("back"),CallbackData:"start:back"}}}})
}
func settingsMarkup()tgReplyMarkup{return tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
 {{Text:"✚ "+legacySmallCaps("add"),CallbackData:"settings:add"},{Text:legacySmallCaps("added"),CallbackData:"settings:show"}},
 {{Text:legacySmallCaps("start"),CallbackData:"settings:start"},{Text:legacySmallCaps("buttons"),CallbackData:"settings:results"}},
 {{Text:legacySmallCaps("broadcast"),CallbackData:"settings:broadcast"},{Text:legacySmallCaps("p-broadcast"),CallbackData:"settings:pbroadcast"}},
}}}
func startSettingsMarkup()tgReplyMarkup{return tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
 {{Text:legacySmallCaps("caption"),CallbackData:"startcfg:caption"},{Text:legacySmallCaps("media"),CallbackData:"startcfg:media"}},
 {{Text:legacySmallCaps("buttons"),CallbackData:"startcfg:buttons"},{Text:legacySmallCaps("about"),CallbackData:"startcfg:about_toggle"}},
 {{Text:legacySmallCaps("custom button"),CallbackData:"resultcfg:home"}},
 {legacyBack("back to settings","startcfg:settings_home")},
}}}
func legacyStartButtonsMarkup(cfg bson.M)tgReplyMarkup{
 rows:=[][]tgKeyboardButton{}
 for first:=1;first<=3;first+=2{
  row:=[]tgKeyboardButton{}
  for n:=first;n<=first+1;n++{
   key:="button"+strconv.Itoa(n);enabled:=configText(cfg,key+"_text")!=""&&configText(cfg,key+"_url")!=""
   state:="OFF ❌";if enabled{state="ON ✅"}
   row=append(row,tgKeyboardButton{Text:legacySmallCaps(fmt.Sprintf("%d %s",n,state)),CallbackData:"startcfg:button:"+strconv.Itoa(n)})
  }
  rows=append(rows,row)
 }
 rows=append(rows,[]tgKeyboardButton{legacyBack("back","startcfg:home")})
 return tgReplyMarkup{InlineKeyboard:rows}
}
func legacyCaptionMarkup(cfg bson.M)tgReplyMarkup{
 first:="✚ "+legacySmallCaps("add");if cfg["caption_custom"]==true{first=legacySmallCaps("edit")}
 return tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
  {{Text:first,CallbackData:"startcfg:caption_edit"},{Text:legacySmallCaps("show"),CallbackData:"startcfg:caption_show"}},
  {{Text:legacySmallCaps("default"),CallbackData:"startcfg:caption_default"}},
  {legacyBack("back","startcfg:home")},
 }}
}
func legacyMediaMarkup(cfg bson.M)tgReplyMarkup{
 rows:=[][]tgKeyboardButton{}
 if configText(cfg,"media_type")!=""&&configText(cfg,"media_file_id")!=""{
  rows=append(rows,[]tgKeyboardButton{{Text:legacySmallCaps("edit"),CallbackData:"startcfg:media_edit"},{Text:legacySmallCaps("remove"),CallbackData:"startcfg:media_remove"}})
 }else{rows=append(rows,[]tgKeyboardButton{{Text:"✚ "+legacySmallCaps("add"),CallbackData:"startcfg:media_edit"}})}
 rows=append(rows,[]tgKeyboardButton{legacyBack("back","startcfg:home")})
 return tgReplyMarkup{InlineKeyboard:rows}
}
func(s *apiServer)showStartSettings(ctx context.Context,db *mongo.Database,chatID,messageID int64)error{
 cfg,err:=loadBotConfig(ctx,db,"start_message");if err!=nil{return err}
 text:=legacyStartSettingsText(cfg)
 if messageID==0{return s.sendText(ctx,chatID,text,startSettingsMarkup())}
 return s.editText(ctx,chatID,messageID,text,startSettingsMarkup())
}
func(s *apiServer)startSettingsCallback(ctx context.Context,db *mongo.Database,q tgCallback)error{
 action:=strings.TrimPrefix(q.Data,"startcfg:");cfg,err:=loadBotConfig(ctx,db,"start_message");if err!=nil{return err}
 if action=="caption_show"{text:=configText(cfg,"text");if text==""{text=defaultStartCaption};return s.answerCallback(ctx,q.ID,shortRunes(html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(text,"")),190),true)}
 // Legacy popup alerts must not be consumed by an earlier empty acknowledgement.
 toast:=action=="caption_default"||action=="media_remove"||action=="about_toggle"
 if strings.HasPrefix(action,"button:"){if n,e:=strconv.Atoi(strings.TrimPrefix(action,"button:"));e==nil&&n>=1&&n<=4{
  k:="button"+strconv.Itoa(n);toast=configText(cfg,k+"_text")!=""&&configText(cfg,k+"_url")!=""
 }}
 if !toast{_=s.answerCallback(ctx,q.ID,"",false)}
 s.clearSession(ctx,db,q.From.ID)
 prompt:=func(stage,text string,button int)error{return s.sendLegacyOwnerPrompt(ctx,db,q.From.ID,botSession{Stage:stage,ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID,Button:button},text)}
 switch action{
 case "home","back":return s.showStartSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID)
 case "settings_home":return s.showSettingsHome(ctx,q.Message.Chat.ID,q.Message.MessageID)
 case "caption":return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"<b><u>CAPTION</u></b>\n\n<i>Customize your bot's start message Caption.</i>",legacyCaptionMarkup(cfg))
 case "caption_default":
  err=saveBotConfig(ctx,db,"start_message",bson.M{"$unset":bson.M{"text":"","caption_custom":""}})
  if err!=nil{return err};_=s.answerCallback(ctx,q.ID,"✨ Successfully Restored to default.",true);return s.showStartSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID)
 case "caption_edit","edit":return prompt("start_text","<i>Send The New Caption text.</i>\n\n"+legacyCaptionVariablesHelp(),0)
 case "media":return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"<b><u>MEDIA</u></b>\n\n<i>Include an image or GIF with your start message.</i>",legacyMediaMarkup(cfg))
 case "media_edit":return prompt("start_media","<i>Only GIFs and images are supported. Send the new start media here.</i>",0)
 case "media_remove":
  err=saveBotConfig(ctx,db,"start_message",bson.M{"$unset":bson.M{"media_type":"","media_file_id":""}})
  if err!=nil{return err};_=s.answerCallback(ctx,q.ID,"✨ Successfully removed your bot start poster.",true);return s.showStartSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID)
 case "about_toggle":
  err=saveBotConfig(ctx,db,"start_message",bson.M{"$set":bson.M{"about_enabled":cfg["about_enabled"]==false}})
  if err!=nil{return err};_=s.answerCallback(ctx,q.ID,"✨ About setting updated.",false);return s.showStartSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID)
 case "buttons":return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,legacyStartButtonsText(cfg),legacyStartButtonsMarkup(cfg))
 default:
  if !strings.HasPrefix(action,"button:"){return s.answerCallback(ctx,q.ID,"Unknown setting.",true)}
  n,e:=strconv.Atoi(strings.TrimPrefix(action,"button:"));if e!=nil||n<1||n>4{return s.answerCallback(ctx,q.ID,"Invalid button.",true)};k:="button"+strconv.Itoa(n)
  if configText(cfg,k+"_text")!=""&&configText(cfg,k+"_url")!=""{
   err=saveBotConfig(ctx,db,"start_message",bson.M{"$unset":bson.M{k+"_text":"",k+"_url":""}})
   if err!=nil{return err};cfg,err=loadBotConfig(ctx,db,"start_message");if err!=nil{return err}
   _=s.answerCallback(ctx,q.ID,fmt.Sprintf("✨ Button %d disabled.",n),false)
   return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,legacyStartButtonsText(cfg),legacyStartButtonsMarkup(cfg))
  }
  return prompt("start_button_text",fmt.Sprintf("<i>Send text for Start Message Button %d.</i>",n),n)
 }
}
func(s *apiServer)handleStartInput(ctx context.Context,db *mongo.Database,m tgMessage,session botSession)(bool,error){
 if !strings.HasPrefix(session.Stage,"start_"){return false,nil};if session.ChatID!=m.Chat.ID{return true,nil}
 prompt:=func(text string)(bool,error){return true,s.sendLegacyOwnerPrompt(ctx,db,m.From.ID,session,text)};fields:=bson.M{}
 switch session.Stage{
 case "start_text":
  value:=telegramMessageHTML(m);if strings.TrimSpace(value)==""{return prompt("Send a non-empty caption.")}
  cfg,err:=loadBotConfig(ctx,db,"start_message");if err!=nil{return true,err};limit:=4096;if configText(cfg,"media_file_id")!=""{limit=1024};text:=m.Text;if text==""{text=m.Caption}
  if len(utf16.Encode([]rune(text)))>limit{return prompt(fmt.Sprintf("Caption is too long; maximum %d characters.",limit))};fields=bson.M{"text":value,"caption_custom":true}
 case "start_media":
  if len(m.Photo)>0{fields=bson.M{"media_type":"photo","media_file_id":m.Photo[len(m.Photo)-1].FileID}}else if m.Animation!=nil{fields=bson.M{"media_type":"animation","media_file_id":m.Animation.FileID}}else{return prompt("Please send a photo or GIF.")};if fields["media_file_id"]==""{return prompt("Telegram did not provide a media file ID. Please retry.")}
 case "start_button_text":
  label:=strings.TrimSpace(m.Text);if label==""||utf8.RuneCountInString(label)>64{return prompt("Send a label between 1 and 64 characters.")};session.Names=[]string{label};session.Stage="start_button_url";if err:=s.saveSession(ctx,db,m.From.ID,session);err!=nil{return true,err};return prompt("Now send the button URL (http:// or https://).")
 case "start_button_url":
  value:=strings.TrimSpace(m.Text);if !validButtonURL(value){return prompt("Send a valid http:// or https:// URL.")};if session.Button<1||session.Button>4||len(session.Names)!=1{return prompt("This input session is invalid. Reopen /setstart.")};k:="button"+strconv.Itoa(session.Button);fields=bson.M{k+"_text":session.Names[0],k+"_url":value}
 default:return false,nil
 }
 if err:=saveBotConfig(ctx,db,"start_message",bson.M{"$set":fields});err!=nil{return true,err}
 s.finishLegacyOwnerInput(ctx,db,m,session)
 if session.Stage=="start_button_url"{
  cfg,err:=loadBotConfig(ctx,db,"start_message");if err!=nil{return true,err}
  return true,s.editText(ctx,m.Chat.ID,session.MessageID,legacyStartButtonsText(cfg),legacyStartButtonsMarkup(cfg))
 }
 return true,s.showStartSettings(ctx,db,m.Chat.ID,session.MessageID)
}

// Telegram offsets are UTF-16 code units, not Go byte offsets. Preserve nesting
// and escape literal text and attribute values before storing legacy HTML.
func telegramMessageHTML(m tgMessage)string{
 text,entities:=m.Text,m.Entities;if text==""{text,entities=m.Caption,m.CaptionEntities}
 type span struct{start,end int;open,close string};boundaries:=map[int]int{0:0};units:=0
 for pos,r:=range text{units++;if r>0xffff{units++};boundaries[units]=pos+utf8.RuneLen(r)}
 spans:=[]span{}
 for _,e:=range entities{a,okA:=boundaries[e.Offset];b,okB:=boundaries[e.Offset+e.Length];if !okA||!okB||e.Length<=0{continue};open,close:="",""
  switch e.Type{
  case "bold":open,close="<b>","</b>"
  case "italic":open,close="<i>","</i>"
  case "underline":open,close="<u>","</u>"
  case "strikethrough":open,close="<s>","</s>"
  case "spoiler":open,close="<tg-spoiler>","</tg-spoiler>"
  case "code":open,close="<code>","</code>"
  case "pre":open,close="<pre>","</pre>";if e.Language!=""{open="<pre><code class=\"language-"+escapeHTML(e.Language)+"\">";close="</code></pre>"}
  case "blockquote":open,close="<blockquote>","</blockquote>"
  case "expandable_blockquote":open,close="<blockquote expandable>","</blockquote>"
  case "text_link":if validButtonURL(e.URL)||strings.HasPrefix(e.URL,"tg://"){open,close="<a href=\""+escapeHTML(e.URL)+"\">","</a>"}
  case "text_mention":if e.User!=nil{open,close=fmt.Sprintf("<a href=\"tg://user?id=%d\">",e.User.ID),"</a>"}
  case "custom_emoji":if _,err:=strconv.ParseInt(e.CustomEmojiID,10,64);err==nil{open,close="<tg-emoji emoji-id=\""+e.CustomEmojiID+"\">","</tg-emoji>"}
  }
  if open!=""{spans=append(spans,span{a,b,open,close})}
 }
 sort.SliceStable(spans,func(i,j int)bool{if spans[i].start==spans[j].start{return spans[i].end>spans[j].end};return spans[i].start<spans[j].start})
 var out strings.Builder;stack:=[]span{};next:=0
 for pos:=0;pos<=len(text);{
  for len(stack)>0&&stack[len(stack)-1].end==pos{out.WriteString(stack[len(stack)-1].close);stack=stack[:len(stack)-1]}
  for next<len(spans)&&spans[next].start==pos{v:=spans[next];next++;if len(stack)>0&&v.end>stack[len(stack)-1].end{continue};out.WriteString(v.open);stack=append(stack,v)}
  if pos==len(text){break};r,n:=utf8.DecodeRuneInString(text[pos:]);out.WriteString(escapeHTML(string(r)));pos+=n
 };return out.String()
}
