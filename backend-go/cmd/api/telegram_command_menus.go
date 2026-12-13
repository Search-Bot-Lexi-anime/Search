package main
import(
 "context"
 "errors"
 "sort"
 "strconv"
)
type legacyBotCommand struct{Command string `json:"command"`;Description string `json:"description"`}
func legacyDefaultCommands()[]legacyBotCommand{
 return []legacyBotCommand{{Command:"start",Description:legacySmallCaps("Start the adventure ✨")}}
}
func legacyOwnerCommands()[]legacyBotCommand{
 result:=append([]legacyBotCommand{},legacyDefaultCommands()...)
 for _,pair:=range [][2]string{
  {"settings","Open bot settings"},
  {"add","Add anime record"},
  {"show","Show anime records"},
  {"all_ids","List saved anime catalogue chat IDs"},
  {"anime_list","List all added anime A to Z"},
  {"broadcast","Broadcast a message"},
  {"pbroadcast","Broadcast and pin a message"},
  {"exportassets","Export all anime images as JPG archives"},
  {"exportposters","Export catalogue posters in ZIP parts"},
  {"refreshassets","Refresh verified anime artwork"},
  {"share","Export saved anime posts to a chat"},
  {"cancel","Cancel ongoing share export"},
  {"commands","Open bot settings"},
  {"setstart","Configure the start message"},
 }{result=append(result,legacyBotCommand{Command:pair[0],Description:legacySmallCaps(pair[1])})}
 return result
}
func legacyCommandsMatch(a,b []legacyBotCommand)bool{
 if len(a)!=len(b){return false}
 for i:=range a{if a[i]!=b[i]{return false}}
 return true
}
func(s *apiServer)syncLegacyCommandScope(ctx context.Context,scope map[string]any,commands []legacyBotCommand)error{
 var current struct{Result []legacyBotCommand `json:"result"`}
 if err:=s.telegram(ctx,"getMyCommands",map[string]any{"scope":scope},&current);err!=nil{return errors.New("Telegram command menu check failed")}
 if legacyCommandsMatch(current.Result,commands){return nil}
 if err:=s.telegram(ctx,"setMyCommands",map[string]any{"scope":scope,"commands":commands},nil);err!=nil{return errors.New("Telegram command menu update failed")}
 return nil
}
func(s *apiServer)syncLegacyCommandMenus(ctx context.Context)error{
 if err:=s.syncLegacyCommandScope(ctx,map[string]any{"type":"default"},legacyDefaultCommands());err!=nil{return err}
 ownerIDs:=make([]int64,0,len(s.owners))
 for raw:=range s.owners{if id,err:=strconv.ParseInt(raw,10,64);err==nil&&id>0{ownerIDs=append(ownerIDs,id)}}
 sort.Slice(ownerIDs,func(i,j int)bool{return ownerIDs[i]<ownerIDs[j]})
 for _,id:=range ownerIDs{
  if err:=s.syncLegacyCommandScope(ctx,map[string]any{"type":"chat","chat_id":id},legacyOwnerCommands());err!=nil{return err}
 }
 return nil
}
