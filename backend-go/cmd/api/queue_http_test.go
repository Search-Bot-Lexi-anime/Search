package main

import (
 "net/http"
 "net/http/httptest"
 "testing"
 "strings"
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

func TestPrivateQueueBatchRejectsUnsignedWake(t *testing.T){
 gin.SetMode(gin.TestMode)
 t.Setenv("CRON_SECRET","test-cron-only")
 router:=newRouterWithDependencies(nil,"Search","token",nil)
 req:=httptest.NewRequest(http.MethodPost,"/internal/queue-batch",strings.NewReader(`{"version":1,"kind":"worker","key":"forged","issued":9999999999,"signature":"bad"}`))
 req.Header.Set("Authorization","Bearer test-cron-only")
 req.Header.Set("Content-Type","application/json")
 response:=httptest.NewRecorder();router.ServeHTTP(response,req)
 if response.Code!=http.StatusForbidden{t.Fatalf("unsigned queue event accepted: %d",response.Code)}
}
