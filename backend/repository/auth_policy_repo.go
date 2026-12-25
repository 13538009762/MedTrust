package repository

import "gorm.io/gorm"

// AuthPolicyRepository 兼容聚合门面：底层已按聚合拆分为 AuthorizationRepository 与 AccessRequestRepository，
// ABAC 判定逻辑已上移至 service/consent_evaluator.go，应急查询归位至 EmergencyRepository。
type AuthPolicyRepository struct {
	*AuthorizationRepository
	*AccessRequestRepository
}

var DefaultAuthPolicyRepository = &AuthPolicyRepository{
	AuthorizationRepository: DefaultAuthorizationRepository,
	AccessRequestRepository: DefaultAccessRequestRepository,
}

func NewAuthPolicyRepository(db *gorm.DB) *AuthPolicyRepository {
	return &AuthPolicyRepository{
		AuthorizationRepository: NewAuthorizationRepository(db),
		AccessRequestRepository: NewAccessRequestRepository(db),
	}
}
