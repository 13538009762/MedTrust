package controller_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"medtrust-backend/controller"
)

func TestModule1B_EvaluateInfectionTextRejectsOver64KB(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/v1/infection-risks/evaluate-text", controller.DefaultMedicalController.EvaluateInfectionText)

	oversized := strings.Repeat("a", 64*1024+1)
	body, _ := json.Marshal(map[string]string{"text": oversized})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/infection-risks/evaluate-text", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >64KB EvaluateInfectionText payload, got %d body=%s", w.Code, w.Body.String())
	}
}
