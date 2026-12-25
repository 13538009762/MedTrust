package service

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/authjwt"
	"medtrust-backend/pkg/security"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

type AuthService struct{}

var DefaultAuthService = &AuthService{}

var (
	reCNPhone  = regexp.MustCompile(`^1[3-9]\d{9}$`)
	reCNIDCard = regexp.MustCompile(`^[1-9]\d{5}(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dXx]$`)
)

// HashMedicalKey 使用患者专属编号作为盐值对调阅密钥执行 SHA-256 哈希（保留以兼容历史存量校验）
func HashMedicalKey(key, userNo string) string {
	h := sha256.New()
	h.Write([]byte("MedTrust:Salt:" + userNo + ":" + strings.TrimSpace(key)))
	return hex.EncodeToString(h.Sum(nil))
}

// HashMedicalKeyBcrypt 使用慢哈希 bcrypt 对调阅密钥加盐摘要（抗脱库离线遍历，VerifyMedicalKey 原生支持）
func HashMedicalKeyBcrypt(key string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(strings.TrimSpace(key)), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyMedicalKey 恒定时间校验调阅密钥，优先校验哈希（支持 bcrypt 与 SHA-256 加盐哈希），兼顾旧版平滑过渡
func VerifyMedicalKey(key, userNo, storedHash, legacyPlain string) bool {
	cleanKey := strings.TrimSpace(key)
	if cleanKey == "" {
		return false
	}
	if storedHash != "" {
		// 支持 bcrypt 哈希兼容校验
		if strings.HasPrefix(storedHash, "$2a$") || strings.HasPrefix(storedHash, "$2b$") || strings.HasPrefix(storedHash, "$2y$") {
			if bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(cleanKey)) == nil {
				return true
			}
		}
		// 64 位十六进制 SHA-256 加盐哈希安全校验
		calc := HashMedicalKey(cleanKey, userNo)
		if subtle.ConstantTimeCompare([]byte(calc), []byte(storedHash)) == 1 {
			return true
		}
	}
	if legacyPlain != "" && subtle.ConstantTimeCompare([]byte(cleanKey), []byte(strings.TrimSpace(legacyPlain))) == 1 {
		return true
	}
	return false
}

// MigrateLegacyMedicalKeys 主动扫描迁移数据库中所有残留的明文 medical_key 为安全哈希，消除隐患
func MigrateLegacyMedicalKeys() error {
	users, err := repository.DefaultUserRepository.UsersWithPlainMedicalKey()
	if err != nil {
		return err
	}
	for _, u := range users {
		cleanKey := strings.TrimSpace(u.MedicalKey)
		if len(cleanKey) > 0 && len(cleanKey) < 32 {
			newHash, hErr := HashMedicalKeyBcrypt(cleanKey)
			if hErr != nil {
				newHash = HashMedicalKey(cleanKey, u.UserNo)
			}
			_ = repository.DefaultUserRepository.UpdateMedicalKeyMigration(u.ID, newHash)
		}
	}
	return nil
}

// GenerateSecureRandomPassword 生成 10 位安全随机一次性密码（包含大小写字母、数字及特殊符号）
func GenerateSecureRandomPassword(length int) string {
	if length < 8 {
		length = 10
	}
	const (
		upper    = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		lower    = "abcdefghijkmnopqrstuvwxyz"
		digits   = "23456789"
		specials = "!@#$%^&*"
	)
	all := upper + lower + digits + specials

	res := make([]byte, length)
	res[0] = upper[cryptoRandInt(len(upper))]
	res[1] = lower[cryptoRandInt(len(lower))]
	res[2] = digits[cryptoRandInt(len(digits))]
	res[3] = specials[cryptoRandInt(len(specials))]

	for i := 4; i < length; i++ {
		res[i] = all[cryptoRandInt(len(all))]
	}

	for i := range res {
		j := cryptoRandInt(len(res))
		res[i], res[j] = res[j], res[i]
	}
	return string(res)
}

func cryptoRandInt(max int) int {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0
	}
	return int(n.Int64())
}

func (s *AuthService) Login(username, password string) (string, *model.User, error) {
	return s.LoginWithContext(username, password, "SYSTEM_INTERNAL", "Internal")
}

func (s *AuthService) LoginWithContext(username, password, clientIP, userAgent string) (string, *model.User, error) {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}

	user, err := repository.DefaultUserRepository.FindByUsername(username)
	if err != nil {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        0,
			OperationType: "LOGIN_FAILED",
			TargetType:    "USER",
			TargetID:      username,
			Result:        "FAILED",
			RiskLevel:     "MEDIUM",
			RiskScore:     30,
			Source:        "WEB",
			Reason:        "用户名或密码错误",
			IPAddress:     clientIP,
			UserAgent:     userAgent,
		})
		return "", nil, errors.New("用户名或密码错误")
	}

	if user.DeactivatedReason == DeactivatedReasonResigned || user.Status == "DISABLED" {
		blockReason := "停用账号尝试登录拦截"
		errMsg := "该账号已被系统停用，请联系管理员"
		if user.DeactivatedReason == DeactivatedReasonResigned {
			blockReason = "离职注销账号尝试登录拦截"
			errMsg = "该账号已办理离职注销，无法继续登录系统；历史医疗档案与链上存证已依法永久归档保留"
		}
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        user.ID,
			OperationType: "LOGIN_BLOCKED",
			TargetType:    "USER",
			TargetID:      user.UserNo,
			HospitalID:    user.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			RiskScore:     80,
			Source:        "WEB",
			Reason:        blockReason,
			IPAddress:     clientIP,
			UserAgent:     userAgent,
		})
		return "", nil, errors.New(errMsg)
	}

	// 检查账号防爆破临时锁定
	now := time.Now()
	if user.LockedUntil != nil && user.LockedUntil.After(now) {
		remaining := int(user.LockedUntil.Sub(now).Minutes()) + 1
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        user.ID,
			OperationType: "LOGIN_LOCKED_ATTEMPT",
			TargetType:    "USER",
			TargetID:      user.UserNo,
			HospitalID:    user.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			RiskScore:     70,
			Source:        "WEB",
			Reason:        fmt.Sprintf("锁定中账号尝试登录（剩余 %d 分钟）", remaining),
			IPAddress:     clientIP,
			UserAgent:     userAgent,
		})
		return "", nil, fmt.Errorf("该账号密码错误次数过多，已被临时锁定保护，请在 %d 分钟后再试", remaining)
	}

	// 安全哈希校验（坚决杜绝任何固定密码绕过漏洞）
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		newFailed, incErr := repository.DefaultUserRepository.IncrementFailedLogin(user.ID, 5, 15*time.Minute)
		if incErr != nil {
			baseCount := user.FailedLoginCount
			clearExpiredLock := false
			if user.LockedUntil != nil && !user.LockedUntil.After(now) {
				baseCount = 0
				clearExpiredLock = true
			}
			newFailed = baseCount + 1
			updates := map[string]interface{}{
				"failed_login_count": newFailed,
			}
			if newFailed >= 5 {
				updates["locked_until"] = now.Add(15 * time.Minute)
			} else if clearExpiredLock {
				updates["locked_until"] = nil
			}
			_ = repository.DefaultUserRepository.UpdateUserFields(user.ID, updates)
		}
		if newFailed >= 5 {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        user.ID,
				OperationType: "LOGIN_LOCKED",
				TargetType:    "USER",
				TargetID:      user.UserNo,
				HospitalID:    user.HospitalID,
				Result:        "INTERCEPTED",
				RiskLevel:     "HIGH",
				RiskScore:     90,
				Source:        "WEB",
				Reason:        "连续密码错误达 5 次触发自动锁定 15 分钟",
				IPAddress:     clientIP,
				UserAgent:     userAgent,
			})
		} else {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        user.ID,
				OperationType: "LOGIN_FAILED",
				TargetType:    "USER",
				TargetID:      user.UserNo,
				HospitalID:    user.HospitalID,
				Result:        "FAILED",
				RiskLevel:     "MEDIUM",
				RiskScore:     30 + newFailed*10,
				Source:        "WEB",
				Reason:        fmt.Sprintf("密码错误第 %d 次", newFailed),
				IPAddress:     clientIP,
				UserAgent:     userAgent,
			})
		}

		if newFailed >= 5 {
			return "", nil, errors.New("连续登录失败已达 5 次，该账号已被临时锁定 15 分钟")
		}
		return "", nil, errors.New("用户名或密码错误") // 统一错误信息，不泄露连续失败次数，防范用户名探测枚举
	}

	// 登录成功，重置失败计数与锁定状态
	if user.FailedLoginCount > 0 || user.LockedUntil != nil {
		_ = repository.DefaultUserRepository.UpdateUserFields(user.ID, map[string]interface{}{
			"failed_login_count": 0,
			"locked_until":       nil,
		})
		user.FailedLoginCount = 0
		user.LockedUntil = nil
	}

	// 存量明文医疗密钥自动静默升级为 Bcrypt 慢哈希存储（抗脱库离线爆破）
	if user.MedicalKey != "" && user.MedicalKeyHash == "" {
		newHash, hErr := HashMedicalKeyBcrypt(user.MedicalKey)
		if hErr != nil {
			newHash = HashMedicalKey(user.MedicalKey, user.UserNo)
		}
		_ = repository.DefaultUserRepository.UpdateMedicalKeyMigration(user.ID, newHash)
		user.MedicalKeyHash = newHash
		user.MedicalKey = ""
	}

	// 填补关联名称
	if user.HospitalID > 0 {
		if hosp, err := repository.DefaultHospitalRepository.FindByID(user.HospitalID); err == nil {
			user.HospitalName = hosp.Name
			st := hosp.Status
			user.HospitalStatus = &st
		}
	}
	if user.DepartmentID > 0 {
		if dept, err := repository.DefaultHospitalRepository.FindDepartmentByID(user.DepartmentID); err == nil {
			user.DepartmentName = dept.Name
		}
	}

	user.HasMedicalKey = (user.MedicalKeyHash != "" || user.MedicalKey != "")
	user.MedicalKey = "" // 严格屏蔽明文输出，与 GetProfile 保持完全对称

	token, err := authjwt.GenerateToken(authjwt.TokenSubject{
		UserID:              user.ID,
		UserNo:              user.UserNo,
		Username:            user.Username,
		Role:                user.Role,
		HospitalID:          user.HospitalID,
		DepartmentID:        user.DepartmentID,
		MustChangePwd:       user.MustChangePwd,
		PasswordChangedAtNs: user.PasswordChangedAtNs,
	}, config.AppConfig.Server.JWTSecret, config.AppConfig.Server.JWTExpireHours)
	if err != nil {
		return "", nil, err
	}

	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        user.ID,
		OperationType: "LOGIN",
		TargetType:    "USER",
		TargetID:      user.UserNo,
		HospitalID:    user.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		RiskScore:     0,
		Source:        "WEB",
		Reason:        "身份密码鉴权成功通过",
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})
	return token, user, nil
}

func (s *AuthService) GetProfile(userID uint64) (*model.User, error) {
	u, err := repository.DefaultUserRepository.FindByID(userID)
	if err != nil {
		return nil, err
	}
	if u.HospitalID > 0 {
		if hosp, err := repository.DefaultHospitalRepository.FindByID(u.HospitalID); err == nil {
			u.HospitalName = hosp.Name
			st := hosp.Status
			u.HospitalStatus = &st
		}
	}
	if u.DepartmentID > 0 {
		if dept, err := repository.DefaultHospitalRepository.FindDepartmentByID(u.DepartmentID); err == nil {
			u.DepartmentName = dept.Name
		}
	}

	u.HasMedicalKey = (u.MedicalKeyHash != "" || u.MedicalKey != "")
	u.MedicalKey = "" // 严格屏蔽明文输出
	if u.Role == "patient" {
		profile, pErr := repository.DefaultEmergencyProfileRepository.FindByPatientID(u.ID)
		if pErr != nil {
			profile = nil
		}
		vitalsMap, authRecsMap := collectAuthorizedClinicalSummary([]uint64{u.ID}, u.ID, "patient")
		existingChronic := ""
		if profile != nil {
			existingChronic = profile.ChronicDiseases
		}
		authRecs := authRecsMap[u.ID]
		derivedChronics := ExtractDerivedChronicDiseases(authRecs, existingChronic)
		derivedAllergyClues := ExtractDerivedAllergyClues(authRecs)
		ApplyEmergencyProfileToUser(u, profile, vitalsMap[u.ID], derivedChronics, derivedAllergyClues, true)
	}
	return u, nil
}

func (s *AuthService) RegisterPatient(username, password, realName, idCard, phone string) (*model.User, error) {
	return s.RegisterPatientWithContext(username, password, realName, idCard, phone, "SYSTEM_INTERNAL", "Internal")
}

func (s *AuthService) RegisterPatientWithContext(username, password, realName, idCard, phone, clientIP, userAgent string) (*model.User, error) {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}
	username = strings.TrimSpace(username)
	realName = strings.TrimSpace(realName)
	if len(username) < 3 {
		return nil, errors.New("登录账号名长度至少为 3 个字符")
	}
	if err := security.ValidatePasswordStrength(password); err != nil {
		return nil, err
	}
	if realName == "" {
		return nil, errors.New("请填写就诊人真实姓名")
	}
	phone = strings.TrimSpace(phone)
	idCard = strings.TrimSpace(idCard)
	if phone != "" && !reCNPhone.MatchString(phone) {
		return nil, errors.New("手机号格式不正确，请输入合法的 11 位中国大陆手机号")
	}
	if idCard != "" && !reCNIDCard.MatchString(idCard) {
		return nil, errors.New("身份证号格式不正确，请输入合法的 18 位居民身份证号码")
	}

	nameCnt, err := repository.DefaultUserRepository.CountByUsername(username)
	if err != nil {
		return nil, fmt.Errorf("校验登录账号唯一性失败: %w", err)
	}
	noCnt, err := repository.DefaultUserRepository.CountByUserNo(username)
	if err != nil {
		return nil, fmt.Errorf("校验业务编号唯一性失败: %w", err)
	}
	if nameCnt > 0 || noCnt > 0 {
		return nil, errors.New("该登录账号名已被占用或与既有业务编号冲突，请更换其他用户名")
	}

	if phone != "" {
		exists, err := repository.DefaultUserRepository.UserExistsByPhone(phone, 0)
		if err != nil {
			return nil, fmt.Errorf("校验手机号唯一性失败: %w", err)
		}
		if exists {
			return nil, errors.New("该手机号已在健康网络中绑定，请更换手机号或直接使用原账号登录")
		}
	}

	if idCard != "" {
		exists, err := repository.DefaultUserRepository.UserExistsByIDCard(idCard, 0)
		if err != nil {
			return nil, fmt.Errorf("校验身份证号唯一性失败: %w", err)
		}
		if exists {
			return nil, errors.New("该居民身份证号已在健康网络中建档，请直接使用原账号登录")
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	randBytes := make([]byte, 3)
	_, _ = rand.Read(randBytes)
	userNo := fmt.Sprintf("PAT_%s%s", time.Now().Format("200601"), hex.EncodeToString(randBytes))

	user := model.User{
		UserNo:       userNo,
		Username:     username,
		PasswordHash: string(hash),
		RealName:     realName,
		Role:         "patient",
		Phone:        phone,
		IDCard:       idCard,
		Status:       "NORMAL",
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	if err := repository.DefaultUserRepository.Create(&user); err != nil {
		return nil, err
	}

	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        user.ID,
		OperationType: "REGISTER",
		TargetType:    "USER",
		TargetID:      user.UserNo,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		Reason:        "新患者账户建档注册",
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})
	return &user, nil
}

// UpdateProfile 修改个人基本信息（真实姓名、手机号、身份证号、职称）
func (s *AuthService) UpdateProfile(userID uint64, realName, phone, idCard, title string) (*model.User, error) {
	return s.UpdateProfileWithContext(userID, realName, phone, idCard, title, "", "SYSTEM_INTERNAL", "Internal")
}

func (s *AuthService) UpdateProfileWithContext(userID uint64, realName, phone, idCard, title, avatar, clientIP, userAgent string) (*model.User, error) {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}

	u, err := repository.DefaultUserRepository.FindByID(userID)
	if err != nil {
		return nil, errors.New("用户不存在")
	}

	updates := map[string]interface{}{
		"updated_at": time.Now(),
	}

	trimmedRealName := strings.TrimSpace(realName)
	phone = strings.TrimSpace(phone)
	idCard = strings.TrimSpace(idCard)

	// 受控执业/监管角色禁止在个人中心直接篡改真实姓名或身份证号，必须走「实名信息变更工单」审批流
	if isGovernedStaffRole(u.Role) {
		if trimmedRealName != "" && trimmedRealName != strings.TrimSpace(u.RealName) {
			return nil, errors.New("安全拦截：执业/监管账号修改真实姓名须提交「实名信息变更工单」，经管理员审核通过后生效")
		}
		if idCard != "" && idCard != strings.TrimSpace(u.IDCard) {
			return nil, errors.New("安全拦截：执业/监管账号修改身份证号须提交「实名信息变更工单」，经管理员审核通过后生效")
		}
	} else if trimmedRealName != "" {
		updates["real_name"] = trimmedRealName
		u.RealName = trimmedRealName
	}

	if phone != "" {
		if !reCNPhone.MatchString(phone) {
			return nil, errors.New("手机号格式不正确，请输入合法的 11 位中国大陆手机号")
		}
		if phone != u.Phone {
			exists, err := repository.DefaultUserRepository.UserExistsByPhone(phone, userID)
			if err != nil {
				return nil, fmt.Errorf("校验联系电话唯一性失败: %w", err)
			}
			if exists {
				return nil, errors.New("该联系电话已被其他账号占用")
			}
		}
		updates["phone"] = phone
		u.Phone = phone
	}
	if idCard != "" && idCard != u.IDCard {
		if !reCNIDCard.MatchString(idCard) {
			return nil, errors.New("身份证号格式不正确，请输入合法的 18 位居民身份证号码")
		}
		exists, err := repository.DefaultUserRepository.UserExistsByIDCard(idCard, userID)
		if err != nil {
			return nil, fmt.Errorf("校验身份证号唯一性失败: %w", err)
		}
		if exists {
			return nil, errors.New("该居民身份证号已被其他健康档案占用")
		}
		updates["id_card"] = idCard
		u.IDCard = idCard
	}
	if u.Role == "admin" && title != "" {
		updates["title"] = title
		u.Title = title
	}
	if avatar != "" {
		if err := security.ValidateAvatarDataURI(avatar); err != nil {
			return nil, err
		}
		updates["avatar"] = avatar
		u.Avatar = avatar
	}

	if err := repository.DefaultUserRepository.UpdateUserFields(userID, updates); err != nil {
		return nil, err
	}

	if u.HospitalID > 0 {
		if hosp, err := repository.DefaultHospitalRepository.FindByID(u.HospitalID); err == nil {
			u.HospitalName = hosp.Name
			st := hosp.Status
			u.HospitalStatus = &st
		}
	}
	if u.DepartmentID > 0 {
		if dept, err := repository.DefaultHospitalRepository.FindDepartmentByID(u.DepartmentID); err == nil {
			u.DepartmentName = dept.Name
		}
	}

	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        u.ID,
		OperationType: "UPDATE",
		TargetType:    "USER",
		TargetID:      u.UserNo,
		HospitalID:    u.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		Reason:        "个人信息资料更新",
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})
	u.HasMedicalKey = (strings.TrimSpace(u.MedicalKeyHash) != "" || strings.TrimSpace(u.MedicalKey) != "")
	u.PasswordHash = ""
	u.MedicalKey = ""
	u.MedicalKeyHash = ""
	return u, nil
}

// UpdateAvatar 更新或清除用户自定义头像
func (s *AuthService) UpdateAvatar(userID uint64, avatarData, clientIP, userAgent string) (*model.User, error) {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}
	if err := security.ValidateAvatarDataURI(avatarData); err != nil {
		return nil, err
	}

	u, err := repository.DefaultUserRepository.FindByID(userID)
	if err != nil {
		return nil, errors.New("用户不存在")
	}

	updates := map[string]interface{}{
		"avatar":     avatarData,
		"updated_at": time.Now(),
	}

	if err := repository.DefaultUserRepository.UpdateUserFields(userID, updates); err != nil {
		return nil, err
	}
	u.Avatar = avatarData

	if u.HospitalID > 0 {
		if hosp, err := repository.DefaultHospitalRepository.FindByID(u.HospitalID); err == nil {
			u.HospitalName = hosp.Name
			st := hosp.Status
			u.HospitalStatus = &st
		}
	}
	if u.DepartmentID > 0 {
		if dept, err := repository.DefaultHospitalRepository.FindDepartmentByID(u.DepartmentID); err == nil {
			u.DepartmentName = dept.Name
		}
	}

	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        u.ID,
		OperationType: "UPDATE_AVATAR",
		TargetType:    "USER",
		TargetID:      u.UserNo,
		HospitalID:    u.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		RiskScore:     0,
		Source:        "WEB",
		Reason:        "更新个人自定义头像",
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})

	u.HasMedicalKey = (strings.TrimSpace(u.MedicalKeyHash) != "" || strings.TrimSpace(u.MedicalKey) != "")
	u.PasswordHash = ""
	u.MedicalKey = ""
	u.MedicalKeyHash = ""
	return u, nil
}

// ChangePassword 用户自主修改登录密码
func (s *AuthService) ChangePassword(userID uint64, oldPassword, newPassword string) error {
	_, err := s.ChangePasswordWithContext(userID, oldPassword, newPassword, "SYSTEM_INTERNAL", "Internal")
	return err
}

func (s *AuthService) ChangePasswordWithContext(userID uint64, oldPassword, newPassword, clientIP, userAgent string) (*model.User, error) {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}

	if err := security.ValidatePasswordStrength(newPassword); err != nil {
		return nil, err
	}

	u, err := repository.DefaultUserRepository.FindByID(userID)
	if err != nil {
		return nil, errors.New("用户不存在")
	}

	// 严格校验原密码（坚决杜绝任何明文固定密码绕过漏洞）
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(oldPassword)); err != nil {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        u.ID,
			OperationType: "UPDATE_PWD_FAILED",
			TargetType:    "USER",
			TargetID:      u.UserNo,
			HospitalID:    u.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			RiskScore:     50,
			Source:        "WEB",
			Reason:        "修改密码原密码校验失败",
			IPAddress:     clientIP,
			UserAgent:     userAgent,
		})
		return nil, errors.New("原登录密码校验错误，请输入正确的当前密码")
	}

	// 禁止新密码与当前密码相同（防止通过提交相同密码清空 MustChangePwd 强制改密标记）
	if newPassword == oldPassword ||
		bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(newPassword)) == nil {
		return nil, errors.New("新密码不能与原密码相同，请设置新的强密码")
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	nowNs := now.UnixNano()
	if u.PasswordChangedAtNs >= nowNs {
		nowNs = u.PasswordChangedAtNs + 1
	}
	if err := repository.DefaultUserRepository.UpdateUserFields(userID, map[string]interface{}{
		"password_hash":          string(newHash),
		"must_change_pwd":        false,
		"password_changed_at_ns": nowNs,
		"updated_at":             now,
	}); err != nil {
		return nil, err
	}
	repository.CachePasswordChangedAtNs(userID, nowNs, 24*time.Hour)
	repository.CacheUserMustChangePwd(userID, false, 24*time.Hour)
	// 改密后立即主动断开该用户所有活跃 SSE 长连接，阻断旧会话继续接收实时敏感推送
	sse.Default.DisconnectUser(userID)

	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        u.ID,
		OperationType: "UPDATE_PWD",
		TargetType:    "USER",
		TargetID:      u.UserNo,
		HospitalID:    u.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		Reason:        "用户自主更新登录密码",
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})

	u.MustChangePwd = false
	u.PasswordChangedAtNs = nowNs
	u.UpdatedAt = now
	if u.HospitalID > 0 {
		if hosp, hErr := repository.DefaultHospitalRepository.FindByID(u.HospitalID); hErr == nil {
			u.HospitalName = hosp.Name
			st := hosp.Status
			u.HospitalStatus = &st
		}
	}
	if u.DepartmentID > 0 {
		if dept, dErr := repository.DefaultHospitalRepository.FindDepartmentByID(u.DepartmentID); dErr == nil {
			u.DepartmentName = dept.Name
		}
	}
	u.HasMedicalKey = (u.MedicalKeyHash != "" || u.MedicalKey != "")
	u.PasswordHash = ""
	u.MedicalKey = ""
	u.MedicalKeyHash = ""
	return u, nil
}

// UpdateMedicalKey 用户/患者修改跨院病历调阅专属密钥（用于现场调阅即时授权解锁）
func (s *AuthService) UpdateMedicalKey(userID uint64, oldKey, newKey string) error {
	return s.UpdateMedicalKeyWithContext(userID, oldKey, newKey, "SYSTEM_INTERNAL", "Internal")
}

func (s *AuthService) UpdateMedicalKeyWithContext(userID uint64, oldKey, newKey, clientIP, userAgent string) error {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}

	newKey = strings.TrimSpace(newKey)
	if len(newKey) < 6 {
		return errors.New("新调阅密钥长度至少为 6 位字符（建议 6 位数字或安全口令）")
	}

	u, err := repository.DefaultUserRepository.FindByID(userID)
	if err != nil {
		return errors.New("用户档案不存在")
	}

	// 若已存在调阅密钥或哈希，强制校验原密钥
	if u.MedicalKeyHash != "" || u.MedicalKey != "" {
		if !VerifyMedicalKey(oldKey, u.UserNo, u.MedicalKeyHash, u.MedicalKey) {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        u.ID,
				OperationType: "UPDATE_MED_KEY_FAILED",
				TargetType:    "USER",
				TargetID:      u.UserNo,
				HospitalID:    u.HospitalID,
				Result:        "INTERCEPTED",
				RiskLevel:     "HIGH",
				RiskScore:     60,
				Source:        "WEB",
				Reason:        "原调阅密钥校验错误",
				IPAddress:     clientIP,
				UserAgent:     userAgent,
			})
			return errors.New("原调阅密钥校验错误，请输入正确的当前密钥")
		}
	}

	newHash, hErr := HashMedicalKeyBcrypt(newKey)
	if hErr != nil {
		return fmt.Errorf("调阅密钥加密存储失败: %w", hErr)
	}

	if err := repository.DefaultUserRepository.UpdateUserFields(userID, map[string]interface{}{
		"medical_key_hash": newHash,
		"medical_key":      "", // 彻底清空数据库中历史明文残留
		"updated_at":       time.Now(),
	}); err != nil {
		return err
	}

	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        u.ID,
		OperationType: "UPDATE_MED_KEY",
		TargetType:    "USER",
		TargetID:      u.UserNo,
		HospitalID:    u.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		RiskScore:     10,
		Source:        "WEB",
		Reason:        "调阅密钥已加盐更新，旧明文已清空",
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})
	return nil
}

// BlacklistLogoutTokens 同时将规范键与原始 Token 写入黑名单，使会话及关联票据立即失效。
func (s *AuthService) BlacklistLogoutTokens(tokenKey, tokenStr string, ttl time.Duration) (error, error) {
	return repository.BlacklistToken(tokenKey, ttl), repository.BlacklistToken(tokenStr, ttl)
}

// ResolveTicketIssuedAtNano 返回用于 SSE/附件一次性票据的签发纳秒时间戳（不早于最近改密时间）。
func (s *AuthService) ResolveTicketIssuedAtNano(userID uint64) int64 {
	ticketIatNs := time.Now().UnixNano()
	if pwdChangedNs, ok := repository.GetPasswordChangedAtNs(userID); ok && pwdChangedNs > ticketIatNs {
		return pwdChangedNs
	}
	return ticketIatNs
}

// StoreSSETicket 保存一次性接入票据载荷至缓存/Redis。
func (s *AuthService) StoreSSETicket(ticket, payload string, ttl time.Duration) error {
	return repository.StoreSSETicket(ticket, payload, ttl)
}
