package ipfs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestIPFSClient_RejectsTraversalCIDAndRoundtripsValidCID(t *testing.T) {
	dir := t.TempDir()
	mockClient := NewLocalMockIPFSClient(dir)
	liveClient := NewKuboLiveClient("http://127.0.0.1:59999", dir)

	badCIDs := []string{"", ".", "..", "../../etc/passwd", `..\..\windows\win.ini`, "Qm123?arg=evil", "cid/slash"}
	for _, bad := range badCIDs {
		if _, err := mockClient.Cat(bad); err == nil {
			t.Fatalf("LocalMockIPFSClient.Cat 应拒绝非法/路径穿越 CID %q", bad)
		}
		if _, err := liveClient.Cat(bad); err == nil {
			t.Fatalf("KuboLiveClient.Cat 应拒绝非法/路径穿越 CID %q", bad)
		}
		if bad != "" {
			if err := mockClient.Delete(bad); err == nil {
				t.Fatalf("LocalMockIPFSClient.Delete 应拒绝非法/路径穿越 CID %q", bad)
			}
			if err := liveClient.Delete(bad); err == nil {
				t.Fatalf("KuboLiveClient.Delete 应拒绝非法/路径穿越 CID %q", bad)
			}
		}
	}

	payload := []byte("ENCRYPTED_TEST_CIPHER_BLOCK")
	cid, err := liveClient.Add(payload)
	if err != nil {
		t.Fatalf("live fallback Add failed: %v", err)
	}
	got, err := liveClient.Cat(cid)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("live fallback Cat mismatch: err=%v got=%q", err, string(got))
	}
}

func TestKuboLiveClient_CatVerifiedBypassesLocalCacheAndDetectsRemoteCorruption(t *testing.T) {
	dir := t.TempDir()
	goodPayload := []byte("AUTHENTIC_CIPHER_BYTES_FROM_KUBO")
	corruptPayload := []byte("CORRUPTED_REMOTE_KUBO_BLOCK_BYTES")
	goodCID := ComputeCIDv1Raw(goodPayload)

	var mode atomic.Int32 // 0=good, 1=corrupt, 2=missing(500)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v0/add":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"Name": "encrypted_record.bin",
				"Hash": goodCID,
				"Size": "32",
			})
		case "/api/v0/cat":
			switch mode.Load() {
			case 0:
				_, _ = w.Write(goodPayload)
			case 1:
				_, _ = w.Write(corruptPayload)
			default:
				http.Error(w, "block not found", http.StatusInternalServerError)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	liveClient := NewKuboLiveClient(srv.URL, dir)
	cid, err := liveClient.Add(goodPayload)
	if err != nil || cid != goodCID {
		t.Fatalf("Add failed: cid=%s err=%v", cid, err)
	}

	// Simulate remote Kubo block corruption while clean local disk cache still exists
	mode.Store(1)
	gotRemote, err := liveClient.CatVerified(cid, true)
	if err != nil {
		t.Fatalf("CatVerified(bypassLocalCache=true) unexpected err: %v", err)
	}
	if string(gotRemote) != string(corruptPayload) {
		t.Fatalf("CatVerified(bypassLocalCache=true) short-circuited to stale local cache! got=%q want=%q", string(gotRemote), string(corruptPayload))
	}

	// Simulate remote Kubo missing/500 while local disk cache still exists -> MUST fail, NOT hide behind cache
	mode.Store(2)
	if _, err := liveClient.CatVerified(cid, true); err == nil {
		t.Fatalf("CatVerified(bypassLocalCache=true) must return error when Kubo returns 500, not fall back to local cache")
	}
}

func TestKuboLiveClient_StrictLiveRejectsOfflineAddAndMockUsesCIDv1(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("STRICT_LIVE_TEST_PAYLOAD")

	// 1. Offline mock client must generate standard CIDv1 (bafkrei...), not invalid "Qm"+hex
	mockClient := NewLocalMockIPFSClient(dir)
	mockCID, err := mockClient.Add(payload)
	if err != nil {
		t.Fatalf("LocalMockIPFSClient.Add failed: %v", err)
	}
	if !strings.HasPrefix(mockCID, "bafkrei") || mockCID != ComputeCIDv1Raw(payload) {
		t.Fatalf("expected standard CIDv1 bafkrei..., got %q", mockCID)
	}

	// 2. Strict live client (fabric + live mode) must fail when Kubo /api/v0/add is unreachable instead of fabricating offline CID
	strictClient := NewKuboLiveClientWithStrict("http://127.0.0.1:59998", dir, true)
	if cid, err := strictClient.Add(payload); err == nil {
		t.Fatalf("strict live client must NOT fabricate offline CID when Kubo is down, got cid=%q", cid)
	}
}

func TestIPFSClient_StatusChecksRealConnectivityAndMockDir(t *testing.T) {
	dir := t.TempDir()

	// 1. Mock adapter reports mode="mock" and truthful local directory status
	mockClient := NewLocalMockIPFSClient(dir)
	mode, conn, msg := mockClient.Status()
	if mode != "mock" || !conn || !strings.Contains(msg, "本地模拟") {
		t.Fatalf("unexpected mock status: mode=%q connected=%v msg=%q", mode, conn, msg)
	}

	// 2. Live Kubo adapter reports online with Peer ID when /api/v0/id returns 200
	var healthy atomic.Bool
	healthy.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v0/id" {
			http.NotFound(w, r)
			return
		}
		if !healthy.Load() {
			http.Error(w, "node unavailable", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"ID": "12D3KooWTestPeerNode1234567890",
		})
	}))
	defer srv.Close()

	liveClient := NewKuboLiveClientWithStrict(srv.URL, dir, false)
	mode, conn, msg = liveClient.Status()
	if mode != "live" || !conn || !strings.Contains(msg, "12D3KooW...7890") {
		t.Fatalf("unexpected online live status: mode=%q connected=%v msg=%q", mode, conn, msg)
	}

	// 3. After resetting cache, unhealthy server reports connected=false
	healthy.Store(false)
	liveClient.statusMu.Lock()
	liveClient.statusCheckedAt = liveClient.statusCheckedAt.Add(-ipfsStatusCacheTTL - 1)
	liveClient.statusMu.Unlock()

	mode, conn, msg = liveClient.Status()
	if mode != "live" || conn || !strings.Contains(msg, "离线") {
		t.Fatalf("unexpected offline live status: mode=%q connected=%v msg=%q", mode, conn, msg)
	}

	// 4. Closed server also reports connected=false
	srv.Close()
	liveClient.statusMu.Lock()
	liveClient.statusCheckedAt = liveClient.statusCheckedAt.Add(-ipfsStatusCacheTTL - 1)
	liveClient.statusMu.Unlock()

	mode, conn, msg = liveClient.Status()
	if mode != "live" || conn || !strings.Contains(msg, "离线") {
		t.Fatalf("unexpected closed-server live status: mode=%q connected=%v msg=%q", mode, conn, msg)
	}
}

func TestLocalMockIPFSClient_DuplicateAddOverwriteSafe(t *testing.T) {
	dir := t.TempDir()
	mock := NewLocalMockIPFSClient(dir)
	payload := []byte("REPEATED_CIPHER_PAYLOAD_WINDOWS_SAFE")

	cid1, err := mock.Add(payload)
	if err != nil {
		t.Fatalf("first Add failed: %v", err)
	}
	cid2, err := mock.Add(payload)
	if err != nil {
		t.Fatalf("second Add with identical ciphertext failed (Windows os.Rename bug?): %v", err)
	}
	if cid1 != cid2 {
		t.Fatalf("expected deterministic CID match: %s vs %s", cid1, cid2)
	}
	got, err := mock.Cat(cid1)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("Cat after duplicate Add mismatch: err=%v got=%q", err, string(got))
	}
}
