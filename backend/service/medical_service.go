package service

import (
	"fmt"
	"strings"

	"medtrust-backend/config"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/ipfs"
)

// IPFSConfig 显式 IPFS 驱动初始化配置（替代 InitMedicalService 位置重载参数）
type IPFSConfig struct {
	Mode       string
	APIURL     string
	StorageDir string
}

// MedicalUploadService 病历上传、加密与存证子域服务
type MedicalUploadService struct {
	parent *MedicalService
}

// MedicalQueryService 病历检索、批量组装与权限评估子域服务
type MedicalQueryService struct {
	parent *MedicalService
}

// EncounterService 接诊初诊/终诊与医技检查单流转子域服务
type EncounterService struct {
	parent *MedicalService
}

// MedicalVerifyService 区块链防篡改验真与基线锚定子域服务
type MedicalVerifyService struct {
	parent *MedicalService
}

// RecordQueryFilter 病历列表查询过滤参数结构体（替代 10 参数长签名）
type RecordQueryFilter struct {
	PatientID         uint64
	DoctorID          uint64
	HospitalID        uint64
	ExcludeHospitalID uint64
	CurrentUserID     uint64
	OnlyCrossAccessed bool
	Keyword           string
	DataType          string
	Page              int
	PageSize          int
}

// MedicalService 医疗数据领域兼容门面：按职责聚合 Upload / Query / Encounter / Verify 四个子服务。
type MedicalService struct {
	ipfsService ipfs.IPFSService
	Upload      *MedicalUploadService
	Query       *MedicalQueryService
	Encounter   *EncounterService
	Verify      *MedicalVerifyService
}

var (
	DefaultMedicalService       *MedicalService
	DefaultMedicalUploadService *MedicalUploadService
	DefaultMedicalQueryService  *MedicalQueryService
	DefaultEncounterService     *EncounterService
	DefaultMedicalVerifyService *MedicalVerifyService
)

func isStrictLiveIPFSMode(ipfsMode string) bool {
	return strings.EqualFold(strings.TrimSpace(ipfsMode), "live") &&
		blockchain.DefaultService != nil &&
		strings.EqualFold(strings.TrimSpace(blockchain.DefaultService.GetBlockchainStatus().Mode), "fabric")
}

func newMedicalService(ipfsSvc ipfs.IPFSService) *MedicalService {
	ms := &MedicalService{ipfsService: ipfsSvc}
	ms.Upload = &MedicalUploadService{parent: ms}
	ms.Query = &MedicalQueryService{parent: ms}
	ms.Encounter = &EncounterService{parent: ms}
	ms.Verify = &MedicalVerifyService{parent: ms}
	return ms
}

// InitMedicalServiceWithConfig 使用显式结构体配置初始化医疗核心服务及四个子域服务。
func InitMedicalServiceWithConfig(cfg IPFSConfig) {
	mode := strings.TrimSpace(cfg.Mode)
	apiURL := strings.TrimSpace(cfg.APIURL)
	storageDir := strings.TrimSpace(cfg.StorageDir)
	if mode == "" {
		mode = "live"
	}
	if apiURL == "" {
		apiURL = "http://127.0.0.1:5001"
	}
	if storageDir == "" {
		storageDir = "./data/ipfs_storage"
	}
	ms := newMedicalService(ipfs.CreateIPFSServiceWithOptions(mode, apiURL, storageDir, isStrictLiveIPFSMode(mode)))
	DefaultMedicalService = ms
	DefaultMedicalUploadService = ms.Upload
	DefaultMedicalQueryService = ms.Query
	DefaultEncounterService = ms.Encounter
	DefaultMedicalVerifyService = ms.Verify
}

// InitMedicalService 兼容包装：委托至 InitMedicalServiceWithConfig。
func InitMedicalService(args ...string) {
	cfg := IPFSConfig{
		Mode:       "live",
		APIURL:     "http://127.0.0.1:5001",
		StorageDir: "./data/ipfs_storage",
	}
	if config.AppConfig.IPFS.Mode != "" {
		cfg.Mode = config.AppConfig.IPFS.Mode
	}
	if config.AppConfig.IPFS.APIURL != "" {
		cfg.APIURL = config.AppConfig.IPFS.APIURL
	}
	if config.AppConfig.IPFS.StorageDir != "" {
		cfg.StorageDir = config.AppConfig.IPFS.StorageDir
	}
	if len(args) == 1 {
		cfg.Mode = args[0]
	} else if len(args) == 2 {
		cfg.APIURL = args[0]
		cfg.StorageDir = args[1]
	} else if len(args) >= 3 {
		cfg.Mode = args[0]
		cfg.APIURL = args[1]
		cfg.StorageDir = args[2]
	}
	InitMedicalServiceWithConfig(cfg)
}

func (s *MedicalService) GetIPFSService() ipfs.IPFSService {
	if s == nil || s.ipfsService == nil {
		storageDir := "./data/ipfs_storage"
		apiURL := "http://127.0.0.1:5001"
		mode := "live"
		if config.AppConfig.IPFS.Mode != "" {
			mode = config.AppConfig.IPFS.Mode
		}
		if config.AppConfig.IPFS.APIURL != "" {
			apiURL = config.AppConfig.IPFS.APIURL
		}
		if config.AppConfig.IPFS.StorageDir != "" {
			storageDir = config.AppConfig.IPFS.StorageDir
		}
		return ipfs.CreateIPFSServiceWithOptions(mode, apiURL, storageDir, isStrictLiveIPFSMode(mode))
	}
	return s.ipfsService
}

// GetIPFSData 从 IPFS 节点或本地 IPFS 缓存拉取密文数据
func (s *MedicalService) GetIPFSData(cid string) ([]byte, error) {
	if s.ipfsService == nil {
		return nil, fmt.Errorf("IPFS 服务未初始化")
	}
	return s.ipfsService.GetData(cid)
}
