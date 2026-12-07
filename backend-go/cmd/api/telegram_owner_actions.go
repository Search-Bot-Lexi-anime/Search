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

func resultSettingsMarkup()tgReplyMarkup{return tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
 {{Text:"Fixed button",CallbackData:"resultcfg:fixed"},{Text:"Toggle custom",CallbackData:"resultcfg:custom_toggle"}},
 {{Text:"Configure custom",CallbackData:"resultcfg:custom_edit"}},{{Text:"Back",CallbackData:"resultcfg:back"}},
}}}
func fixedSettingsMarkup()tgReplyMarkup{return tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
 {{Text:"Edit",CallbackData:"resultcfg:fixed_edit"},{Text:"See",CallbackData:"resultcfg:fixed_see"}},
 {{Text:"Default",CallbackData:"resultcfg:fixed_default"}},{{Text:"Back",CallbackData:"resultcfg:home"}},
}}}
func fixedButtonLabel(cfg bson.M)string{label:=configText(cfg,"fixed_button_text");if label==""{label="\u00b7 WATCH NOW \u00b7"};return label}
func(s *apiServer)showResultSettings(ctx context.Context,db *mongo.Database,chatID,messageID int64,fixed bool)error{
 cfg,err:=loadBotConfig(ctx,db,"result_buttons");if err!=nil{return err};text:=fmt.Sprintf("<b>RESULT BUTTONS</b>\nFixed label: %s\nCustom button enabled: %t",escapeHTML(fixedButtonLabel(cfg)),cfg["custom_enabled"]==true);markup:=resultSettingsMarkup()
 if fixed{text="<b>FIXED BUTTON</b>\nCurrent label: "+escapeHTML(fixedButtonLabel(cfg));markup=fixedSettingsMarkup()}
 return s.editText(ctx,chatID,messageID,text,markup)
}
func(s *apiServer)resultSettingsCallback(ctx context.Context,db *mongo.Database,q tgCallback)error{
 action:=strings.TrimPrefix(q.Data,"resultcfg:");cfg,err:=loadBotConfig(ctx,db,"result_buttons");if err!=nil{return err}
 if action=="fixed_see"{return s.answerCallback(ctx,q.ID,shortRunes(fixedButtonLabel(cfg),190),true)}
 _=s.answerCallback(ctx,q.ID,"",false);s.clearSession(ctx,db,q.From.ID)
 switch action{
 case "back":return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"<b>LEXI ANIME SETTINGS</b>",settingsMarkup())
 case "home":return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,false)
 case "fixed":return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,true)
 case "fixed_default":if err:=saveBotConfig(ctx,db,"result_buttons",bson.M{"$unset":bson.M{"fixed_button_text":""}});err!=nil{return err};return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,true)
 case "custom_toggle":if cfg["custom_enabled"]==true{if err:=saveBotConfig(ctx,db,"result_buttons",bson.M{"$set":bson.M{"custom_enabled":false}});err!=nil{return err};return s.showResultSettings(ctx,db,q.Message.Chat.ID,q.Message.MessageID,false)};fallthrough
 case "custom_edit":
  if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:"custom_label",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID});err!=nil{return err}
  return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"Send the custom button label (1-64 characters).",tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:"Cancel",CallbackData:"resultcfg:home"}}}})
 case "fixed_edit":
  if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:"fixed_label",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID});err!=nil{return err}
  return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"Send the fixed button label (1-64 characters).",tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:"Cancel",CallbackData:"resultcfg:fixed"}}}})
 default:return s.answerCallback(ctx,q.ID,"Unknown setting.",true)
 }
}

func shareRequestIDs(messageID,userID int64)[]int32{
 base:=(messageID%1000000000*2+userID%100000)%2000000000
 if base<0{base=-base};return []int32{int32(base+1),int32(base+2)}
}
func sharePickerMarkup(ids []int32)any{
 rights:=bson.M{"is_anonymous":false,"can_manage_chat":true,"can_delete_messages":false,"can_manage_video_chats":false,"can_restrict_members":false,"can_promote_members":false,"can_change_info":false,"can_invite_users":false,"can_post_stories":false,"can_edit_stories":false,"can_delete_stories":false}
 rows:=[]any{};for i,label:=range []string{"Channel","Group"}{rows=append(rows,bson.M{"text":label,"request_chat":bson.M{"request_id":ids[i],"chat_is_channel":i==0,"user_administrator_rights":rights}})}
 return bson.M{"keyboard":[]any{rows},"resize_keyboard":true,"one_time_keyboard":true,"input_field_placeholder":"Select a destination chat"}
}
func shareSelectionAllowed(session botSession,m tgMessage,now time.Time)bool{
 if m.ChatShared==nil||m.From==nil||session.Stage!="share_select"||session.ChatID!=m.Chat.ID||m.Chat.Type!="private"||session.UpdatedAt.IsZero()||now.Sub(session.UpdatedAt)>15*time.Minute{return false}
 for _,id:=range session.RequestIDs{if id==m.ChatShared.RequestID&&m.ChatShared.ChatID!=0{return true}};return false
}
func(s *apiServer)openSharePicker(ctx context.Context,db *mongo.Database,m tgMessage)error{
 ids:=shareRequestIDs(m.MessageID,m.From.ID)
 if err:=s.saveSession(ctx,db,m.From.ID,botSession{Stage:"share_select",ChatID:m.Chat.ID,AnimeID:strconv.FormatInt(m.MessageID,10),RequestIDs:ids});err!=nil{return err}
 return s.sendText(ctx,m.Chat.ID,"<b>Export All Saved Anime Search Results</b>\nSelect a destination chat below.",sharePickerMarkup(ids))
}
func(s *apiServer)acceptShareSelection(ctx context.Context,db *mongo.Database,m tgMessage)error{
 if m.From==nil||!s.botOwner(m.From.ID)||m.Chat.Type!="private"{return nil};session,ok:=s.getSession(ctx,db,m.From.ID)
 if !ok||!shareSelectionAllowed(session,m,time.Now().UTC()){return s.sendText(ctx,m.Chat.ID,"This chat selection has expired. Use /share again.",bson.M{"remove_keyboard":true})}
 key:=fmt.Sprintf("share:%d:%s:%d",m.From.ID,session.AnimeID,m.ChatShared.ChatID)
 if err:=s.enqueueShare(ctx,db,m.From.ID,m.ChatShared.ChatID,key);err!=nil{return s.sendText(ctx,m.Chat.ID,"Share could not be queued: "+escapeHTML(err.Error()),nil)}
 s.clearSession(ctx,db,m.From.ID)
 return s.sendText(ctx,m.Chat.ID,"Share export queued. Saved posts will be copied in resumable batches.",bson.M{"remove_keyboard":true})
}

func(s *apiServer)animeEditCallback(ctx context.Context,db *mongo.Database,q tgCallback)error{
 parts:=strings.Split(q.Data,":");if len(parts)<2{return s.answerCallback(ctx,q.ID,"Invalid anime.",true)}
 id:=parts[1];if n,err:=strconv.ParseInt(id,10,64);err!=nil||n<=0{return s.answerCallback(ctx,q.ID,"Invalid anime.",true)}
 var record bson.M;if err:=db.Collection("anime").FindOne(ctx,bson.M{"id":id}).Decode(&record);err!=nil{if errors.Is(err,mongo.ErrNoDocuments){return s.answerCallback(ctx,q.ID,"Anime record not found.",true)};return err}
 stage,prompt:="anime_link","Send the new Fixed Button URL (http:// or https://)."
 if parts[0]=="replace"{stage,prompt="replace_post","Send the replacement anime post. The existing record will be retained until the new post and link are saved."}
 if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:stage,ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID,AnimeID:id});err!=nil{return err}
 _=s.answerCallback(ctx,q.ID,"",false);return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,prompt,tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:"Cancel",CallbackData:"anime:"+id+":0"}}}})
}
func(s *apiServer)handleAnimeEditInput(ctx context.Context,db *mongo.Database,m tgMessage,session botSession)(bool,error){
 if session.Stage!="anime_link"&&session.Stage!="replace_post"&&session.Stage!="replace_url"{return false,nil};if session.ChatID!=m.Chat.ID{return true,nil}
 if session.Stage=="replace_post"{
  var result struct{Result tgSentMessage `json:"result"`}
  if err:=s.telegram(ctx,"copyMessage",bson.M{"chat_id":os.Getenv("DATA_CHANNEL"),"from_chat_id":m.Chat.ID,"message_id":m.MessageID},&result);err!=nil{return true,err}
  if result.Result.MessageID<=0{return true,errors.New("Telegram did not return a copied post ID")}
  session.Stage="replace_url";session.Names=[]string{strconv.FormatInt(result.Result.MessageID,10)}
  if err:=s.saveSession(ctx,db,m.From.ID,session);err!=nil{return true,err}
  return true,s.sendText(ctx,m.Chat.ID,"Now send the Fixed Button URL for the replacement post.",nil)
 }
 value:=strings.TrimSpace(m.Text);if !validButtonURL(value){return true,s.sendText(ctx,m.Chat.ID,"Send a valid http:// or https:// URL.",nil)}
 var previous bson.M;if err:=db.Collection("anime").FindOne(ctx,bson.M{"id":session.AnimeID}).Decode(&previous);err!=nil{return true,err}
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
  if err!=nil{return true,err};return true,errors.New("the anime record changed during this edit; reopen its details")
 }
 // Keep replaced source posts for rollback; never delete them on a failed UI edit.
 s.clearSession(ctx,db,m.From.ID);return true,s.sendText(ctx,m.Chat.ID,"Anime post and Fixed Button saved successfully.",tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:"Back to anime",CallbackData:"anime:"+newID+":0"}}}})
}

func boundedLabel(s string)bool{return strings.TrimSpace(s)!=""&&utf8.RuneCountInString(strings.TrimSpace(s))<=64}
func deterministicJobID(kind string,chatID,messageID int64)string{sum:=sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d",kind,chatID,messageID)));return kind+":"+hex.EncodeToString(sum[:])}
func insertDurableJob(ctx context.Context,coll *mongo.Collection,id string,fields bson.M)error{
 _,err:=coll.UpdateOne(ctx,bson.M{"_id":id},bson.M{"$setOnInsert":fields},options.Update().SetUpsert(true));return err
}
