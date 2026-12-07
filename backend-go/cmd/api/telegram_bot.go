package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"sort"

	"golang.org/x/text/unicode/norm"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type tgUser struct { ID int64 `json:"id"`; IsBot bool `json:"is_bot"`; FirstName string `json:"first_name"`; Username string `json:"username"` }
type tgChat struct { ID int64 `json:"id"`; Type string `json:"type"` }
type tgMessage struct {
	MessageID int64 `json:"message_id"`
	From *tgUser `json:"from"`
	Chat tgChat `json:"chat"`
	Text string `json:"text"`
	Caption string `json:"caption"`
	ReplyToMessage *tgMessage `json:"reply_to_message"`
	ReplyMarkup struct { InlineKeyboard [][]struct { URL string `json:"url"`; Text string `json:"text"` } `json:"inline_keyboard"` } `json:"reply_markup"`
	ForwardFromChat *tgChat `json:"forward_from_chat"`
	ForwardFromMessageID int64 `json:"forward_from_message_id"`
	ForwardOrigin struct { Type string `json:"type"`; Chat struct { ID int64 `json:"id"` } `json:"chat"`; MessageID int64 `json:"message_id"` } `json:"forward_origin"`
	Entities []struct{Type string `json:"type"`; Offset int `json:"offset"`; Length int `json:"length"`} `json:"entities"`
}
type tgCallback struct { ID string `json:"id"`; From tgUser `json:"from"`; Message *tgMessage `json:"message"`; Data string `json:"data"` }
type tgSentMessage struct { MessageID int64 `json:"message_id"` }
type tgKeyboardButton struct { Text string `json:"text"`; URL string `json:"url,omitempty"`; CallbackData string `json:"callback_data,omitempty"` }
type tgReplyMarkup struct { InlineKeyboard [][]tgKeyboardButton `json:"inline_keyboard"` }
type botSession struct { Stage string `bson:"stage" json:"stage"`; Names []string `bson:"names,omitempty" json:"names,omitempty"`; AnimeID string `bson:"anime_id,omitempty" json:"anime_id,omitempty"`; ChatID int64 `bson:"chat_id" json:"chat_id"`; MessageID int64 `bson:"message_id,omitempty" json:"message_id,omitempty"`; UpdatedAt time.Time `bson:"updated_at" json:"updated_at"` }

func (s *apiServer) sendText(ctx context.Context, chatID int64, text string, markup any) error {
	payload:=map[string]any{"chat_id":chatID,"text":text,"parse_mode":"HTML","disable_web_page_preview":true}
	if markup!=nil { payload["reply_markup"]=markup }
	return callTelegram(ctx,s.botToken,"sendMessage",payload,nil)
}
func (s *apiServer) editText(ctx context.Context, chatID,messageID int64,text string,markup any) error {
	payload:=map[string]any{"chat_id":chatID,"message_id":messageID,"text":text,"parse_mode":"HTML","disable_web_page_preview":true}
	if markup!=nil { payload["reply_markup"]=markup }
	return callTelegram(ctx,s.botToken,"editMessageText",payload,nil)
}
func (s *apiServer) answerCallback(ctx context.Context,id,text string,alert bool) error {
	return callTelegram(ctx,s.botToken,"answerCallbackQuery",map[string]any{"callback_query_id":id,"text":text,"show_alert":alert},nil)
}
func (s *apiServer) botOwner(id int64) bool { _,ok:=s.owners[strconv.FormatInt(id,10)]; return ok }
func (s *apiServer) saveSession(ctx context.Context,db *mongo.Database,userID int64,session botSession) error {
	session.UpdatedAt=time.Now().UTC()
	_,err:=db.Collection("owner_sessions").UpdateOne(ctx,bson.M{"_id":fmt.Sprintf("go:%d",userID)},bson.M{"$set":bson.M{"data":session,"expires_at":session.UpdatedAt.Add(24*time.Hour),"updated_at":session.UpdatedAt}},options.Update().SetUpsert(true))
	return err
}
func (s *apiServer) getSession(ctx context.Context,db *mongo.Database,userID int64)(botSession,bool){
	var doc struct{Data botSession `bson:"data"`;Expires time.Time `bson:"expires_at"`}
	err:=db.Collection("owner_sessions").FindOne(ctx,bson.M{"_id":fmt.Sprintf("go:%d",userID)}).Decode(&doc)
	if err!=nil||(!doc.Expires.IsZero()&&doc.Expires.Before(time.Now())) { return botSession{},false }; return doc.Data,true
}
func (s *apiServer) clearSession(ctx context.Context,db *mongo.Database,userID int64){ _,_=db.Collection("owner_sessions").DeleteOne(ctx,bson.M{"_id":fmt.Sprintf("go:%d",userID)}) }
func splitBotCommand(text string)(string,string){
	fields:=strings.Fields(strings.TrimSpace(text));if len(fields)==0{return "",""}
	command:=strings.TrimPrefix(fields[0],"/");if i:=strings.Index(command,"@");i>=0{command=command[:i]}
	arg:="";if len(fields)>1{arg=strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text),fields[0]))};return strings.ToLower(command),arg
}
func (s *apiServer) processBotMessage(ctx context.Context,db *mongo.Database,m tgMessage) error {
	if m.From==nil||m.From.IsBot||m.Chat.ID==0{return nil}
	userID:=m.From.ID
	if m.Chat.Type=="private" { _,_=db.Collection("users").UpdateOne(ctx,bson.M{"_id":fmt.Sprintf("user:%d",userID)},bson.M{"$set":bson.M{"active":true,"updated_at":time.Now().UTC()},"$setOnInsert":bson.M{"created_at":time.Now().UTC()}},options.Update().SetUpsert(true)) }
	text:=strings.TrimSpace(m.Text);if text=="" { text=strings.TrimSpace(m.Caption) }
	if strings.HasPrefix(text,"/") {
		command,arg:=splitBotCommand(text)
		switch command {
		case "start":
			if m.Chat.Type=="private" {
				var cfg bson.M
				_ = db.Collection("bot_settings").FindOne(ctx,bson.M{"_id":"start_message"}).Decode(&cfg)
				body:=fmt.Sprint(cfg["text"])
				if body==""||body=="<nil>" { body="<b>Welcome!</b> I'm Lexi Anime. Send an anime title to search the saved catalogue.\n\nUse /commands to see available commands." }
				body=strings.ReplaceAll(body,"{first_name}",escapeHTML(m.From.FirstName))
				return s.sendText(ctx,m.Chat.ID,body,nil)
			}
			return nil
		case "help":
			guide := `<b>LEXI ANIME</b>
Send an anime title to search the catalogue.
/start — welcome message
/help — this guide`
			if s.botOwner(userID) { guide += `

<b>Owner commands</b>
/commands — settings
/add — save anime
/show — saved anime
/broadcast — broadcast
/pbroadcast — pinned broadcast
/setstart — edit welcome
/share &lt;chat_id&gt; — share catalogue
/cancel — cancel pending edit` }
			return s.sendText(ctx,m.Chat.ID,guide,nil)
		case "commands","settings":
			if !s.botOwner(userID)||m.Chat.Type!="private" { return s.sendText(ctx,m.Chat.ID,"Owner-only command.",nil) }
			return s.sendText(ctx,m.Chat.ID,"<b>LEXI ANIME SETTINGS</b>\nChoose an action:",tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
				{{Text:"Add anime",CallbackData:"settings:add"},{Text:"Saved anime",CallbackData:"settings:show"}},
				{{Text:"Start message",CallbackData:"settings:start"},{Text:"Result buttons",CallbackData:"settings:results"}},
				{{Text:"Broadcast",CallbackData:"settings:broadcast"}},
			}})
		case "add":
			if !s.botOwner(userID)||m.Chat.Type!="private" { return s.sendText(ctx,m.Chat.ID,"Owner-only command.",nil) }
			if err:=s.saveSession(ctx,db,userID,botSession{Stage:"add_names",ChatID:m.Chat.ID});err!=nil{return err};return s.sendText(ctx,m.Chat.ID,"<b>ADD ANIME</b>\nSend alternate anime names separated by commas or new lines.",nil)
		case "show":
			if !s.botOwner(userID)||m.Chat.Type!="private" { return s.sendText(ctx,m.Chat.ID,"Owner-only command.",nil) }
			return s.showAnimePage(ctx,db,m.Chat.ID,0)
		case "broadcast","pbroadcast":
			if !s.botOwner(userID)||m.Chat.Type!="private" { return s.sendText(ctx,m.Chat.ID,"Owner-only command.",nil) }
			pin:=command=="pbroadcast"
			if m.ReplyToMessage!=nil { if err:=s.enqueueBroadcast(ctx,db,m.ReplyToMessage.Chat.ID,m.ReplyToMessage.MessageID,pin);err!=nil{return err};return s.sendText(ctx,m.Chat.ID,"Broadcast queued. Delivery is running in the background.",nil) }
			if err:=s.saveSession(ctx,db,userID,botSession{Stage:"broadcast_wait",ChatID:m.Chat.ID,MessageID:0,AnimeID:strconv.FormatBool(pin)});err!=nil{return err}
			if pin{return s.sendText(ctx,m.Chat.ID,"Send the message to broadcast and pin. Its media and formatting will be copied.",nil)}
			return s.sendText(ctx,m.Chat.ID,"Send the message to broadcast. Its media and formatting will be copied.",nil)
		case "setstart":
			if !s.botOwner(userID)||m.Chat.Type!="private" { return s.sendText(ctx,m.Chat.ID,"Owner-only command.",nil) }
			if err:=s.saveSession(ctx,db,userID,botSession{Stage:"start_text",ChatID:m.Chat.ID});err!=nil{return err}
			return s.sendText(ctx,m.Chat.ID,"Send the new start-message text.",nil)
		case "share":
			if !s.botOwner(userID)||m.Chat.Type!="private" { return s.sendText(ctx,m.Chat.ID,"Owner-only command.",nil) }
			destination,err:=strconv.ParseInt(strings.TrimSpace(arg),10,64)
			if err!=nil||destination==0{return s.sendText(ctx,m.Chat.ID,"Usage: /share <destination_chat_id> (for example, -1001234567890).",nil)}
			if err:=s.enqueueShare(ctx,db,userID,destination);err!=nil{return s.sendText(ctx,m.Chat.ID,"Share could not be queued: "+escapeHTML(err.Error()),nil)}
			return s.sendText(ctx,m.Chat.ID,"Share export queued. Saved anime posts will be copied to the destination in batches.",nil)
		case "cancel":
			if !s.botOwner(userID)||m.Chat.Type!="private" { return s.sendText(ctx,m.Chat.ID,"Owner-only command.",nil) }
			s.clearSession(ctx,db,userID)
			return s.sendText(ctx,m.Chat.ID,"Current owner action cancelled. No pending staged changes were applied.",nil)
		case "refreshassets","exportposters","exportassets":
			if !s.botOwner(userID)||m.Chat.Type!="private" { return s.sendText(ctx,m.Chat.ID,"Owner-only command.",nil) }
			return s.sendText(ctx,m.Chat.ID,"This workflow is still being migrated to Go.",nil)
		default:
			return nil
		}
	}
	if s.botOwner(userID)&&m.Chat.Type=="private" {
		if session,ok:=s.getSession(ctx,db,userID);ok {
			switch session.Stage {
			case "start_text":
				if strings.TrimSpace(text)==""{return s.sendText(ctx,m.Chat.ID,"Send a non-empty start message.",nil)}
				_,err:=db.Collection("bot_settings").UpdateOne(ctx,bson.M{"_id":"start_message"},bson.M{"$set":bson.M{"text":text}},options.Update().SetUpsert(true));if err!=nil{return err}
				s.clearSession(ctx,db,userID);return s.sendText(ctx,m.Chat.ID,"Start message saved.",nil)
			case "fixed_label":
				label:=strings.TrimSpace(text);if label==""||len(label)>64{return s.sendText(ctx,m.Chat.ID,"Label must be 1–64 characters.",nil)}
				_,err:=db.Collection("bot_settings").UpdateOne(ctx,bson.M{"_id":"result_buttons"},bson.M{"$set":bson.M{"fixed_button_text":label}},options.Update().SetUpsert(true));if err!=nil{return err}
				s.clearSession(ctx,db,userID);return s.sendText(ctx,m.Chat.ID,"Fixed result-button label saved.",nil)
			case "custom_label":
				label:=strings.TrimSpace(text);if label==""||len(label)>64{return s.sendText(ctx,m.Chat.ID,"Label must be 1–64 characters.",nil)}
				session.Stage="custom_url";session.Names=[]string{label};if err:=s.saveSession(ctx,db,userID,session);err!=nil{return err}
				return s.sendText(ctx,m.Chat.ID,"Now send the custom button URL.",nil)
			case "custom_url":
				if !strings.HasPrefix(text,"https://")&&!strings.HasPrefix(text,"http://"){return s.sendText(ctx,m.Chat.ID,"Send a valid http:// or https:// URL.",nil)}
				label:="Custom";if len(session.Names)>0{label=session.Names[0]}
				_,err:=db.Collection("bot_settings").UpdateOne(ctx,bson.M{"_id":"result_buttons"},bson.M{"$set":bson.M{"custom_enabled":true,"custom_button_text":label,"custom_button_url":text}},options.Update().SetUpsert(true));if err!=nil{return err}
				s.clearSession(ctx,db,userID);return s.sendText(ctx,m.Chat.ID,"Custom result button saved and enabled.",nil)
			case "add_names":
				names:=splitAliases(text);if len(names)==0{return s.sendText(ctx,m.Chat.ID,"Send anime names separated by commas or new lines.",nil)}
				for _,name:=range names{
					pattern:="(^|,\\s*)"+regexp.QuoteMeta(name)+"(\\s*,|$)"
					var existing struct{ID string `bson:"id"`;Key string `bson:"key"`}
					err:=db.Collection("anime").FindOne(ctx,bson.M{"key":bson.M{"$regex":pattern,"$options":"i"}}).Decode(&existing)
					if err==nil{postID,_:=strconv.ParseInt(existing.ID,10,64);if postID>0{_ = callTelegram(ctx,s.botToken,"copyMessage",map[string]any{"chat_id":m.Chat.ID,"from_chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID},nil)};return s.sendText(ctx,m.Chat.ID,"This anime is already saved: "+escapeHTML(existing.Key)+". The existing post has been sent to you.",nil)}
					if err!=nil&&!errors.Is(err,mongo.ErrNoDocuments){return err}
				}
				session.Stage="add_post";session.Names=names
				if err:=s.saveSession(ctx,db,userID,session);err!=nil{return err}
				return s.sendText(ctx,m.Chat.ID,"Now send the original anime post. The bot will copy it to the data channel.",nil)
			case "broadcast_wait":
				pin:=session.AnimeID=="true"
				if err:=s.enqueueBroadcast(ctx,db,m.Chat.ID,m.MessageID,pin);err!=nil{return err}
				s.clearSession(ctx,db,userID)
				return s.sendText(ctx,m.Chat.ID,"Broadcast queued. Delivery is running in the background.",nil)
			case "add_post":
				var copied struct { Result struct { MessageID int64 `json:"message_id"` } `json:"result"` }
				if err:=callTelegram(ctx,s.botToken,"copyMessage",map[string]any{"chat_id":os.Getenv("DATA_CHANNEL"),"from_chat_id":m.Chat.ID,"message_id":m.MessageID},&copied);err!=nil{return s.sendText(ctx,m.Chat.ID,"Could not copy this post to the data channel. Please try again.",nil)}
				if copied.Result.MessageID==0{return fmt.Errorf("Telegram copyMessage returned no message_id")}
				session.Stage="add_url";session.AnimeID=strconv.FormatInt(copied.Result.MessageID,10)
				if err:=s.saveSession(ctx,db,userID,session);err!=nil{return err}
				return s.sendText(ctx,m.Chat.ID,"Now send the Fixed Button URL (https://...).",nil)
			case "add_url":
				if !strings.HasPrefix(text,"https://")&&!strings.HasPrefix(text,"http://"){return s.sendText(ctx,m.Chat.ID,"Send a valid http:// or https:// Fixed Button URL.",nil)}
				postID,err:=strconv.ParseInt(session.AnimeID,10,64);if err!=nil{return fmt.Errorf("invalid staged data-channel post ID")}
				var cfg struct{FixedButtonText string `bson:"fixed_button_text"`}
				_ = db.Collection("bot_settings").FindOne(ctx,bson.M{"_id":"result_buttons"}).Decode(&cfg)
				label:=strings.TrimSpace(cfg.FixedButtonText);if label==""{label="· WATCH NOW ·"}
				markup:=tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:label,URL:text}}}}
				if err:=callTelegram(ctx,s.botToken,"editMessageReplyMarkup",map[string]any{"chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID,"reply_markup":markup},nil);err!=nil{return s.sendText(ctx,m.Chat.ID,"Could not set the Fixed Button on the copied post. Please retry.",nil)}
				_,err=db.Collection("anime").InsertOne(ctx,bson.M{"id":session.AnimeID,"key":strings.Join(session.Names,", "),"link":text,"created_at":time.Now().UTC()})
				if err!=nil{return s.sendText(ctx,m.Chat.ID,"The post was copied but the anime record could not be saved. Please retry /add.",nil)}
				s.clearSession(ctx,db,userID);return s.sendText(ctx,m.Chat.ID,"<b>Anime and Fixed Button saved successfully.</b>\n"+strings.Join(session.Names,", "),nil)
			}
		}
	}
	if text=="" { return nil }
	return s.deliverAnimeMatch(ctx,db,m.Chat.ID,text)
}
func splitAliases(value string)[]string{
	parts:=regexp.MustCompile(`[,\n]+`).Split(value,-1);out:=[]string{};seen:=map[string]bool{}
	for _,part:=range parts{v:=strings.TrimSpace(part);if v!=""&&!seen[strings.ToLower(v)]{seen[strings.ToLower(v)]=true;out=append(out,v);if len(out)>=30{break}}};return out
}
func (s *apiServer) deliverAnimeMatch(ctx context.Context,db *mongo.Database,chatID int64,query string)error{
	catalog,err:=db.Collection("anime").Find(ctx,bson.M{},options.Find().SetProjection(bson.M{"_id":0,"id":1,"key":1,"link":1}).SetLimit(3000))
	if err!=nil{return err};defer catalog.Close(ctx)
	type result struct{ID string `bson:"id"`;Key string `bson:"key"`;Link string `bson:"link"`}
	q:=cleanBotQuery(query);qWords:=searchWords(q);best:=result{};bestScore:=-1.0;bestCoverage:=0.0
	for catalog.Next(ctx){
		var row result;if catalog.Decode(&row)!=nil{continue}
		for _,alias:=range strings.Split(row.Key,","){
			candidate:=cleanBotQuery(alias);if candidate==""{continue}
			if candidate==q{best=row;bestScore=100;bestCoverage=1;break}
			cWords:=searchWords(candidate);if len(cWords)==0||len(qWords)==0{continue}
			matched:=0
			for _,qw:=range qWords{for _,cw:=range cWords{if qw==cw||(len([]rune(qw))>=4&&len([]rune(cw))>=4&&editRatio(qw,cw)>=88){matched++;break}}}
			coverage:=float64(matched)/float64(len(qWords))
			score:=maxScore(wRatio(q,candidate),editRatio(q,candidate),tokenSortRatio(q,candidate))
			if len(qWords)==1 {if len([]rune(qWords[0]))<4||coverage<1||score<90{continue}} else if coverage<0.67||score<82{continue}
			if coverage>bestCoverage||(coverage==bestCoverage&&score>bestScore){best=row;bestScore=score;bestCoverage=coverage}
		}
		if bestScore==100{break}
	}
	if catalog.Err()!=nil{return catalog.Err()};if best.ID==""{return nil}
	postID,_:=strconv.ParseInt(best.ID,10,64);if postID==0{return nil}
	return callTelegram(ctx,s.botToken,"copyMessage",map[string]any{"chat_id":chatID,"from_chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID,"reply_markup":resultButtonMarkup(ctx,db,best.Link)},nil)
}
func cleanBotQuery(value string)string{
	value=norm.NFKC.String(strings.ToLower(value));var b strings.Builder
	for _,r:=range value{if unicode.IsLetter(r)||unicode.IsNumber(r)||unicode.IsSpace(r){b.WriteRune(r)}else{b.WriteRune(' ')}}
	return strings.Join(strings.Fields(b.String())," ")
}
func searchWords(value string)[]string{out:=[]string{};for _,word:=range strings.Fields(value){if len([]rune(word))>=3{out=append(out,word)}};return out}
func editRatio(a,b string)float64{
	ar,br:=[]rune(a),[]rune(b);if len(ar)+len(br)==0{return 100};if len(ar)==0||len(br)==0{return 0}
	prev:=make([]int,len(br)+1);for j:=range prev{prev[j]=j}
	for i,ra:=range ar{cur:=make([]int,len(br)+1);cur[0]=i+1;for j,rb:=range br{cost:=0;if ra!=rb{cost=1};cur[j+1]=minInt(cur[j]+1,prev[j+1]+1,prev[j]+cost)};prev=cur}
	return 100*float64(len(ar)+len(br)-prev[len(br)])/float64(len(ar)+len(br))
}
func tokenSortRatio(a,b string)float64{aw,bw:=strings.Fields(a),strings.Fields(b);sort.Strings(aw);sort.Strings(bw);return editRatio(strings.Join(aw," "),strings.Join(bw," "))}
func wRatio(a,b string)float64{
	base:=editRatio(a,b);partial:=partialRatio(a,b)*0.90;sorted:=tokenSortRatio(a,b)*0.95
	return maxScore(base,partial,sorted)
}
func partialRatio(a,b string)float64{
	ar,br:=[]rune(a),[]rune(b);if len(ar)>len(br){ar,br=br,ar};if len(ar)==0{return 0};if len(ar)==len(br){return editRatio(string(ar),string(br))}
	best:=0.0;for i:=0;i+len(ar)<=len(br);i++{score:=editRatio(string(ar),string(br[i:i+len(ar)]));if score>best{best=score};if best==100{return best}};return best
}
func maxScore(values ...float64)float64{best:=0.0;for _,v:=range values{if v>best{best=v}};return best}
func normalizeSearch(v string)string{return cleanBotQuery(v)}
func tokenOverlap(a,b string)int{aw,bw:=strings.Fields(cleanBotQuery(a)),strings.Fields(cleanBotQuery(b));if len(aw)==0{return 0};hit:=0;for _,x:=range aw{for _,y:=range bw{if x==y{hit++;break}}};return hit*100/len(aw)}
func resultButtonMarkup(ctx context.Context,db *mongo.Database,link string)any{
	rows:=[][]tgKeyboardButton{}
	var cfg struct{Fixed string `bson:"fixed_button_text"`;CustomEnabled bool `bson:"custom_enabled"`;CustomText string `bson:"custom_button_text"`;CustomURL string `bson:"custom_button_url"`}
	_ = db.Collection("bot_settings").FindOne(ctx,bson.M{"_id":"result_buttons"}).Decode(&cfg)
	fixed:=strings.TrimSpace(cfg.Fixed);if fixed==""{fixed="· WATCH NOW ·"}
	if strings.HasPrefix(link,"http://")||strings.HasPrefix(link,"https://"){rows=append(rows,[]tgKeyboardButton{{Text:fixed,URL:link}})}
	if cfg.CustomEnabled&&(strings.HasPrefix(cfg.CustomURL,"http://")||strings.HasPrefix(cfg.CustomURL,"https://"))&&strings.TrimSpace(cfg.CustomText)!=""{rows=append(rows,[]tgKeyboardButton{{Text:cfg.CustomText,URL:cfg.CustomURL}})}
	if len(rows)==0{return nil};return tgReplyMarkup{InlineKeyboard:rows}
}
func buildAnimePage(ctx context.Context,db *mongo.Database,page int)(string,tgReplyMarkup,error){
	if page<0{page=0};limit:=10
	cur,err:=db.Collection("anime").Find(ctx,bson.M{},options.Find().SetProjection(bson.M{"_id":0,"id":1,"key":1}).SetSort(bson.D{{Key:"key",Value:1}}).SetSkip(int64(page*limit)).SetLimit(int64(limit+1)))
	if err!=nil{return "",tgReplyMarkup{},err};defer cur.Close(ctx)
	rows:=[]bson.M{};for cur.Next(ctx){var row bson.M;if cur.Decode(&row)==nil{rows=append(rows,row)}};if cur.Err()!=nil{return "",tgReplyMarkup{},cur.Err()}
	more:=len(rows)>limit;if more{rows=rows[:limit]};if len(rows)==0{return "No saved anime records yet.",tgReplyMarkup{},nil}
	buttons:=[][]tgKeyboardButton{};for _,row:=range rows{id:=fmt.Sprint(row["id"]);key:=fmt.Sprint(row["key"]);if len(key)>55{key=key[:55]+"…"};buttons=append(buttons,[]tgKeyboardButton{{Text:key,CallbackData:"anime:"+id+":"+strconv.Itoa(page)}})}
	nav:=[]tgKeyboardButton{};if page>0{nav=append(nav,tgKeyboardButton{Text:"‹ Previous",CallbackData:"page:"+strconv.Itoa(page-1)})};if more{nav=append(nav,tgKeyboardButton{Text:"Next ›",CallbackData:"page:"+strconv.Itoa(page+1)})};if len(nav)>0{buttons=append(buttons,nav)}
	return fmt.Sprintf("<b>SAVED ANIME</b> · Page %d",page+1),tgReplyMarkup{InlineKeyboard:buttons},nil
}
func (s *apiServer) showAnimePage(ctx context.Context,db *mongo.Database,chatID int64,page int)error{
	text,markup,err:=buildAnimePage(ctx,db,page);if err!=nil{return err};return s.sendText(ctx,chatID,text,markup)
}
func (s *apiServer) processBotCallback(ctx context.Context,db *mongo.Database,q tgCallback)error{
	if q.Message==nil{return s.answerCallback(ctx,q.ID,"Message unavailable",true)}
	if !s.botOwner(q.From.ID){return s.answerCallback(ctx,q.ID,"Owner only.",true)}
	parts:=strings.Split(q.Data,":")
	switch parts[0]{
	case "settings":
		if len(parts)<2{return s.answerCallback(ctx,q.ID,"Invalid action",true)}
		switch parts[1]{case "home":_ = s.answerCallback(ctx,q.ID,"",false);return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"<b>LEXI ANIME SETTINGS</b>",tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:"Add anime",CallbackData:"settings:add"},{Text:"Saved anime",CallbackData:"settings:show"}},{{Text:"Broadcast",CallbackData:"settings:broadcast"}}}})
		case "add":if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:"add_names",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID});err!=nil{return err};return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"Send alternate anime names separated by commas or new lines.",nil)
		case "show":_ = s.answerCallback(ctx,q.ID,"",false);return s.showAnimePage(ctx,db,q.Message.Chat.ID,0)
		case "start":
			if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:"start_text",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID});err!=nil{return err}
			return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"Send the new start-message text.",nil)
		case "results":
			var cfg bson.M;_ = db.Collection("bot_settings").FindOne(ctx,bson.M{"_id":"result_buttons"}).Decode(&cfg)
			fixed:=fmt.Sprint(cfg["fixed_button_text"]);if fixed=="<nil>"||fixed==""{fixed="· WATCH NOW ·"}
			custom:="Disabled";if cfg["custom_enabled"]==true{custom="Enabled"}
			_ = s.answerCallback(ctx,q.ID,"",false)
			return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"<b>RESULT BUTTONS</b>\nFixed label: "+escapeHTML(fixed)+"\nCustom button: "+custom,tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:"Edit fixed label",CallbackData:"resultcfg:fixed_edit"}},{{Text:"Configure custom button",CallbackData:"resultcfg:custom_edit"}},{{Text:"Toggle custom",CallbackData:"resultcfg:custom_toggle"},{Text:"Back",CallbackData:"settings:home"}}}})
		default:return s.answerCallback(ctx,q.ID,"This settings section is not ported yet.",true)}
	case "startcfg":
		if len(parts)>1&&parts[1]=="edit"{if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:"start_text",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID});err!=nil{return err};return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"Send the new start-message text.",nil)}
		return s.answerCallback(ctx,q.ID,"Unknown start-message action",true)
	case "resultcfg":
		if len(parts)>1&&parts[1]=="fixed_edit"{if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:"fixed_label",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID});err!=nil{return err};return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"Send the fixed result-button label.",nil)}
		if len(parts)>1&&parts[1]=="custom_edit"{if err:=s.saveSession(ctx,db,q.From.ID,botSession{Stage:"custom_label",ChatID:q.Message.Chat.ID,MessageID:q.Message.MessageID});err!=nil{return err};return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"Send the custom button label.",nil)}
		if len(parts)>1&&parts[1]=="custom_toggle"{var cfg bson.M;_ = db.Collection("bot_settings").FindOne(ctx,bson.M{"_id":"result_buttons"}).Decode(&cfg);enabled:=cfg["custom_enabled"]==true;_,err:=db.Collection("bot_settings").UpdateOne(ctx,bson.M{"_id":"result_buttons"},bson.M{"$set":bson.M{"custom_enabled":!enabled}},options.Update().SetUpsert(true));if err!=nil{return err};return s.answerCallback(ctx,q.ID,"Custom button setting updated.",false)}
		return s.answerCallback(ctx,q.ID,"Unknown result-button action",true)
	case "page":
		if len(parts)!=2{return s.answerCallback(ctx,q.ID,"Invalid page",true)};p,e:=strconv.Atoi(parts[1]);if e!=nil||p<0{return s.answerCallback(ctx,q.ID,"Invalid page",true)}
		text,markup,err:=buildAnimePage(ctx,db,p);if err!=nil{return err};_ = s.answerCallback(ctx,q.ID,"",false);return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,text,markup)
	case "anime":
		if len(parts)<2{return s.answerCallback(ctx,q.ID,"Invalid anime",true)}
		var row bson.M;err:=db.Collection("anime").FindOne(ctx,bson.M{"id":parts[1]}).Decode(&row);if err!=nil{return s.answerCallback(ctx,q.ID,"Record not found",true)}
		key:=fmt.Sprint(row["key"]);link:=fmt.Sprint(row["link"]);page:="0";if len(parts)>2{page=parts[2]}
		return s.editText(ctx,q.Message.Chat.ID,q.Message.MessageID,"<b>ANIME</b>\n"+escapeHTML(key)+"\n\n<b>FIXED LINK</b>\n"+escapeHTML(link),tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{{{Text:"Open saved post",CallbackData:"deliver:"+parts[1]}},{{Text:"Back",CallbackData:"page:"+page}}}})
	case "deliver":
		if len(parts)<2{return s.answerCallback(ctx,q.ID,"Invalid anime",true)}
		var row struct{ID string `bson:"id"`};if err:=db.Collection("anime").FindOne(ctx,bson.M{"id":parts[1]}).Decode(&row);err!=nil{return s.answerCallback(ctx,q.ID,"Record not found",true)}
		postID,_:=strconv.ParseInt(row.ID,10,64);if err:=callTelegram(ctx,s.botToken,"copyMessage",map[string]any{"chat_id":q.Message.Chat.ID,"from_chat_id":os.Getenv("DATA_CHANNEL"),"message_id":postID},nil);err!=nil{return err};return s.answerCallback(ctx,q.ID,"Sent",false)
	default:return s.answerCallback(ctx,q.ID,"Unknown action",true)
	}
}
func escapeHTML(v string)string{r:=strings.NewReplacer("&","&amp;","<","&lt;",">","&gt;","\"","&quot;");return r.Replace(v)}
