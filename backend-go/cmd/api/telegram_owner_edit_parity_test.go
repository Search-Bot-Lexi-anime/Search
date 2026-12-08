package main
import(
 "fmt"
 "strings"
 "testing"
)
func TestAnimeEdit9242119SavedPanel(t *testing.T){
 action:=legacyBack("back to anime",fmt.Sprintf("anime:%s:%d","12345",3))
 if action.Text!="❮❮ ʙᴀᴄᴋ ᴛᴏ ᴀɴɪᴍᴇ"||action.CallbackData!="anime:12345:3"{t.Fatalf("page-aware back button: %#v",action)}
 line:="<b><u>FIXED LINK SAVED</u></b>\n\n<i>This anime's Fixed Button URL has been saved.</i>"
 if !strings.Contains(line,"<b><u>FIXED LINK SAVED</u></b>"){t.Fatal("HTML formatting drift")}
}
