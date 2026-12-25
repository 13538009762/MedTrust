package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/controller"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/repository"
)

func TestWave2_ConcurrentAdminsMutualDisableKeepsAtLeastOneActive(t *testing.T) {
	_ = initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	// 临时将现有活跃管理员记录保存后置空，仅留下两位新创建的活跃管理员并发互禁测试
	var origAdmins []model.User
	repository.DB.Where("role = ? AND status = ?", "admin", "NORMAL").Find(&origAdmins)
	origIDs := make([]uint64, 0, len(origAdmins))
	for _, a := range origAdmins {
		origIDs = append(origIDs, a.ID)
	}
	if len(origIDs) > 0 {
		repository.DB.Model(&model.User{}).Where("id IN ?", origIDs).Update("status", "DISABLED")
	}
	t.Cleanup(func() {
		if len(origIDs) > 0 {
			repository.DB.Model(&model.User{}).Where("id IN ?", origIDs).Update("status", "NORMAL")
		}
	})

	admA := model.User{UserNo: fmt.Sprintf("ADM_RA_%d", ts), Username: fmt.Sprintf("adm_ra_%d", ts), RealName: "并发管理员A", Role: "admin", Status: "NORMAL"}
	admB := model.User{UserNo: fmt.Sprintf("ADM_RB_%d", ts), Username: fmt.Sprintf("adm_rb_%d", ts), RealName: "并发管理员B", Role: "admin", Status: "NORMAL"}
	repository.DB.Create(&admA)
	repository.DB.Create(&admB)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&admA)
		repository.DB.Unscoped().Delete(&admB)
	})

	r := gin.New()
	r.PUT("/api/v1/system/users/:id/status", func(c *gin.Context) {
		callerIDStr := c.GetHeader("X-Test-Caller")
		if callerIDStr == "A" {
			c.Set("user_id", admA.ID)
		} else {
			c.Set("user_id", admB.ID)
		}
		controller.DefaultSystemController.UpdateUserStatus(c)
	})

	var wg sync.WaitGroup
	wg.Add(2)
	callDisable := func(caller string, targetID uint64) {
		defer wg.Done()
		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d/status", targetID), bytes.NewBufferString(`{"status":"DISABLED"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Caller", caller)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
	}
	go callDisable("A", admB.ID)
	go callDisable("B", admA.ID)
	wg.Wait()

	activeCnt, err := repository.DefaultUserRepository.CountActiveAdmins()
	if err != nil {
		t.Fatalf("CountActiveAdmins failed: %v", err)
	}
	if activeCnt < 1 {
		t.Fatalf("【严重漏洞】两位管理员并发互禁导致系统活跃管理员归零! active=%d", activeCnt)
	}
}

func TestWave2_UpdateUserStatusDisabledRevokesPreDisableJWTAndLogoutRevokesTickets(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	doc := model.User{
		UserNo:     fmt.Sprintf("DOC_W2_CTRL_%d", ts),
		Username:   fmt.Sprintf("doc_w2_ctrl_%d", ts),
		RealName:   "登出票据吊销医生",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	repository.DB.Create(&doc)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&doc)
		repository.InvalidateUserStatus(doc.ID)
		repository.InvalidatePasswordChangedAtNs(doc.ID)
	})

	tok, err := middleware.GenerateToken(&doc)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	// 1. 登出前签发 Ticket -> 执行 Logout -> 原 Ticket 必须立即返回 401
	reqTkt := httptest.NewRequest(http.MethodPost, "/api/v1/auth/ticket", nil)
	reqTkt.Header.Set("Authorization", "Bearer "+tok)
	wTkt := httptest.NewRecorder()
	r.ServeHTTP(wTkt, reqTkt)
	if wTkt.Code != http.StatusOK {
		t.Fatalf("CreateSSETicket failed: %d %s", wTkt.Code, wTkt.Body.String())
	}
	var tktResp struct {
		Data struct {
			Ticket string `json:"ticket"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wTkt.Body.Bytes(), &tktResp)
	if tktResp.Data.Ticket == "" {
		t.Fatalf("expected non-empty ticket")
	}

	reqLogout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	reqLogout.Header.Set("Authorization", "Bearer "+tok)
	wLogout := httptest.NewRecorder()
	r.ServeHTTP(wLogout, reqLogout)
	if wLogout.Code != http.StatusOK {
		t.Fatalf("Logout failed: %d %s", wLogout.Code, wLogout.Body.String())
	}

	for _, path := range []string{
		"/api/v1/notifications/stream?ticket=" + tktResp.Data.Ticket,
		"/api/v1/medical-files/1/view?ticket=" + tktResp.Data.Ticket,
		"/api/v1/medical-records/1/download?ticket=" + tktResp.Data.Ticket,
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("【严重漏洞】登出前签发的 Ticket 在登出后仍未被 401 拦截 (%s): code=%d body=%s", path, w.Code, w.Body.String())
		}
	}

	// 2. 管理员停用后再恢复启用：停用前签发的 JWT 因 password_changed_at_ns 推进而持续失效
	preDisableTok, _ := middleware.GenerateToken(&doc)
	admin := model.User{UserNo: fmt.Sprintf("ADM_W2_D_%d", ts), Username: fmt.Sprintf("adm_w2_d_%d", ts), Role: "admin", Status: "NORMAL"}
	repository.DB.Create(&admin)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&admin)
	})
	admAuth := authHeader(t, &admin)

	time.Sleep(2 * time.Millisecond)
	reqDis := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d/status", doc.ID), bytes.NewBufferString(`{"status":"DISABLED"}`))
	reqDis.Header.Set("Authorization", admAuth)
	reqDis.Header.Set("Content-Type", "application/json")
	wDis := httptest.NewRecorder()
	r.ServeHTTP(wDis, reqDis)
	if wDis.Code != http.StatusOK {
		t.Fatalf("disable user failed: %d %s", wDis.Code, wDis.Body.String())
	}

	reqReenable := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d/status", doc.ID), bytes.NewBufferString(`{"status":"NORMAL"}`))
	reqReenable.Header.Set("Authorization", admAuth)
	reqReenable.Header.Set("Content-Type", "application/json")
	wRe := httptest.NewRecorder()
	r.ServeHTTP(wRe, reqReenable)
	if wRe.Code != http.StatusOK {
		t.Fatalf("re-enable user failed: %d %s", wRe.Code, wRe.Body.String())
	}

	reqOldJWT := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqOldJWT.Header.Set("Authorization", "Bearer "+preDisableTok)
	wOldJWT := httptest.NewRecorder()
	r.ServeHTTP(wOldJWT, reqOldJWT)
	if wOldJWT.Code != http.StatusUnauthorized {
		t.Fatalf("【严重漏洞】停用前签发的 JWT 在账号重新启用后竟然复活! code=%d body=%s", wOldJWT.Code, wOldJWT.Body.String())
	}
}
