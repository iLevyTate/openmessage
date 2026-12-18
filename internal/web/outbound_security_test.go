package web

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"
)

func TestPreviewRedirectPolicy(t *testing.T) {
	s := NewLinkPreviewService(zerolog.Nop())
	for _, raw := range []string{
		"http://localhost./", "https://user@example.org/", "http://127.0.0.1/",
		"http://100.64.0.1/", "http://[::ffff:10.1.2.3]/", "http://[64:ff9b::a00:1]/",
		"https://example.org:8080/", "http://[::1]/", "https://test.local./",
	} {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if s.client.CheckRedirect(req, nil) == nil {
			t.Errorf("allowed redirect to %s", raw)
		}
		if _, err := s.Fetch(context.Background(), raw); err == nil {
			t.Errorf("allowed preview of %s", raw)
		}
	}
	if isPrivatePreviewIP(net.ParseIP("93.184.216.34")) || isPrivatePreviewIP(net.ParseIP("2606:4700:4700::1111")) {
		t.Error("blocked public unicast addresses")
	}
}

func TestControlCookieSecureExceptLoopbackHTTP(t *testing.T) {
	a := &ControlAuth{token: "synthetic"}
	for raw, secure := range map[string]bool{
		"https://localhost/":  true,
		"http://127.0.0.1/":   false,
		"http://example.org/": true,
	} {
		w := httptest.NewRecorder()
		a.setControlCookie(w, httptest.NewRequest(http.MethodGet, raw, nil))
		got := w.Result().Cookies()
		if len(got) != 1 || got[0].Secure != secure || !got[0].HttpOnly || got[0].SameSite != http.SameSiteStrictMode {
			t.Errorf("incorrect cookie attributes for %s", raw)
		}
	}
}
