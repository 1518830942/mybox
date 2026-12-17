package media

import (
	"context"
	"io"
	"net/http"
	"testing"
)

func TestMediaServerTokenGuardAndIcon(t *testing.T) {
	srv, err := Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer srv.Close(context.Background())

	pngSample := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	iconURL := srv.RegisterIcon("abc123", pngSample)

	// Without token must return 401.
	resp, err := http.Get(srv.BaseURL() + "/icons/abc123.png")
	if err != nil {
		t.Fatalf("get without token: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// With valid token must return PNG bytes.
	resp2, err := http.Get(iconURL)
	if err != nil {
		t.Fatalf("get with token: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", resp2.StatusCode)
	}
	body, _ := io.ReadAll(resp2.Body)
	if string(body) != string(pngSample) {
		t.Fatalf("unexpected icon bytes")
	}
}
