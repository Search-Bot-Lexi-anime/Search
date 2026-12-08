package main

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "fmt"
 "os"
 "strconv"
 "strings"
 "time"
 "unicode/utf8"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"
)

func resultSettingsMarkup(cfg bson.M)tgReplyMarkup{
 status:="❌";if cfg["custom_enabled"]==true{status="✅"}
 return tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
  {{Text:legacySmallCaps("fixed button"),CallbackData:"resultcfg:fixed"},{Text:legacySmallCaps("custom button "+status),CallbackData:"resultcfg:custom_toggle"}},
  {legacyBack("back","resultcfg:back")},
 }}
}
func fixedSettingsMarkup()tgReplyMarkup{return tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
 {{Text:legacySmallCaps("edit"),CallbackData:"resultcfg:fixed_edit"},{Text:legacySmallCaps("see"),CallbackData:"resultcfg:fixed_see"}},
 {{Text:legacySmallCaps("default"),CallbackData:"resultcfg:fixed_default"}},
 {legacyBack("back","resultcfg:home")},
}}}
func fixedButtonLabel(cfg bson.M)string{label:=configText(cfg,"fixed_button_text");if label==""{label="· ᴡᴀᴛᴄʜ ɴᴏᴡ ·"};return legacyLabelText(label)}
func(s *apiServer)showResultSettings(ctx context.Context,db *mongo.Database,chatID,messageID int64,fixed bool)error{
 cfg,err:=loadBotConfig(ctx,db,"result_buttons");if err!=nil{return err}
 text:=legacyResultButtonsText(cfg);markup:=resultSettingsMarkup(cfg)
 if fixed{text=legacyFixedButtonText(cfg);markup=fixedSettingsMarkup()}
 return s.editText(ctx,chatID,messageID,text,markup)
}
func(s *apiServer)resultSettingsCallback(ctx context.Context,db *mongo.Database,q tgCallback)error{
 action:=strings.TrimPrefix(q.Data,"resultcfg:");cfg,err:=loadBotConfig(ctx,db,"result_buttons");if err!=nil{return err}
 if action=="fixed_see"{return s.answerCallback(ctx,q.ID,shortRunes(fixedButtonLabel(cfg),190),true)}
 if !(action=="fixed_default"||(action=="custom_toggle"&&cfg["custom_enabled"]==true)){_=s.answerCallback(ctx,q.ID,"",false)}
 s.clearSession(ctx,db,q.From.ID)
 switch action{
 case "back":return s.showSettingsHome(ctx,q.Message.Chat.ID,q.Message.MessageID)
 case "home":return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,false)
 case "fixed":return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,true)
 case "fixed_default":if err:=saveBotConfig(ctx,db,"result_buttons",bson.M{"$unset":bson.M{"fixed_button_text":""}});err!=nil{return err};_ = s.answerCallback(ctx,q.ID,"Successfully Restored to default ♻️",true);return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,true)
 case "custom_toggle":if cfg["custom_enabled"]==true{if err:=saveBotConfig(ctx,db,"result_buttons",bson.M{"$set":bson.M{"custom_enabled":false}});err!=nil{return err};_ = s.answerCallback(ctx,q.ID,"✨ Custom Button Disabled.",false);return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,false)};fallthrough
 case "custom_edit":
  return s.sendLegacyOwnerPrompt(ctx,db,q.From.ID,botSession{Stage:"custom_label",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID},"Send text for Custom Button.")
 case "fixed_edit":
  return s.sendLegacyOwnerPrompt(ctx,db,q.From.ID,botSession{Stage:"fixed_label",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID},"Send The New Fixed Button text.")
 default:return s.answerCallback(ctx,q.ID,"Unknown setting.",true)
 }
}

func shareRequestIDs(messageID,userID int64)[]int32{
 base:=(messageID%1000000000*2+userID%100000)%2000000000
 if base<0{base=-base};return []int32{int32(base+1),int32(base+2)}
}
func sharePickerMarkup(ids []int32)any{
 rights:=bson.M{"is_anonymous":false,"can_manage_chat":true,"can_delete_messages":false,"can_manage_video_chats":false,"can_restrict_members":false,"can_promote_members":false,"can_change_info":false,"can_invite_users":false,"can_post_stories":false,"can_edit_stories":false,"can_delete_stories":false}
 rows:=[]any{};for i,label:=range []string{"Channel","Group"}{rows=append(rows,bson.M{"text":legacySmallCaps(label),"request_chat":bson.M{"request_id":ids[i],"chat_is_channel":i==0,"user_administrator_rights":rights}})}
 return bson.M{"keyboard":[]any{rows},"resize_keyboard":true,"one_time_keyboard":true,"input_field_placeholder":"Select a destination chat"}
}
func shareSelectionAllowed(session botSession,m tgMessage,now time.Time)bool{
 if m.ChatShared==nil||m.From==nil||session.Stage!="share_select"||session.ChatID!=m.Chat.ID||m.Chat.Type!="private"||session.UpdatedAt.IsZero()||now.Sub(session.UpdatedAt)>15*time.Minute{return false}
 for _,id:=range session.RequestIDs{if id==m.ChatShared.RequestID&&m.ChatShared.ChatID!=0{return true}};return false
}
func(s *apiServer)openSharePicker(ctx context.Context,db *mongo.Database,m tgMessage)error{
 ids:=shareRequestIDs(m.MessageID,m.From.ID)
 session,err:=s.sendLegacyOwnerPanel(ctx,db,m.From.ID,m.Chat.ID,
  "<b>Export All Saved Anime Search Results</b> <i>In any selected chats:</i>",nil,"")
 if err!=nil{return err}
 var picker struct{Result tgSentMessage `json:"result"`}
 err=s.telegram(ctx,"sendMessage",bson.M{"chat_id":m.Chat.ID,"text":"<i>Select a chat Below.👇</i>",
  "parse_mode":"HTML","reply_markup":sharePickerMarkup(ids),"protect_content":!s.botOwner(m.Chat.ID)},&picker)
 if err!=nil{
  _=s.editText(ctx,m.Chat.ID,session.MessageID,
   "<b>Export All Saved Anime Search Results</b> <i>In any selected chats:</i>\n\n<i>Destination picker could not be opened.</i>",nil)
  return err
 }
 session.Stage="share_select";session.AnimeID=strconv.FormatInt(m.MessageID,10);session.RequestIDs=ids
 session.PromptID=picker.Result.MessageID
 return s.saveSession(ctx,db,m.From.ID,session)
}
func(s *apiServer)acceptShareSelection(ctx context.Context,db *mongo.Database,m tgMessage)error{
 if m.From==nil||!s.botOwner(m.From.ID)||m.Chat.Type!="private"{return nil}
 session,ok:=s.getSession(ctx,db,m.From.ID)
 if !ok||!shareSelectionAllowed(session,m,time.Now().UTC()){
  return s.sendText(ctx,m.Chat.ID,"<i>This chat selection has expired. Use /share again.</i>",bson.M{"remove_keyboard":true})
 }
 key:=fmt.Sprintf("share:%d:%s:%d",m.From.ID,session.AnimeID,m.ChatShared.ChatID)
 if err:=s.enqueueShare(ctx,db,m.From.ID,m.ChatShared.ChatID,key);err!=nil{
  return s.sendText(ctx,m.Chat.ID,"<i>Share could not be queued: "+escapeHTML(err.Error())+"</i>",nil)
 }
 total,err:=db.Collection("anime").CountDocuments(ctx,bson.M{})
 if err==nil{
  _,_=db.Collection("telegram_share_jobs").UpdateOne(ctx,bson.M{"_id":key},
   bson.M{"$set":bson.M{"panel_chat_id":m.Chat.ID,"panel_message_id":session.MessageID,"total":total}})
 }
 s.clearSession(ctx,db,m.From.ID)
 for _,mid:=range []int64{m.MessageID,session.PromptID}{
  if mid>0{_=s.telegram(ctx,"deleteMessage",bson.M{"chat_id":m.Chat.ID,"message_id":mid},nil)}
 }
 _=s.sendText(ctx,m.Chat.ID,"\u200e",bson.M{"remove_keyboard":true})
 if session.MessageID>0{
  return s.editText(ctx,m.Chat.ID,session.MessageID,legacyShareStatus("Processing...",0,total),nil)
 }
 return nil
}
func legacyShareStatus(state string,sent,total int64)string{
 return fmt.Sprintf("<b>Export All Saved Anime Search Results</b> <i>In any selected chats:</i>\n\n<b><i>%s</i></b>\n<i>%d / %d sent</i>",state,sent,total)
}

func(s *apiServer)animeEditCallback(ctx context.Context,db *mongo.Database,q tgCallback)error{
 parts:=strings.Split(q.Data,":");if len(parts)<2{return s.answerCallback(ctx,q.ID,"Invalid anime.",true)}
 id:=parts[1];if n,err:=strconv.ParseInt(id,10,64);err!=nil||n<=0{return s.answerCallback(ctx,q.ID,"Invalid anime.",true)}
 var record bson.M;if err:=db.Collection("anime").FindOne(ctx,bson.M{"id":id}).Decode(&record);err!=nil{if errors.Is(err,mongo.ErrNoDocuments){return s.answerCallback(ctx,q.ID,"Anime record not found.",true)};return err}
 page:=0;if len(parts)>2{if n,err:=strconv.Atoi(parts[2]);err==nil&&n>=0&&n<10000{page=n}}
 stage,prompt:="anime_link","Send the Fixed Button URL for this anime."
 if parts[0]=="replace"{stage,prompt="replace_post","Send the replacement anime post. The existing record will be retained until the new post and link are saved."}
 _=s.answerCallback(ctx,q.ID,"",false)
 return s.sendLegacyOwnerPrompt(ctx,db,q.From.ID,botSession{Stage:stage,ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID,AnimeID:id,Page:page},prompt)
}
func(s *apiServer)handleAnimeEditInput(ctx context.Context,db *mongo.Database,m tgMessage,session botSession)(bool,error){
 if session.Stage!="anime_link"&&session.Stage!="replace_post"&&session.Stage!="replace_url"{return false,nil};if session.ChatID!=m.Chat.ID{return true,nil}
 if session.Stage=="replace_post"{
  var result struct{Result tgSentMessage `json:"result"`}
  if err:=s.telegram(ctx,"copyMessage",bson.M{"chat_id":os.Getenv("DATA_CHANNEL"),"from_chat_id":m.Chat.ID,"message_id":m.MessageID},&result);err!=nil{return true,err}
  if result.Result.MessageID<=0{return true,errors.New("Telegram did not return a copied post ID")}
  session.Stage="replace_url";session.Names=[]string{strconv.FormatInt(result.Result.MessageID,10)}
  return true,s.sendLegacyOwnerPrompt(ctx,db,m.From.ID,session,"Now send the link for Fixed Button.")
 }
 value:=strings.TrimSpace(m.Text);if !validButtonURL(value){return true,s.sendLegacyOwnerPrompt(ctx,db,m.From.ID,session,"<i>Send a valid http:// or https:// link.</i>")}
 var previous bson.M;if err:=db.Collection("anime").FindOne(ctx,bson.M{"id":session.AnimeID}).Decode(&previous);err!=nil{if errors.Is(err,mongo.ErrNoDocuments){return true,s.sendLegacyOwnerPrompt(ctx,db,m.From.ID,session,"<i>Anime record not found. Please reopen its details.</i>")};return true,err}
 cfg,err:=loadBotConfig(ctx,db,"result_buttons");if err!=nil{return true,err};label:=fixedButtonLabel(cfg)
 newID:=session.AnimeID;if session.Stage=="replace_url"{if len(session.Names)!=1{return true,errors.New("replacement session is invalid")};newID=session.Names[0]}
 postID,err:=strconv.ParseInt(newID,10,64);if err!=nil||postID<=0{return true,errors.New("replacement post ID is invalid")}
 markup:=tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:label,URL:value}}}}
 if err:=s.telegram(ctx,"editMessageReplyMarkup",bson.M{"chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID,"reply_markup":markup},nil);err!=nil{return true,err}
 // Match the previous state to avoid silently clobbering another owner's edit.
 filter:=bson.M{"_id":previous["_id"],"id":session.AnimeID};if old,ok:=previous["link"];ok{filter["link"]=old}else{filter["link"]=bson.M{"$exists":false}}
 result,err:=db.Collection("anime").UpdateOne(ctx,filter,bson.M{"$set":bson.M{"id":newID,"link":value,"updated_at":time.Now().UTC()}})
 if err!=nil||result.MatchedCount!=1{
  if session.Stage=="anime_link"{old:=configText(previous,"link");rollback:=tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{}};if validButtonURL(old){rollback.InlineKeyboard=[][]tgKeyboardButton{{{Text:label,URL:old}}}}
   rollbackCtx,cancel:=context.WithTimeout(context.WithoutCancel(ctx),5*time.Second);_=s.telegram(rollbackCtx,"editMessageReplyMarkup",bson.M{"chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID,"reply_markup":rollback},nil);cancel()
  }
  return true,s.sendLegacyOwnerPrompt(ctx,db,m.From.ID,session,"<i>Could not update the Fixed Button link. Please try again.</i>")
 }
 // Keep replaced source posts for rollback; never delete them on a failed UI edit.
 s.invalidateBotSearchIndex()
 s.finishLegacyOwnerInput(ctx,db,m,session)
 if session.Stage=="anime_link"{
  text:="<b><u>FIXED LINK SAVED</u></b>\n\n<i>This anime's Fixed Button URL has been saved.</i>"
  back:=tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{legacyBack("back to anime",fmt.Sprintf("anime:%s:%d",session.AnimeID,session.Page))}}}
  return true,s.editText(ctx,m.Chat.ID,session.MessageID,text,back)
 }
 // Python updated the original management panel and removed the transient prompts.
 return true,s.editText(ctx,m.Chat.ID,session.MessageID,"✨ Replacement saved successfully.",nil)
}

func boundedLabel(s string)bool{return strings.TrimSpace(s)!=""&&utf8.RuneCountInString(strings.TrimSpace(s))<=64}
func deterministicJobID(kind string,chatID,messageID int64)string{sum:=sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d",kind,chatID,messageID)));return kind+":"+hex.EncodeToString(sum[:])}
func insertDurableJob(ctx context.Context,coll *mongo.Collection,id string,fields bson.M)error{
 _,err:=coll.UpdateOne(ctx,bson.M{"_id":id},bson.M{"$setOnInsert":fields},options.Update().SetUpsert(true));return err
}
