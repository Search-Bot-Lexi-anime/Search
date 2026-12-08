package main
import (
 "strings"
 "testing"
 "go.mongodb.org/mongo-driver/bson"
)
func TestShareUIExactFromPython9242119(t *testing.T){
 ids:=shareRequestIDs(100,200)
 k:=sharePickerMarkup(ids).(bson.M)
 _=k // BSON keyboard is intentionally a Telegram reply keyboard, not inline.
 if ids[0]==ids[1]{t.Fatal("distinct channel and group picker IDs required")}
 expected:="<b>Export All Saved Anime Search Results</b> <i>In any selected chats:</i>\n\n<b><i>Processing...</i></b>\n<i>3 / 20 sent</i>"
 if got:=legacyShareStatus("Processing...",3,20);got!=expected{t.Fatalf("share UI formatting diff: %q",got)}
 if !strings.Contains(legacyShareStatus("Completed successfully.",20,20),"<b><i>Completed successfully.</i></b>"){t.Fatal("final panel formatting")}
}
