package repository

import (
	"context"
	"strings"
	"testing"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"medtrust-backend/model"
)

func openDryRunTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{
		DSN:                       "user:pass@tcp(127.0.0.1:3306)/medtrust_di_test?parseTime=true",
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		DryRun:                 true,
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatalf("failed to open dry-run gorm DB: %v", err)
	}
	return db
}

func TestRepositoryConstructorDIUsesInjectedDB(t *testing.T) {
	origDB := DB
	DB = nil
	t.Cleanup(func() { DB = origDB })

	injected := openDryRunTestDB(t)

	// 1. Default*Repository 在全局 DB == nil 时仍按动态回退语义返回未初始化错误
	if _, err := DefaultUserRepository.FindByID(42); err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("expected DefaultUserRepository.FindByID to fail when global DB is nil, got: %v", err)
	}
	if err := DefaultConsistencyRepository.CreateTask(&model.ConsistencyTask{BusinessID: "REC1"}); err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("expected DefaultConsistencyRepository.CreateTask to fail when global DB is nil, got: %v", err)
	}

	// 2. 通过构造函数注入的 Repository 即使在全局 DB == nil 时仍直接使用注入的 *gorm.DB
	userRepo := NewUserRepository(injected)
	if userRepo.conn() != injected {
		t.Fatalf("expected NewUserRepository(db).conn() to return injected DB")
	}
	if userRepo.connWithCtx(context.Background()) == nil {
		t.Fatalf("expected NewUserRepository(db).connWithCtx() to return non-nil session")
	}
	if _, err := userRepo.FindByID(42); err != nil {
		t.Fatalf("expected injected UserRepository.FindByID dry-run to succeed without global DB, got: %v", err)
	}

	consRepo := NewConsistencyRepository(injected)
	if consRepo.conn() != injected {
		t.Fatalf("expected NewConsistencyRepository(db).conn() to return injected DB")
	}
	if consRepo.connWithCtx(context.Background()) == nil {
		t.Fatalf("expected NewConsistencyRepository(db).connWithCtx() to return non-nil session")
	}
	if err := consRepo.CreateTask(&model.ConsistencyTask{BusinessType: "MEDICAL_RECORD", BusinessID: "REC1"}); err != nil {
		t.Fatalf("expected injected ConsistencyRepository.CreateTask dry-run to succeed without global DB, got: %v", err)
	}

	// 3. AuthPolicyRepository 兼容门面构造函数正确透传注入 DB 至两个聚合子仓库
	authFacade := NewAuthPolicyRepository(injected)
	if authFacade.AuthorizationRepository.conn() != injected || authFacade.AccessRequestRepository.conn() != injected {
		t.Fatalf("expected NewAuthPolicyRepository(db) to inject DB into both sub-repositories")
	}
}
