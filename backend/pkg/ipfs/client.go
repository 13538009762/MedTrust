package ipfs

import (
	"bytes"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ErrIPFSNodeUnavailable 标识严格实网模式（fabric + live）下 Kubo 节点不可达或拒绝写入，
// 上层必须保持 PENDING 等待补偿，严禁伪造离线 CID 上链锚定。
var ErrIPFSNodeUnavailable = errors.New("IPFS Kubo 节点不可达，严格模式拒绝生成离线伪 CID")

// ComputeCIDv1Raw 计算符合 Multiformats 标准的 CIDv1 (raw codec 0x55 + sha2-256 0x12 0x20 + base32lower 'b')
func ComputeCIDv1Raw(data []byte) string {
	sum := sha256.Sum256(data)
	raw := make([]byte, 4+len(sum))
	raw[0] = 0x01 // CIDv1
	raw[1] = 0x55 // raw multicodec
	raw[2] = 0x12 // sha2-256 multihash
	raw[3] = 0x20 // digest length 32
	copy(raw[4:], sum[:])
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	return "b" + strings.ToLower(enc)
}

const maxIPFSReadBytes = 64 << 20 // 64MB 单次读取大小上限，防恶意大响应耗尽内存

var validCIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{4,128}$`)

func writeFileAtomic(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(dir, ".ipfs-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0644); err != nil {
		_ = err // Windows 上部分文件系统忽略 chmod，继续尝试重命名
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		// Windows 上目标文件已存在时 os.Rename 会失败；内容寻址下内容一致直接复用并清理临时文件，否则先删再重命名
		if existing, rErr := os.ReadFile(targetPath); rErr == nil {
			if bytes.Equal(existing, data) {
				return nil
			}
			_ = os.Remove(targetPath)
			if err2 := os.Rename(tmpPath, targetPath); err2 != nil {
				return err2
			}
			success = true
			return nil
		}
		return err
	}
	success = true
	return nil
}

func readLimitedBody(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("IPFS 响应体超过安全上限 (%d bytes)", limit)
	}
	return data, nil
}

func validateCID(cid string) error {
	if !validCIDRe.MatchString(cid) {
		return fmt.Errorf("非法的 IPFS CID 格式")
	}
	return nil
}

// IPFSService IPFS 统一服务接口 (支持 Live 与 Mock 降级互换)
type IPFSService interface {
	Add(cipherBytes []byte) (cid string, err error)
	Cat(cid string) (cipherBytes []byte, err error)
	// CatVerified 供防篡改验真使用：bypassLocalCache=true 时绕过本地缓存直连 Kubo 拉取远端真实块，
	// 防止本地干净缓存掩盖远程 IPFS 块损坏或丢失。
	CatVerified(cid string, bypassLocalCache bool) (cipherBytes []byte, err error)
	PutData(ciphertext []byte) (string, error)
	GetData(cid string) ([]byte, error)
	// Delete 清理已写入但后续步骤失败的孤儿密文（DB 事务回滚时调用）。
	// 尽力而为语义：失败不阻断主流程，由调用方记日志。
	Delete(cid string) error
	// Status 实时探测当前 IPFS 适配器模式与节点连通性（live 模式带短 TTL 缓存）
	Status() (mode string, connected bool, message string)
}

// KuboLiveClient 通过 Kubo HTTP API 连接真实 Docker 容器或守护节点的实现
type KuboLiveClient struct {
	apiURL          string
	storageDir      string
	strictLive      bool
	client          *http.Client
	probeClient     *http.Client
	fallback        *LocalMockIPFSClient
	statusMu        sync.Mutex
	statusCheckedAt time.Time
	cachedConnected bool
	cachedMessage   string
}

type ipfsAddResponse struct {
	Name string `json:"Name"`
	Hash string `json:"Hash"`
	Size string `json:"Size"`
}

type ipfsIDResponse struct {
	ID string `json:"ID"`
}

func NewKuboLiveClient(apiURL, storageDir string) *KuboLiveClient {
	return NewKuboLiveClientWithStrict(apiURL, storageDir, false)
}

// NewKuboLiveClientWithStrict 创建支持严格实网门禁的 Kubo 客户端：
// 当 strictLive=true（fabric + live 模式）时，Kubo 不可达直接返回 ErrIPFSNodeUnavailable，
// 绝不降级生成真实节点无法寻址的离线 CID 上链。
func NewKuboLiveClientWithStrict(apiURL, storageDir string, strictLive bool) *KuboLiveClient {
	_ = os.MkdirAll(storageDir, 0755)
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
	}
	return &KuboLiveClient{
		apiURL:      apiURL,
		storageDir:  storageDir,
		strictLive:  strictLive,
		client:      &http.Client{Timeout: 90 * time.Second, Transport: transport},
		probeClient: &http.Client{Timeout: 1500 * time.Millisecond},
		fallback:    NewLocalMockIPFSClient(storageDir),
	}
}

// StorageDir 返回该客户端绑定的本地缓存目录
func (c *KuboLiveClient) StorageDir() string {
	return c.storageDir
}

func (c *KuboLiveClient) Add(cipherBytes []byte) (string, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	fw, err := w.CreateFormFile("file", "encrypted_record.bin")
	var lastErr error
	if err == nil {
		if _, wErr := fw.Write(cipherBytes); wErr != nil {
			_ = w.Close()
			lastErr = fmt.Errorf("写入 Kubo multipart 数据流失败: %w", wErr)
		} else if cErr := w.Close(); cErr != nil {
			lastErr = fmt.Errorf("关闭 Kubo multipart 写入器失败: %w", cErr)
		} else if req, reqErr := http.NewRequest("POST", c.apiURL+"/api/v0/add", &b); reqErr == nil {
			req.Header.Set("Content-Type", w.FormDataContentType())
			resp, doErr := c.client.Do(req)
			if doErr == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					bodyBytes, readErr := readLimitedBody(resp.Body, 1<<20)
					if readErr == nil {
						var addResp ipfsAddResponse
						if jErr := json.Unmarshal(bodyBytes, &addResp); jErr == nil && addResp.Hash != "" {
							realCID := addResp.Hash
							if err := validateCID(realCID); err != nil {
								return "", err
							}
							localPath := filepath.Join(c.storageDir, realCID)
							_ = writeFileAtomic(localPath, cipherBytes)
							log.Printf("[IPFS-Live] 成功写入真实 IPFS 节点，CID: %s", realCID)
							return realCID, nil
						} else {
							lastErr = fmt.Errorf("解析 Kubo /api/v0/add 响应失败: %v", jErr)
						}
					} else {
						lastErr = readErr
					}
				} else {
					lastErr = fmt.Errorf("Kubo /api/v0/add 返回非 200 状态码 (%d)", resp.StatusCode)
					log.Printf("[IPFS-Live] 节点返回非 200 状态码 (%d)", resp.StatusCode)
				}
			} else {
				lastErr = doErr
			}
		} else {
			lastErr = reqErr
		}
	} else {
		lastErr = err
	}

	if c.strictLive {
		log.Printf("[IPFS-Live] ❌ 严格实网模式 (fabric+live) 下 Kubo 写入失败，拒绝伪造离线 CID: endpoint=%s err=%v", c.apiURL, lastErr)
		return "", fmt.Errorf("%w: %v", ErrIPFSNodeUnavailable, lastErr)
	}

	// 非严格模式（mock/demo）允许平滑降级写入本地标准 CIDv1 适配器
	log.Printf("[IPFS-Live] 节点连接异常，自动降级本地标准 CIDv1 存储: %s", c.apiURL)
	return c.fallback.Add(cipherBytes)
}

func (c *KuboLiveClient) Cat(cid string) ([]byte, error) {
	return c.CatVerified(cid, false)
}

func (c *KuboLiveClient) CatVerified(cid string, bypassLocalCache bool) ([]byte, error) {
	if err := validateCID(cid); err != nil {
		return nil, err
	}
	localPath := filepath.Join(c.storageDir, cid)
	if !bypassLocalCache {
		if data, err := os.ReadFile(localPath); err == nil && len(data) > 0 {
			return data, nil
		}
	}

	reqURL := fmt.Sprintf("%s/api/v0/cat?arg=%s", c.apiURL, url.QueryEscape(cid))
	resp, err := c.client.Post(reqURL, "", nil)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			remoteData, readErr := readLimitedBody(resp.Body, maxIPFSReadBytes)
			if readErr == nil && len(remoteData) > 0 {
				if !bypassLocalCache {
					_ = writeFileAtomic(localPath, remoteData)
				}
				return remoteData, nil
			}
			if bypassLocalCache {
				return nil, fmt.Errorf("Kubo /api/v0/cat 读取响应失败 (cid=%s): %v", cid, readErr)
			}
		} else if bypassLocalCache {
			// Kubo 节点明确可达且返回 404/500（块丢失或损坏），严禁回退本地缓存掩盖！
			return nil, fmt.Errorf("Kubo /api/v0/cat 校验失败，节点返回状态码 %d (cid=%s)", resp.StatusCode, cid)
		}
	} else if c.strictLive && bypassLocalCache {
		return nil, fmt.Errorf("%w (cid=%s): %v", ErrIPFSNodeUnavailable, cid, err)
	}

	return c.fallback.CatVerified(cid, bypassLocalCache)
}

func (c *KuboLiveClient) PutData(ciphertext []byte) (string, error) {
	return c.Add(ciphertext)
}

func (c *KuboLiveClient) GetData(cid string) ([]byte, error) {
	return c.Cat(cid)
}

// Delete 尽力清理本地缓存副本并尽力通知 Kubo unpin。
// 说明：IPFS 内容寻址存储无法真正"删除"已被其他节点固定的块，此处只做本节点清理，
// 目的是避免本地上传失败留下的孤儿密文长期占用磁盘与被无谓固定。
func (c *KuboLiveClient) Delete(cid string) error {
	if cid == "" {
		return nil
	}
	if err := validateCID(cid); err != nil {
		return err
	}
	localPath := filepath.Join(c.storageDir, cid)
	if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("清理本地 IPFS 缓存失败: %w", err)
	}
	// 尽力 unpin，失败不影响主流程（Kubo 不可达时忽略）
	pinURL := fmt.Sprintf("%s/api/v0/pin/rm?arg=%s", c.apiURL, url.QueryEscape(cid))
	if resp, err := c.probeClient.Post(pinURL, "", nil); err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}
	return nil
}

const ipfsStatusCacheTTL = 5 * time.Second

// Status 探测真实 Kubo 节点 /api/v0/id 健康状态（5 秒 TTL 缓存，防止高频轮询阻塞）。
func (c *KuboLiveClient) Status() (string, bool, string) {
	c.statusMu.Lock()
	defer c.statusMu.Unlock()

	if !c.statusCheckedAt.IsZero() && time.Since(c.statusCheckedAt) < ipfsStatusCacheTTL {
		return "live", c.cachedConnected, c.cachedMessage
	}

	probe := c.probeClient
	if probe == nil {
		probe = &http.Client{Timeout: 1500 * time.Millisecond}
	}

	connected := false
	message := "IPFS Kubo 节点离线（当前已启用本地密文降级存储）"
	if c.strictLive {
		message = "IPFS Kubo 节点离线（严格实网模式，上传将被阻断）"
	}

	reqURL := strings.TrimRight(c.apiURL, "/") + "/api/v0/id"
	req, err := http.NewRequest(http.MethodPost, reqURL, nil)
	if err == nil {
		resp, doErr := probe.Do(req)
		if doErr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				connected = true
				message = "IPFS Kubo 实网节点在线"
				if bodyBytes, readErr := readLimitedBody(resp.Body, 64<<10); readErr == nil {
					var idResp ipfsIDResponse
					if jErr := json.Unmarshal(bodyBytes, &idResp); jErr == nil && idResp.ID != "" {
						shortID := idResp.ID
						if len(shortID) > 12 {
							shortID = shortID[:8] + "..." + shortID[len(shortID)-4:]
						}
						message = fmt.Sprintf("IPFS Kubo 实网节点在线 (Peer: %s)", shortID)
					}
				}
			}
		}
	}

	c.statusCheckedAt = time.Now()
	c.cachedConnected = connected
	c.cachedMessage = message
	return "live", connected, message
}

// LocalMockIPFSClient 本地降级 Mock 实现 (对密文计算标准 CIDv1 bafkrei... 并写入本地磁盘)
type LocalMockIPFSClient struct {
	storageDir string
	mu         sync.RWMutex
}

func NewLocalMockIPFSClient(storageDir string) *LocalMockIPFSClient {
	_ = os.MkdirAll(storageDir, 0755)
	return &LocalMockIPFSClient{
		storageDir: storageDir,
	}
}

// StorageDir 返回该客户端绑定的本地存储目录
func (m *LocalMockIPFSClient) StorageDir() string {
	return m.storageDir
}

func (m *LocalMockIPFSClient) Add(cipherBytes []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cid := ComputeCIDv1Raw(cipherBytes)

	localPath := filepath.Join(m.storageDir, cid)
	if err := writeFileAtomic(localPath, cipherBytes); err != nil {
		return "", fmt.Errorf("failed to persist to local mock IPFS: %w", err)
	}

	log.Printf("[IPFS-Mock] 密文存入本地模拟 IPFS，标准 CIDv1: %s", cid)
	return cid, nil
}

func (m *LocalMockIPFSClient) Cat(cid string) ([]byte, error) {
	if err := validateCID(cid); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	localPath := filepath.Join(m.storageDir, cid)
	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil, fmt.Errorf("mock IPFS file not found: %s", cid)
	}
	return data, nil
}

func (m *LocalMockIPFSClient) CatVerified(cid string, bypassLocalCache bool) ([]byte, error) {
	data, err := m.Cat(cid)
	if err != nil {
		return nil, err
	}
	if bypassLocalCache && strings.HasPrefix(cid, "bafkrei") && ComputeCIDv1Raw(data) != cid {
		return nil, fmt.Errorf("IPFS 本地密文块内容寻址校验失败: CID=%s 已被篡改", cid)
	}
	return data, nil
}

func (m *LocalMockIPFSClient) PutData(ciphertext []byte) (string, error) {
	return m.Add(ciphertext)
}

func (m *LocalMockIPFSClient) GetData(cid string) ([]byte, error) {
	return m.Cat(cid)
}

// Delete 移除本地模拟存储中的密文文件（上传失败后的孤儿清理）
func (m *LocalMockIPFSClient) Delete(cid string) error {
	if cid == "" {
		return nil
	}
	if err := validateCID(cid); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	localPath := filepath.Join(m.storageDir, cid)
	if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("清理本地模拟 IPFS 文件失败: %w", err)
	}
	return nil
}

// Status 检查本地模拟 IPFS 密文目录是否可用。
func (m *LocalMockIPFSClient) Status() (string, bool, string) {
	info, err := os.Stat(m.storageDir)
	if err == nil && info.IsDir() {
		return "mock", true, "本地模拟 IPFS 密文目录就绪（非实网 Kubo 节点）"
	}
	return "mock", false, "本地模拟 IPFS 存储目录不可用"
}

// CreateIPFSService 工厂函数
func CreateIPFSService(mode, apiURL, storageDir string) IPFSService {
	return CreateIPFSServiceWithOptions(mode, apiURL, storageDir, false)
}

// CreateIPFSServiceWithOptions 创建支持严格实网模式开关的 IPFS 服务实例
func CreateIPFSServiceWithOptions(mode, apiURL, storageDir string, strictLive bool) IPFSService {
	_ = os.MkdirAll(storageDir, 0755)
	if mode == "live" {
		return NewKuboLiveClientWithStrict(apiURL, storageDir, strictLive)
	}
	return NewLocalMockIPFSClient(storageDir)
}

// NewIPFSService 向后兼容旧版初始化构造函数
func NewIPFSService(apiURL, storageDir string) IPFSService {
	return CreateIPFSService("live", apiURL, storageDir)
}
