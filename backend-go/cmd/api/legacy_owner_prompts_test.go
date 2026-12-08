package main
import (
 "strings"
 "testing"
 "go.mongodb.org/mongo-driver/bson"
)
func TestLegacyUIOnlyItalicizesUnformattedPrompts(t *testing.T){
 for _,tc:=range []struct{input,want string}{
  {"Send The New Fixed Button text.","<i>Send The New Fixed Button text.</i>"},
  {"<b><i>ADD ANIME</i></b>","<b><i>ADD ANIME</i></b>"},
  {"<code>{mention}</code>","<code>{mention}</code>"},
  {"<b>SETTINGS</b>","<b>SETTINGS</b>"},
 }{if got:=legacyUI(tc.input);got!=tc.want{t.Errorf("input=%q got=%q want=%q",tc.input,got,tc.want)}}
}
func TestOwnerPromptsDoNotInjectExtraBackOrCancelButtons(t *testing.T){
 if got:=resultSettingsMarkup(bson.M{}).InlineKeyboard;len(got)!=2{t.Fatalf("original 2 rows: %#v",got)}
 if strings.TrimSpace(legacyUI("Send text for Custom Button."))!="<i>Send text for Custom Button.</i>"{t.Fatal("plain prompt must be italic")}
}
