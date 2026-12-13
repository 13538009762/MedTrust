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
