package main

import (
 "context"
 "fmt"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo"
)

// Keep the original settings panel in place: Python 9242119 sent owner inputs
// as a separate italic prompt, without injecting additional inline buttons.
func (s *apiServer)sendLegacyOwnerPrompt(ctx context.Context,db *mongo.Database,userID int64,session botSession,text string)error{
 if session.PromptID>0{
  _=s.telegram(ctx,"deleteMessage",bson.M{"chat_id":session.ChatID,"message_id":session.PromptID},nil)
 }
 var sent struct{Result tgSentMessage `json:"result"`}
 err:=s.telegram(ctx,"sendMessage",bson.M{
  "chat_id":session.ChatID,"text":legacyUI(text),"parse_mode":"HTML","disable_web_page_preview":true,
  "protect_content":!s.botOwner(session.ChatID),
 },&sent)
 if err!=nil{return err}
 if sent.Result.MessageID>0{session.PromptID=sent.Result.MessageID}
 return s.saveSession(ctx,db,userID,session)
}

// The Python interface removes transient prompts and typed input once the
// previous settings panel has been updated. These are best-effort UI cleanups.
func(s *apiServer)finishLegacyOwnerInput(ctx context.Context,db *mongo.Database,m tgMessage,session botSession){
 if m.From!=nil{s.clearSession(ctx,db,m.From.ID)}
 for _,id:=range []int64{session.PromptID,m.MessageID}{
  if id<=0||id==session.MessageID{continue}
  _=s.telegram(ctx,"deleteMessage",bson.M{"chat_id":m.Chat.ID,"message_id":id},nil)
 }
}
func(s *apiServer)sendLegacyOwnerPanel(ctx context.Context,db *mongo.Database,userID int64,chatID int64,text string,markup any,stage string)(botSession,error){
 var sent struct{Result tgSentMessage `json:"result"`}
 payload:=bson.M{"chat_id":chatID,"text":legacyUI(text),"parse_mode":"HTML","disable_web_page_preview":true,"protect_content":!s.botOwner(chatID)}
 if markup!=nil{payload["reply_markup"]=markup}
 if err:=s.telegram(ctx,"sendMessage",payload,&sent);err!=nil{return botSession{},err}
 session:=botSession{Stage:stage,ChatID:chatID,MessageID:sent.Result.MessageID}
 if stage!=""{if err:=s.saveSession(ctx,db,userID,session);err!=nil{return botSession{},fmt.Errorf("save owner panel session: %w",err)}}
 return session,nil
}

func legacyDeleteCommand(command string)bool{switch command{case "start","settings","commands","setstart","add","show","broadcast","pbroadcast","share":return true};return false}
