package main
import (
 "strings"
 "os"
 "testing"
 "go.mongodb.org/mongo-driver/bson"
)
func TestLegacySmallCapsFrom9242119(t *testing.T){
 cases:=map[string]string{"About":"ᴀʙᴏᴜᴛ","back to settings":"ʙᴀᴄᴋ ᴛᴏ sᴇᴛᴛɪɴɢs","1 ON ✅":"1 ᴏɴ ✅","Fixed Button":"ғɪxᴇᴅ ʙᴜᴛᴛᴏɴ"}
 for original,want:=range cases{if got:=legacySmallCaps(original);got!=want{t.Fatalf("%q: got %q want %q",original,got,want)}}
}
func TestLegacyStartHasExactlyConfiguredButtonsNoExtras(t *testing.T){
 t.Setenv("WEB_APP_URL","https://example.org/app")
 cfg:=bson.M{"button1_text":"First","button1_url":"https://example.org/one","button2_text":"Second","button2_url":"https://example.org/app","button3_text":"Third","button3_url":"https://t.me/lexianime"}
 rows:=startMarkup(cfg).InlineKeyboard
 if len(rows)!=3||len(rows[0])!=2||len(rows[1])!=1||len(rows[2])!=1{t.Fatalf("legacy 2+1+About layout: %#v",rows)}
 if rows[2][0].Text!="ᴀʙᴏᴜᴛ"||rows[0][1].URL!="https://example.org/app"||rows[0][1].WebApp!=nil{t.Fatal(rows)}
 if got:=startMarkup(bson.M{}).InlineKeyboard;len(got)!=1||got[0][0].Text!="ᴀʙᴏᴜᴛ"{t.Fatalf("unconfigured legacy buttons must not be injected: %#v",got)}
}
func TestLegacyAboutHTMLExactSnapshot(t *testing.T){
 bot:=tgUser{FirstName:"Test",LastName:"Bot",Username:"test_bot"}
 got:=legacyAboutText(bot)
 for _,want:=range []string{"<b><i>✨ ᴀʙᴏᴜᴛ ᴍᴇ</i></b>","<b><i>✦ ɪɴғᴏʀᴍᴀᴛɪᴏɴ</i></b>","<b>➤ ᴄʀᴇᴀᴛᴏʀ : ʏᴜᴛᴀ</b>","<b>➤ ᴏᴡɴᴇʀ : 𝓚𝔂𝓸𝓴𝓸</b>","<b>➤ ᴠᴇʀsɪᴏɴ : ✧ ᴠ 0.1 ⚡</b>","tg://resolve?domain=test_bot"}{
  if !strings.Contains(got,want){t.Errorf("missing %q in %q",want,got)}
 }
}
func TestLegacySettingsKeyboardExactlySixButtons(t *testing.T){
 rows:=settingsMarkup().InlineKeyboard
 if len(rows)!=3{t.Fatalf("rows: %#v",rows)}
 labels:=[]string{"✚ ᴀᴅᴅ","ᴀᴅᴅᴇᴅ","sᴛᴀʀᴛ","ʙᴜᴛᴛᴏɴs","ʙʀᴏᴀᴅᴄᴀsᴛ","ᴘ-ʙʀᴏᴀᴅᴄᴀsᴛ"}
 i:=0;for _,row:=range rows{if len(row)!=2{t.Fatal(rows)};for _,button:=range row{if button.Text!=labels[i]{t.Errorf("button %d = %q expected %q",i,button.Text,labels[i])};i++}}
}
func TestLegacySettingsScreensPreserveFormatting(t *testing.T){
 cfg:=bson.M{"caption_custom":true,"media_type":"photo","media_file_id":"F","about_enabled":false}
 for _,piece:=range []string{"<b><u>SETTINGS</u></b>","<i>Caption: Added ✅</i>","<i>Media: Added ✅</i>","<i>About: Disabled ❌</i>"}{if !strings.Contains(legacyStartSettingsText(cfg),piece){t.Fatal(piece)}}
 if startSettingsMarkup().InlineKeyboard[3][0].Text!="❮❮ ʙᴀᴄᴋ ᴛᴏ sᴇᴛᴛɪɴɢs"{t.Fatal(startSettingsMarkup())}
 if len(legacyStartButtonsMarkup(cfg).InlineKeyboard)!=3{t.Fatal("wrong number of start button rows")}
 if len(resultSettingsMarkup(cfg).InlineKeyboard)!=2{t.Fatal("extra custom button row")}
}
func TestLegacySavedAndAnimeDetailExactButtonCounts(t *testing.T){
 if !strings.Contains(legacySavedPageText(0,24,true),"<i>Page 1 of 3 · Showing 1–10</i>"){t.Fatal("saved list header")}
 if got:=legacyAnimeDetailText("One, Two",true);!strings.Contains(got,"<b><i>ANIME NAMES</i></b>")||!strings.Contains(got,"<i>Saved ✅</i>"){t.Fatal(got)}
}

// The original Python callback keeps the Settings message in place and sends
// the Add Anime instructions separately. Replacing that panel breaks parity.
func TestSettingsAddUsesSeparateOwnerPrompt(t *testing.T){
 source,err:=os.ReadFile("telegram_bot.go");if err!=nil{t.Fatal(err)}
 text:=string(source)
 start:=strings.Index(text,"case \"add\":\n   // Python 9242119")
 if start<0{t.Fatal("missing Python-compatible settings Add callback")}
 end:=strings.Index(text[start:],"case \"show\":")
 if end<0{t.Fatal("missing following settings action")}
 body:=text[start:start+end]
 if !strings.Contains(body,"sendLegacyOwnerPrompt("){t.Fatal("Add must send a separate prompt")}
 if strings.Contains(body,"s.editText("){t.Fatal("Add must not overwrite Settings panel")}
}

func TestLegacyBroadcastCommandBodyNotAutoItalicized(t *testing.T){
 source,err:=os.ReadFile("telegram_bot.go");if err!=nil{t.Fatal(err)}
 text:=string(source)
 if !strings.Contains(text,"\"<b><i>\"+title+\"</i></b>\\n\\n\"+body"){t.Fatal("broadcast command must retain unformatted body like Python 9242119")}
 if strings.Contains(text,"\"<b><i>\"+title+\"</i></b>\\n\\n<i>\"+body+\"</i>\""){t.Fatal("legacy broadcast body must not be italicized")}
}
