package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/captcha"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
	"medtrust-backend/router"
	"medtrust-backend/service"
	"strings"
)

func main() {
	cfg, err := config.LoadConfig("./config/config.yaml")
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	if err := cfg.Validate(); err != nil {
		log.Fatalf("Config security validation failed: %v", err)
	}
	fmt.Printf("[MedTrust] Configuration validated successfully (Mode: %s)\n", cfg.AppEnv)

	// WP-09: 启动期加密配置校验——生产/Fabric 模式未配置主密钥即 fail-fast；dev/test 仅一次性警告
	if err := crypto.ValidateCryptoConfig(strings.ToLower(strings.TrimSpace(cfg.AppEnv)),
		cfg.IsFabricMode(),
		strings.TrimSpace(cfg.Security.AESMasterKey) != ""); err != nil {
		log.Fatalf("Crypto boot validation failed: %v", err)
	}

	// 1. 初始化数据库与自动迁移（内部已完成幂等标准测试种子数据注入）
	_, err = repository.InitDB()
	if err != nil {
		log.Fatalf("Failed to init DB: %v", err)
	}
	fmt.Println("[MedTrust] MySQL Database Connected & AutoMigrated Successfully")

	// 注册区块链底层存证交易与本地数据双写记录器 (支持论文 4.3.2 节 blockchain_transactions)
	blockchain.SetTxRecorder(func(bType, bID, txID string, blockNo uint64, channel, cc, status string) {
		if repository.DB != nil {
			rec := model.BlockchainTransaction{
				BusinessType:  bType,
				BusinessID:    bID,
				TxID:          txID,
				BlockNo:       blockNo,
				ChannelName:   channel,
				ChaincodeName: cc,
				Status:        status,
				CreatedAt:     time.Now(),
			}
			_ = repository.DB.Create(&rec).Error
		}
	})

	// 2. 初始化 Redis 客户端并检测连通性 (若无 Redis 则自动平滑降级至 MemoryCache 内存缓存)
	repository.InitRedis()
	captcha.Configure(func() string {
		return config.AppConfig.Server.JWTSecret
	}, repository.ConsumeCaptchaTokenNX)

	// 3. 双模驱动初始化 (Blockchain: Fabric Live vs. Local Mock, IPFS: Kubo Live vs. Local Mock)
	blockchain.InitBlockchainService(cfg.Blockchain.LedgerDir, blockchain.FabricGatewayConfig{
		Mode:               cfg.Blockchain.Mode,
		Enabled:            cfg.Blockchain.Fabric.Enabled,
		PeerEndpoint:       cfg.Blockchain.Fabric.PeerEndpoint,
		GatewayPeer:        cfg.Blockchain.Fabric.GatewayPeer,
		MSPID:              cfg.Blockchain.Fabric.MSPID,
		ChannelID:          cfg.Blockchain.ChannelID,
		ChaincodeID:        cfg.Blockchain.ChaincodeID,
		TLSCertPath:        cfg.Blockchain.Fabric.TLSCertPath,
		CertPath:           cfg.Blockchain.Fabric.CertPath,
		KeyPath:            cfg.Blockchain.Fabric.KeyPath,
		SupervisorMSPID:    cfg.Blockchain.Fabric.SupervisorMSPID,
		SupervisorCertPath: cfg.Blockchain.Fabric.SupervisorCertPath,
		SupervisorKeyPath:  cfg.Blockchain.Fabric.SupervisorKeyPath,
	})
	service.InitMedicalService(cfg.IPFS.Mode, cfg.IPFS.APIURL, cfg.IPFS.StorageDir)
	service.InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)

	// 4. 先完成标准种子病历账本锚定与超宽限期孤儿密文清理，再启动后台定时维护协程，杜绝启动期并发竞态
	service.EnsureBaselineLedgerAnchored()
	_, _, _ = service.CleanOrphanedIPFSFiles()
	fmt.Println("[MedTrust] Fabric Ledger & IPFS Engine Initialized with Baseline Assets")

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	service.StartBackgroundMaintenance(bgCtx)

	r := router.SetupRouter()
	var trustedProxies []string
	for _, p := range strings.Split(strings.TrimSpace(cfg.Security.TrustedProxies), ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			trustedProxies = append(trustedProxies, p)
		}
	}
	// 默认不信任任何代理头（防本机直连伪造 X-Forwarded-For），仅在容器/反向代理拓扑下显式通过 TRUSTED_PROXIES 声明
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		log.Fatalf("Configure SetTrustedProxies failed: %v", err)
	}

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	srv := &http.Server{
		Addr:           addr,
		Handler:        r,
		ReadTimeout:    15 * time.Second,
		WriteTimeout:   60 * time.Second,
		IdleTimeout:    120 * time.Second,
		MaxHeaderBytes: 1 << 20, // 1MB HTTP 标头限制 (防 DOS)
	}

	go func() {
		fmt.Printf("[MedTrust] Hardened HTTP Server listening on http://127.0.0.1%s\n", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server ListenAndServe failed: %v", err)
		}
	}()

	// 监听系统中断信号实现优雅关机 (Graceful Shutdown)
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit
	fmt.Println("\n[MedTrust] Shutting down server gracefully...")

	bgCancel()
	sse.Default.CloseAll()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("[MedTrust] ⚠️ Server forced to shutdown (continuing resource cleanup): %v", err)
	}
	middleware.StopAllRateLimiters()
	drainCtx, drainCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer drainCancel()
	service.ShutdownAuditWorkers(drainCtx)
	if closer, ok := blockchain.DefaultService.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
	repository.CloseRedis()
	repository.CloseAllCaches()
	if repository.DB != nil {
		if sqlDB, err := repository.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	fmt.Println("[MedTrust] Server exited cleanly.")
}
