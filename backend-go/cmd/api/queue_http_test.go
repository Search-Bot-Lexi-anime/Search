package main

import (
 "net/http"
 "net/http/httptest"
 "testing"
 "github.com/gin-gonic/gin"
)

func TestPrivateQueueBatchRejectsMissingOrInvalidAuthorization(t *testing.T) {
 gin.SetMode(gin.TestMode)
 t.Setenv("CRON_SECRET","test-cron-only")
 router:=newRouterWithDependencies(nil,"Search","token",nil)
 for _,authorization:=range []string{"","Bearer invalid"}{
  req:=httptest.NewRequest(http.MethodPost,"/internal/queue-batch",nil)
  if authorization!=""{req.Header.Set("Authorization",authorization)}
  response:=httptest.NewRecorder()
  router.ServeHTTP(response,req)
  if response.Code!=http.StatusForbidden{t.Fatalf("unauthorized queue batch was accepted: %d",response.Code)}
 }
}
