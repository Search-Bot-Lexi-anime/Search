package main

import (
 "strings"
 "testing"
 "go.mongodb.org/mongo-driver/bson"
)
func TestFullAssetExportContainsBothBannersAndGalleryOnly(t *testing.T){
 anime:=bson.M{"banner_url":"https://images.example/desktop.png","mobile_banner_url":"https://images.example/mobile.png","poster_url":"https://images.example/poster.jpg","gallery":bson.A{bson.M{"url":"https://images.example/g1.jpg","label":"Backdrop"},bson.M{"url":"https://images.example/g2.png","label":"Title Logo"}}}
 assets:=completeAnimeAssets(anime)
 if len(assets)!=4{t.Fatalf("want both banners and every gallery item: %#v",assets)}
 if assets[0].Path!="Desktop_Banner"||assets[1].Path!="Mobile_Banner"{t.Fatalf("banner order: %#v",assets)}
 if !strings.Contains(assets[2].Path,"Gallery_01_Backdrop")||!strings.Contains(assets[3].Path,"Gallery_02_Title_Logo"){t.Fatalf("named gallery: %#v",assets)}
 for _,a:=range assets{if strings.Contains(strings.ToLower(a.Path),"poster"){t.Fatal("poster incorrectly exported",a.Path)}}
}
func TestFullAssetExportEmptyGallery(t *testing.T){
 assets:=completeAnimeAssets(bson.M{"banner_url":"https://images.example/desktop.jpg","mobile_banner_url":"https://images.example/mobile.jpg"})
 if len(assets)!=2{t.Fatalf("expected 2 banners, got %d",len(assets))}
}

func TestArchiveImageNamesAlwaysIdentifyTitleAndRole(t *testing.T){
 title:="Black Clover: Sword of the Wizard King"
 anime:=bson.M{"banner_url":"https://images.example/desktop.jpg","mobile_banner_url":"https://images.example/mobile.jpg","gallery":bson.A{bson.M{"url":"https://images.example/g1.jpg","label":"Character Art"}}}
 assets:=completeAnimeAssets(anime)
 folder:=safeExportName(title)
 for _,tc:=range []struct{index int;want string}{
  {0,folder+"/"+folder+"_Desktop_Banner.jpg"},
  {1,folder+"/"+folder+"_Mobile_Banner.jpg"},
  {2,folder+"/Gallery/"+folder+"_Gallery_01_Character_Art.jpg"},
 }{
  if got:=archiveAssetPath(title,assets[tc.index],".jpg");got!=tc.want{t.Fatalf("%d: got %q, want %q",tc.index,got,tc.want)}
 }
}
