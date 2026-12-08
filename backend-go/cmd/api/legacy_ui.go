package main

// UI strings and layouts ported from Root/main.py + Root/about.py at commit
// 9242119. Keep Telegram HTML tags and small-cap characters intact.
import (
 "context"
 "fmt"
 "html"
 "regexp"
 "strconv"
 "strings"
 "go.mongodb.org/mongo-driver/bson"
)

var legacyHTMLTags=regexp.MustCompile(`<[^>]*>`)
var legacyCapsReplacer=strings.NewReplacer(
 "a","ᴀ","b","ʙ","c","ᴄ","d","ᴅ","e","ᴇ","f","ғ","g","ɢ","h","ʜ",
 "i","ɪ","j","ᴊ","k","ᴋ","l","ʟ","m","ᴍ","n","ɴ","o","ᴏ","p","ᴘ",
 "q","ǫ","r","ʀ","s","s","t","ᴛ","u","ᴜ","v","ᴠ","w","ᴡ","x","x",
 "y","ʏ","z","ᴢ",
)
func legacySmallCaps(value string)string{return legacyCapsReplacer.Replace(strings.ToLower(value))}
func legacyBack(label,callback string)tgKeyboardButton{return tgKeyboardButton{Text:"❮❮ "+legacySmallCaps(label),CallbackData:callback}}
func legacyLabelText(value string)string{return shortRunes(strings.TrimSpace(legacyHTMLTags.ReplaceAllString(html.UnescapeString(value),"")),64)}
func legacyBotName(bot tgUser)string{n:=strings.TrimSpace(bot.FirstName+" "+bot.LastName);if n==""{return "Bot"};return escapeHTML(n)}
func legacyBotLink(bot tgUser)string{n:=legacyBotName(bot);if bot.Username!=""{return "<a href=\"tg://resolve?domain="+escapeHTML(bot.Username)+"\">"+n+"</a>"};return n}
func legacyAboutText(bot tgUser)string{return fmt.Sprintf("<b><i>✨ ᴀʙᴏᴜᴛ ᴍᴇ</i></b>\n\n<i>Lexi Anime Finder is a simple companion for discovering your favourite <b>anime posts</b>. Search for an anime by its title or an alternate name to find it if it is available. Search understands common title variations and helps you find the anime you are looking for.</i>\n\n<b><i>✦ ɪɴғᴏʀᴍᴀᴛɪᴏɴ</i></b>\n<b>➤ ɴᴀᴍᴇ : %s</b>\n<b>➤ ᴄʀᴇᴀᴛᴏʀ : ʏᴜᴛᴀ</b>\n<b>➤ ᴏᴡɴᴇʀ : 𝓚𝔂𝓸𝓴𝓸</b>\n<b>➤ ᴍᴀᴅᴇ ғᴏʀ : <a href=\"https://t.me/lexianime\">Lexi Anime</a></b>\n<b>➤ ᴠᴇʀsɪᴏɴ : ✧ ᴠ 0.1 ⚡</b>",legacyBotLink(bot))}
func legacySettingsHomeText(bot tgUser)string{return "<b><u>SETTINGS</u></b>\n\n<i>✰ Name: "+legacyBotLink(bot)+"</i>\n\n<i>Access/Manage Bot using the following options below.</i>"}
func legacyStartSettingsText(cfg bson.M)string{
 caption:="Default ✨";if cfg["caption_custom"]==true{caption="Added ✅"}
 media:="None ❌";if configText(cfg,"media_type")!=""&&configText(cfg,"media_file_id")!=""{media="Added ✅"}
 about:="Enabled ✅";if cfg["about_enabled"]==false{about="Disabled ❌"}
 return "<b><u>SETTINGS</u></b>\n\n<i>Customize start message using the following options below.</i>\n\n<i>Caption: "+caption+"</i>\n<i>Media: "+media+"</i>\n<i>About: "+about+"</i>"
}
func legacyStartButtonsText(cfg bson.M)string{
 lines:=[]string{}
 for i:=1;i<=4;i++{key:="button"+strconv.Itoa(i);status:="OFF ❌";if configText(cfg,key+"_text")!=""&&configText(cfg,key+"_url")!=""{status="ON ✅"};lines=append(lines,fmt.Sprintf("<i>Button %d: %s</i>",i,status))}
 return "<b><u>START BUTTONS</u></b>\n\n<i>Customize buttons shown with your start message.</i>\n\n"+strings.Join(lines,"\n")
}
func legacyResultButtonsText(cfg bson.M)string{
 custom:="Disabled ❌";if cfg["custom_enabled"]==true{custom="Enabled ✅"}
 return "<b><u>BUTTONS</u></b>\n\n<i>Customize Results Post Button Using the buttons below.</i>\n\n<i>Fixed Button: </i>"+escapeHTML(legacyLabelText(fixedButtonLabel(cfg)))+"\n<i>Custom Button: "+custom+"</i>"
}
func legacyFixedButtonText(cfg bson.M)string{return "<b><u>FIXED BUTTON</u></b>\n\n<i>Customize Fixed Button Label Text As You Want.</i>\n\n<i>Current Text: "+escapeHTML(legacyLabelText(fixedButtonLabel(cfg)))+"</i>"}
func legacySavedPageText(page int,total int,initial bool)string{
 if total==0{return "<b><i>SAVED ANIME</i></b>\n\n<i>No anime records have been added yet.</i>"}
 totalPages:=(total+9)/10;start:=page*10+1;end:=(page+1)*10;if end>total{end=total}
 label:=fmt.Sprintf("<b><i>SAVED ANIME</i></b> — %d records\n<i>Page %d of %d · Showing %d–%d</i>",total,page+1,totalPages,start,end)
 if initial{return label+"\n<i>Select a title to view its details.</i>"}
 return label+"\nSelect a title to view its details."
}
func legacyAnimeDetailText(names string,hasLink bool)string{
 state:="Missing ❌";if hasLink{state="Saved ✅"}
 return "<b><i>ANIME NAMES</i></b>\n"+escapeHTML(names)+"\n\n<b><i>FIXED LINK</i></b>\n<i>"+state+"</i>"
}
func legacyCaptionVariablesHelp()string{
 tokens:=[]string{"{bot_name}","{user_name}","{mention}","{anime}"}
 result:="<i>Available variables (tap to copy):</i>"
 for _,v:=range tokens{result+="\n<code>"+escapeHTML(v)+"</code>"}
 return result
}

func(s *apiServer)sendSettingsHome(ctx context.Context,chatID int64)error{
 bot,err:=s.botProfile(ctx);if err!=nil{return err}
 return s.sendText(ctx,chatID,legacySettingsHomeText(bot),settingsMarkup())
}
func(s *apiServer)showSettingsHome(ctx context.Context,chatID,messageID int64)error{
 bot,err:=s.botProfile(ctx);if err!=nil{return err}
 return s.editText(ctx,chatID,messageID,legacySettingsHomeText(bot),settingsMarkup())
}


// Exactly Python ui() from 9242119: italicize only unformatted text.
var legacyFormattingTag=regexp.MustCompile(`(?i)</?(?:b|strong|i|em|u|s|strike|code|pre|a|blockquote|tg-spoiler)(?:\\s|>)`)
func legacyUI(value string)string{if legacyFormattingTag.MatchString(value){return value};return "<i>"+value+"</i>"}
