package main
import "testing"
func TestLegacyBotFatherCommandsFrom9242119(t *testing.T){
 pub:=legacyDefaultCommands()
 if len(pub)!=1||pub[0].Command!="start"||pub[0].Description!="sᴛᴀʀᴛ ᴛʜᴇ ᴀᴅᴠᴇɴᴛᴜʀᴇ ✨"{t.Fatalf("public menu: %#v",pub)}
 own:=legacyOwnerCommands()
 names:=[]string{"start","settings","add","show","all_ids","anime_list","broadcast","pbroadcast","exportassets","exportposters","refreshassets","share","cancel","commands","setstart"}
 if len(own)!=len(names){t.Fatalf("owner menu buttons: %#v",own)}
 for i,want:=range names{if own[i].Command!=want{t.Errorf("owner command %d=%s want %s",i,own[i].Command,want)}}
 if !legacyCommandsMatch(own,legacyOwnerCommands()){t.Fatal("stable menu comparison")}
 own[0].Description="changed";if legacyCommandsMatch(own,legacyOwnerCommands()){t.Fatal("changed menu must be reconciled")}
}
