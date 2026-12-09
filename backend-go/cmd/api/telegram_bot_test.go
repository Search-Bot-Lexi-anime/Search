package main

import (
	"reflect"
	"testing"
)

func TestSplitBotCommand(t *testing.T) {
	command,arg:=splitBotCommand("/settings@LexiBot now")
	if command!="settings"||arg!="now"{t.Fatalf("got %q %q",command,arg)}
}
func TestSplitAliasesDeduplicatesAndTrims(t *testing.T) {
	got:=splitAliases("One, Two\n one ,,Three")
	want:=[]string{"One","Two","Three"}
	if !reflect.DeepEqual(got,want){t.Fatalf("got %#v want %#v",got,want)}
}
func TestNormalizeSearchAndTokenOverlap(t *testing.T) {
	if got:=normalizeSearch("  Attack   on   Titan ");got!="attack on titan"{t.Fatalf("normalize=%q",got)}
	if got:=tokenOverlap("attack on titan","titan attack");got!=66{t.Fatalf("overlap=%d",got)}
}

func TestBroadcastCopyPreservesURLInlineKeyboard(t *testing.T) {
 markup:=tgReplyMarkup{InlineKeyboard:[][]tgKeyboardButton{
  {{Text:"Watch now",URL:"https://example.com/watch"},{Text:"Join",URL:"https://t.me/example"}},
 }}
 job:=broadcastJob{SourceChatID:-100123,SourceMessageID:77,ReplyMarkup:markup}
 payload:=broadcastCopyPayload(456,job)
 got,ok:=payload["reply_markup"].(tgReplyMarkup)
 if !ok { t.Fatalf("reply_markup missing or wrong type: %#v",payload["reply_markup"]) }
 if len(got.InlineKeyboard)!=1||len(got.InlineKeyboard[0])!=2||got.InlineKeyboard[0][0].URL!="https://example.com/watch"||got.InlineKeyboard[0][1].URL!="https://t.me/example" {
  t.Fatalf("inline URL buttons were not preserved: %#v",got)
 }
}
