package outboundhttp

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublicClientRejectsPrivateDestinationBeforeDialing(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewPublicClient(Options{Timeout: time.Second})
	response, err := client.Get(server.URL)
	if err == nil {
		_ = response.Body.Close()
		t.Fatal("public-only client reached a loopback server")
	}
	if requests.Load() != 0 {
		t.Fatalf("loopback server received %d requests", requests.Load())
	}
}

func TestPublicClientDisablesProxyAndRequiresTLS12(t *testing.T) {
	client := NewPublicClient(Options{})
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T", client.Transport)
	}
	if transport.Proxy != nil {
		t.Fatal("public-only client inherited environment proxy settings")
	}
	if transport.TLSClientConfig == nil || transport.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		t.Fatal("public-only client does not require TLS 1.2")
	}
}

func TestPublicClientRejectsUnsafeRedirects(t *testing.T) {
	client := NewPublicClient(Options{})
	if client.CheckRedirect == nil {
		t.Fatal("public-only client has no redirect policy")
	}
	for _, target := range []string{"ftp://example.com/file", "http://user:pass@example.com/"} {
		request, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := client.CheckRedirect(request, nil); err == nil {
			t.Fatalf("redirect to %q was accepted", target)
		}
	}
}

func TestIsPublicIP(t *testing.T) {
	tests := []struct {
		address string
		public  bool
	}{
		{address: "8.8.8.8", public: true},
		{address: "2606:4700:4700::1111", public: true},
		{address: "64:ff9b::8.8.8.8", public: true},
		{address: "127.0.0.1", public: false},
		{address: "0.1.2.3", public: false},
		{address: "10.0.0.1", public: false},
		{address: "169.254.169.254", public: false},
		{address: "100.64.0.1", public: false},
		{address: "192.0.2.1", public: false},
		{address: "198.18.0.1", public: false},
		{address: "240.0.0.1", public: false},
		{address: "::1", public: false},
		{address: "100::1", public: false},
		{address: "fc00::1", public: false},
		{address: "fe80::1", public: false},
		{address: "2001:1::1", public: false},
		{address: "2001:db8::1", public: false},
		{address: "3fff::1", public: false},
		{address: "64:ff9b::127.0.0.1", public: false},
		{address: "::ffff:127.0.0.1", public: false},
	}
	for _, test := range tests {
		t.Run(test.address, func(t *testing.T) {
			if got := IsPublicIP(net.ParseIP(test.address)); got != test.public {
				t.Fatalf("IsPublicIP(%s) = %v, want %v", test.address, got, test.public)
			}
		})
	}
	if IsPublicIP(nil) {
		t.Fatal("nil IP was treated as public")
	}
}
