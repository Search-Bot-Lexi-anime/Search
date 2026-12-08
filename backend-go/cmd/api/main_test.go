package main
import("net/http";"net/http/httptest";"strings";"testing";"github.com/gin-gonic/gin";"go.mongodb.org/mongo-driver/bson")
func TestHealthEndpoint(t *testing.T){gin.SetMode(gin.TestMode);w:=httptest.NewRecorder();newRouter().ServeHTTP(w,httptest.NewRequest(http.MethodGet,"/health",nil));if w.Code!=200{t.Fatalf("health status %d",w.Code)}}
func TestReadinessClosedWithoutMongo(t *testing.T){gin.SetMode(gin.TestMode);w:=httptest.NewRecorder();newRouter().ServeHTTP(w,httptest.NewRequest(http.MethodGet,"/ready",nil));if w.Code!=503{t.Fatalf("ready status %d",w.Code)}}
func TestAdminRoutesRequireOwner(t *testing.T){gin.SetMode(gin.TestMode);r:=newRouterWithDependencies(nil,"Search","token",map[string]struct{}{"1":{}});for _,tc:=range []struct{m,p string}{{"GET","/api/admin/catalog"},{"POST","/api/admin/catalog"},{"PUT","/api/admin/catalog/a"},{"DELETE","/api/admin/catalog/a"},{"PUT","/api/admin/catalog-selections"},{"PUT","/api/admin/catalog/a/visuals"}}{w:=httptest.NewRecorder();q:=httptest.NewRequest(tc.m,tc.p,strings.NewReader(`{}`));q.Header.Set("Content-Type","application/json");r.ServeHTTP(w,q);if w.Code!=403{t.Errorf("%s %s status=%d",tc.m,tc.p,w.Code)}}}
func TestBuildAdminCatalogDocumentPreservesExistingFields(t *testing.T){old:=bson.M{"title":"Old","alt_titles":[]any{"Old","Alias"},"genres":[]any{"Action"},"poster_url":"https://example.com/a.jpg","poster_source":"Crunchyroll","banner_url":"https://example.com/banner.jpg","banner_source":"TMDB","mobile_banner_url":"https://example.com/mobile.jpg","mobile_banner_source":"Crunchyroll","seasons":[]any{bson.M{"season_no":1,"label":"Season 1","telegram_channel_id":int64(-1001)}},"is_trending":true};doc,err:=buildAdminCatalogDocument(map[string]any{"title":"New","synopsis":"Updated"},old);if err!=nil{t.Fatal(err)};if doc["anime_id"]!="new"{t.Fatalf("slug=%v",doc["anime_id"])};if doc["is_trending"]!=true||doc["poster_url"]!=""||doc["poster_source"]!="Posters repository"{t.Fatal("existing values not preserved")};if len(doc["seasons"].([]bson.M))!=1{t.Fatal("seasons not preserved")}}
func TestBuildAdminCatalogDocumentRejectsUnsafeInput(t *testing.T){unsafe:=validFixedArtworkPayload();unsafe["title"]="X";unsafe["banner_url"]="javascript:alert(1)";if _,err:=buildAdminCatalogDocument(unsafe,nil);err==nil{t.Fatal("unsafe URL accepted")};if _,err:=buildAdminCatalogDocument(map[string]any{"title":"X","seasons":"bad-json"},nil);err==nil{t.Fatal("invalid seasons accepted")}}
func TestBuildAdminCatalogDocumentNormalizesValues(t *testing.T){payload:=validFixedArtworkPayload();payload["title"]=" Test Anime ";payload["rating"]=float64(12);payload["categories"]=[]any{"Action","ACTION","Drama"};payload["genres"]=[]any{"Action","Action"};doc,err:=buildAdminCatalogDocument(payload,nil);if err!=nil{t.Fatal(err)};if doc["anime_id"]!="test-anime"{t.Fatalf("slug=%v",doc["anime_id"])};if doc["rating"]!=float64(10){t.Fatalf("rating=%v",doc["rating"])};if len(doc["categories"].([]string))!=2{t.Fatalf("categories=%v",doc["categories"])}}

func TestArtworkRefreshEndpointIsRemoved(t *testing.T){gin.SetMode(gin.TestMode);r:=newRouterWithDependencies(nil,"Search","token",map[string]struct{}{"1":{}});w:=httptest.NewRecorder();q:=httptest.NewRequest(http.MethodPost,"/api/admin/catalog/a/refresh-visuals",strings.NewReader(`{}`));q.Header.Set("Content-Type","application/json");r.ServeHTTP(w,q);if w.Code!=http.StatusNotFound{t.Fatalf("refresh endpoint status=%d, want 404",w.Code)}}
func TestInviteEndpointIsRegisteredAndFailsClosedWithoutMongo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := newRouterWithDependencies(nil, "Search", "bot-token", nil)
	w := httptest.NewRecorder()
	q := httptest.NewRequest(http.MethodPost, "/api/get-channel-link", strings.NewReader(`{"anime_id":"demo","season_no":1}`))
	q.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, q)
	if w.Code != http.StatusServiceUnavailable { t.Fatalf("invite endpoint status=%d, want 503", w.Code) }
}
func TestTelegramUserIDRejectsInvalidOrExpiredInitData(t *testing.T) {
	if got := telegramUserID("", "token"); got != "" { t.Fatalf("empty initData returned user %q", got) }
	if got := telegramUserID("auth_date=1&user=%7B%22id%22%3A1%7D&hash=invalid", "token"); got != "" { t.Fatalf("invalid initData returned user %q", got) }
}

func TestSavedTitlesRequireVerifiedTelegramIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := newRouterWithDependencies(nil, "Search", "bot-token", nil)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		w := httptest.NewRecorder()
		q := httptest.NewRequest(method, "/api/saved", strings.NewReader(`{"anime_ids":["demo"]}`))
		q.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, q)
		if w.Code != http.StatusUnauthorized { t.Errorf("%s /api/saved status=%d, want 401", method, w.Code) }
	}
}
