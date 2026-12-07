package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "testing"
 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/mongo/integration/mtest"
)
func TestStartMarkupUsesExistingFourSlots(t *testing.T){
 cfg:=bson.M{"button1_text":"Website","button1_url":"https://example.com/app","button3_text":"Channel","button3_url":"https://t.me/lexianime","button4_text":"bad","button4_url":"javascript:alert(1)"}
 k:=startMarkup(cfg);if len(k.InlineKeyboard)!=3||k.InlineKeyboard[0][0].URL!="https://example.com/app"||k.InlineKeyboard[2][0].CallbackData!="start:about"{t.Fatalf("unexpected markup: %#v",k)}
 cfg["about_enabled"]=false;if len(startMarkup(cfg).InlineKeyboard)!=2{t.Fatal("disabled About remains visible")}
}
func TestStartMarkupUnicodeLabelBound(t *testing.T){k:=startMarkup(bson.M{"button1_text":strings.Repeat("\u3042",70),"button1_url":"https://example.com"});if len([]rune(k.InlineKeyboard[0][0].Text))!=64{t.Fatal("label must be limited by runes, not bytes")}}
func TestStartTemplateLegacyVariables(t *testing.T){
 got:=renderStartCaption("{mention}|{user_name}|{bot_name}|{bot_mention}|{anime}",tgUser{ID:7,FirstName:"A<&",LastName:"B"},tgUser{FirstName:"Finder"})
 for _,part:=range []string{"tg://user?id=7","A&lt;&amp; B","Finder","https://t.me/lexianime"}{if !strings.Contains(got,part){t.Fatalf("missing %q in %q",part,got)}}
 if strings.Contains(got,"{user_name}"){t.Fatal("legacy token unresolved")}
 got=renderStartCaption("{user_name}",tgUser{FirstName:"{bot_name}"},tgUser{FirstName:"Do not inject"});if got!="{bot_name}"{t.Fatal("recursive token substitution")}
}
func TestTelegramEntityHTMLUTF16AndNested(t *testing.T){
 m:=tgMessage{Text:"\U0001f600 A<&",Entities:[]tgEntity{{Type:"bold",Offset:3,Length:3},{Type:"italic",Offset:3,Length:1}}}
 got:=telegramMessageHTML(m);want:="\U0001f600 <b><i>A</i>&lt;&amp;</b>";if got!=want{t.Fatalf("got %q want %q",got,want)}
 m=tgMessage{Caption:"plain <script>",CaptionEntities:[]tgEntity{{Type:"text_link",Offset:0,Length:5,URL:"https://example.com/?a=1&b=2"}}}
 if got:=telegramMessageHTML(m);got!="<a href=\"https://example.com/?a=1&amp;b=2\">plain</a> &lt;script&gt;"{t.Fatal(got)}
}
func TestTelegramEntitiesRejectInvalidOffsets(t *testing.T){
 cases:=[]tgEntity{{Type:"bold",Offset:-1,Length:2},{Type:"bold",Offset:1,Length:1},{Type:"bold",Offset:0,Length:999},{Type:"text_link",Offset:2,Length:1,URL:"javascript:alert(1)"}}
 for _,e:=range cases{if got:=telegramMessageHTML(tgMessage{Text:"\U0001f600a",Entities:[]tgEntity{e}});got!="\U0001f600a"{t.Fatal(got)}}
}
func TestButtonURLValidation(t *testing.T){
 for _,v:=range []string{"https://example.com/a?b=2#s","http://example.com","https://t.me/+abc"}{if !validButtonURL(v){t.Errorf("rejected %q",v)}}
 for _,v:=range []string{"https://","javascript:x","https://user:secret@example.com","https://example.com/ bad","https://example.com/\n","/relative"}{if validButtonURL(v){t.Errorf("accepted %q",v)}}
}
func TestStartMediaDeliveryAndPublicCallback(t *testing.T){
 mt:=mtest.New(t,mtest.NewOptions().ClientType(mtest.Mock))
 for _,media:=range []string{"photo","animation",""}{mt.Run("send_"+media,func(mt *mtest.T){
  cfg:=bson.D{{Key:"_id",Value:"start_message"},{Key:"text",Value:"Hello {user_name}"},{Key:"media_type",Value:media},{Key:"media_file_id",Value:"EXISTING_TELEGRAM_FILE"}}
  mt.AddMockResponses(mtest.CreateCursorResponse(0,mt.DB.Name()+".bot_settings",mtest.FirstBatch,cfg))
  methods:=[]string{};var sent map[string]any
  client:=&http.Client{Transport:safetyRoundTripper(func(r *http.Request)(*http.Response,error){
   method:=r.URL.Path[strings.LastIndex(r.URL.Path,"/")+1:];methods=append(methods,method)
   result:=`{"ok":true,"result":{"message_id":1}}`;if method=="getMe"{result=`{"ok":true,"result":{"id":10,"first_name":"Finder"}}`}else{if err:=json.NewDecoder(r.Body).Decode(&sent);err!=nil{mt.Fatal(err)}}
   return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(result)),Header:make(http.Header)},nil
  })}
  s:=&apiServer{botToken:"TEST_ONLY",telegramClient:client}
  err:=s.sendStartPage(context.Background(),mt.DB,tgMessage{Chat:tgChat{ID:7,Type:"private"},From:&tgUser{ID:7,FirstName:"User"}});if err!=nil{mt.Fatal(err)}
  want:="sendMessage";if media=="photo"{want="sendPhoto"};if media=="animation"{want="sendAnimation"};if len(methods)!=2||methods[1]!=want{mt.Fatal(methods)}
  if sent["protect_content"]!=true{mt.Fatal("non-owner content not protected")}
  field:="text";if media!=""{field="caption"};if sent[field]!="Hello User"{mt.Fatal(sent)}
 })}
 mt.Run("non_owner_about",func(mt *mtest.T){
  mt.AddMockResponses(mtest.CreateCursorResponse(0,mt.DB.Name()+".bot_settings",mtest.FirstBatch,bson.D{{Key:"_id",Value:"start_message"}}))
  methods:=[]string{}
  client:=&http.Client{Transport:safetyRoundTripper(func(r *http.Request)(*http.Response,error){method:=r.URL.Path[strings.LastIndex(r.URL.Path,"/")+1:];methods=append(methods,method);return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(`{"ok":true,"result":{"id":10,"first_name":"Finder"}}`)),Header:make(http.Header)},nil})}
  s:=&apiServer{botToken:"TEST_ONLY",telegramClient:client,owners:map[string]struct{}{"999":{}}}
  err:=s.processBotCallback(context.Background(),mt.DB,tgCallback{ID:"test",From:tgUser{ID:7},Data:"start:about",Message:&tgMessage{MessageID:1,Chat:tgChat{ID:7,Type:"private"},Photo:[]tgMedia{{FileID:"existing"}}}})
  if err!=nil{mt.Fatal(err)};if !strings.Contains(strings.Join(methods,","),"editMessageCaption"){mt.Fatal("public About did not reach media editor",methods)}
 })
}

func TestStartMarkupOpensSharedMiniApp(t *testing.T){
 t.Setenv("WEB_APP_URL","https://search.sharebot33029.workers.dev/app")
 app:="https://search.sharebot33029.workers.dev/app"
 cfg:=bson.M{"button2_text":"Mini App","button2_url":app}
 markup:=startMarkup(cfg)
 if len(markup.InlineKeyboard)!=2{t.Fatalf("expected one configured mini app and About, got %d",len(markup.InlineKeyboard))}
 button:=markup.InlineKeyboard[0][0]
 if button.URL!=""||button.WebApp==nil||button.WebApp.URL!=app{t.Fatalf("mini app must use Telegram web_app, got %#v",button)}
 other:=startMarkup(bson.M{})
 if len(other.InlineKeyboard)!=2||other.InlineKeyboard[0][0].WebApp==nil{t.Fatalf("missing Mini App fallback: %#v",other)}
 t.Setenv("WEB_APP_URL","http://insecure.example/app")
 if got:=startMarkup(bson.M{});len(got.InlineKeyboard)!=1{t.Fatal("insecure Mini App URL accepted")}
}
