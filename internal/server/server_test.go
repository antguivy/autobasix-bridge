package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/autobasix/autobasix-bridge/internal/config"
	"github.com/autobasix/autobasix-bridge/internal/devices"
	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/updater"
)

func TestIsAllowedOrigin(t *testing.T) {
	allowed := []string{
		"https://autobasix.com",
		"https://app.autobasix.com",
		"https://pos.autobasix.com",
		"https://tenant1.autobasix.com",
		"http://localhost:3000",
		"http://localhost:3001",
		"http://127.0.0.1:3000",
		"http://app.localhost:3000",
		"http://pos.local",
		"http://192.168.1.50:3000",
		"http://10.0.0.15:3000",
		"http://172.16.0.10:3000",
		"http://172.31.255.20:3000",
	}
	for _, origin := range allowed {
		if !isAllowedOrigin(origin) {
			t.Errorf("expected origin %q to be allowed", origin)
		}
	}

	rejected := []string{
		"",
		"null",
		"http://autobasix.com",
		"http://app.autobasix.com",
		"https://evilautobasix.com",
		"https://autobasix.com.evil.com",
		"http://192.168.1.1.evil.com",
		"http://172.32.0.1:3000",
		"http://8.8.8.8:3000",
		"https://192.168.1.50:3000",
	}
	for _, origin := range rejected {
		if isAllowedOrigin(origin) {
			t.Errorf("expected origin %q to be rejected", origin)
		}
	}
}

func TestStatusAndCapabilitiesEndpoints(t *testing.T) {
	handler := NewServer("8182").Handler()

	for _, path := range []string{"/status", "/capabilities"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d, expected 200", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("%s expected application/json Content-Type, got %q", path, ct)
		}

		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s invalid JSON response: %v", path, err)
		}
		if _, ok := body["version"]; !ok {
			t.Fatalf("%s missing version field", path)
		}
		if _, ok := body["capabilities"]; !ok {
			t.Fatalf("%s missing capabilities field", path)
		}
	}

	// Verify method guard
	req := httptest.NewRequest(http.MethodPost, "/status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /status returned %d, expected 405", rec.Code)
	}
}

func TestPrivateNetworkAccessPreflight(t *testing.T) {
	handler := NewServer("8182").Handler()

	req := httptest.NewRequest(http.MethodOptions, "/print", nil)
	req.Header.Set("Origin", "https://app.autobasix.com")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Private-Network", "true")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Header().Get("Access-Control-Allow-Private-Network") != "true" {
		t.Fatalf("expected Access-Control-Allow-Private-Network: true, got %q", rec.Header().Get("Access-Control-Allow-Private-Network"))
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://app.autobasix.com" {
		t.Fatalf("expected CORS Allow-Origin header, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// Disallowed origin must not receive PNA approval
	badReq := httptest.NewRequest(http.MethodOptions, "/print", nil)
	badReq.Header.Set("Origin", "https://evil.example.com")
	badReq.Header.Set("Access-Control-Request-Method", "POST")
	badReq.Header.Set("Access-Control-Request-Private-Network", "true")
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)

	if badRec.Header().Get("Access-Control-Allow-Private-Network") != "" {
		t.Fatalf("disallowed origin received PNA header")
	}
}

func TestPrintEndpointValidationAndSuccess(t *testing.T) {
	handler := NewServer("8182").Handler()

	// 1. Reject non-JSON Content-Type (anti-CSRF)
	req := httptest.NewRequest(http.MethodPost, "/print", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain, got %d", rec.Code)
	}

	// 2. Accept application/json with charset parameter and return 200 on network print
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start listener: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			_, _ = io.ReadAll(conn)
			conn.Close()
		}
	}()

	payload := map[string]any{
		"type":   "network",
		"target": ln.Addr().String(),
		"format": "raw",
		"data":   base64.StdEncoding.EncodeToString([]byte("HELLO")),
	}
	rawBody, _ := json.Marshal(payload)

	okReq := httptest.NewRequest(http.MethodPost, "/print", bytes.NewReader(rawBody))
	okReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	okRec := httptest.NewRecorder()
	handler.ServeHTTP(okRec, okReq)

	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid /print, got %d: %s", okRec.Code, okRec.Body.String())
	}
}

func TestPrintEndpointRejectsOversizedPayload(t *testing.T) {
	handler := NewServer("8182").Handler()

	var buf bytes.Buffer
	buf.WriteString(`{"type":"network","target":"127.0.0.1:9100","data":"`)
	buf.Write(bytes.Repeat([]byte("A"), maxPrintPayloadBytes+1024))
	buf.WriteString(`"}`)

	req := httptest.NewRequest(http.MethodPost, "/print", &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized payload, got %d", rec.Code)
	}
}

func TestShutdownEndpointLoopbackOnly(t *testing.T) {
	srv := NewServer("8182")
	called := make(chan struct{}, 1)
	srv.onShutdown = func() {
		called <- struct{}{}
	}
	handler := srv.Handler()

	// Remote IP must be forbidden
	remoteReq := httptest.NewRequest(http.MethodPost, "/shutdown", nil)
	remoteReq.RemoteAddr = "192.168.1.20:54321"
	remoteRec := httptest.NewRecorder()
	handler.ServeHTTP(remoteRec, remoteReq)
	if remoteRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for remote shutdown, got %d", remoteRec.Code)
	}

	// Loopback must reject cross-site browser form CSRF attempts on /shutdown
	csrfReq := httptest.NewRequest(http.MethodPost, "/shutdown", strings.NewReader("x=1"))
	csrfReq.RemoteAddr = "127.0.0.1:54321"
	csrfReq.Header.Set("Origin", "https://evil.example.com")
	csrfReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	csrfRec := httptest.NewRecorder()
	handler.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site browser /shutdown, got %d", csrfRec.Code)
	}

	// Loopback CLI (no Origin, no form Content-Type) must succeed
	localReq := httptest.NewRequest(http.MethodPost, "/shutdown", nil)
	localReq.RemoteAddr = "127.0.0.1:54321"
	localRec := httptest.NewRecorder()
	handler.ServeHTTP(localRec, localReq)
	if localRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for local shutdown, got %d", localRec.Code)
	}
	<-called
}

func TestPrintIdempotencyAndJobsEndpoint(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start listener: %v", err)
	}
	defer ln.Close()

	var connections atomic.Int32
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			connections.Add(1)
			_, _ = io.ReadAll(conn)
			conn.Close()
		}
	}()

	handler := NewServer("8182").Handler()
	payload, _ := json.Marshal(map[string]any{
		"job_id": "comanda:ticket-99",
		"type":   "network",
		"target": ln.Addr().String(),
		"format": "raw",
		"data":   base64.StdEncoding.EncodeToString([]byte("TICKET-99")),
	})

	// First request prints
	req1 := httptest.NewRequest(http.MethodPost, "/print", bytes.NewReader(payload))
	req1.Header.Set("Content-Type", "application/json")
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first print failed: %d %s", rec1.Code, rec1.Body.String())
	}

	// Second request with same job_id deduplicates without hitting TCP printer
	req2 := httptest.NewRequest(http.MethodPost, "/print", bytes.NewReader(payload))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("deduplicated print failed: %d", rec2.Code)
	}

	var resp2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp2)
	if resp2["deduplicated"] != true {
		t.Fatalf("expected deduplicated=true, got %+v", resp2)
	}
	if connections.Load() != 1 {
		t.Fatalf("expected exactly 1 TCP connection, got %d", connections.Load())
	}

	// Verify /jobs and /diagnostics
	jobsReq := httptest.NewRequest(http.MethodGet, "/jobs", nil)
	jobsRec := httptest.NewRecorder()
	handler.ServeHTTP(jobsRec, jobsReq)
	if jobsRec.Code != http.StatusOK {
		t.Fatalf("GET /jobs failed: %d", jobsRec.Code)
	}

	diagReq := httptest.NewRequest(http.MethodGet, "/diagnostics", nil)
	diagRec := httptest.NewRecorder()
	handler.ServeHTTP(diagRec, diagReq)
	if diagRec.Code != http.StatusOK {
		t.Fatalf("GET /diagnostics failed: %d", diagRec.Code)
	}
}

func TestLANTokenAuthentication(t *testing.T) {
	srv := NewServerWithOptions("8182", config.Config{
		ListenAddr:        "0.0.0.0",
		RequireTokenOnLAN: true,
		AuthToken:         "secret-lan-token",
	}, jobs.NewStore(""), nil, nil, nil)
	handler := srv.Handler()

	// /auth/token forbidden from remote LAN IP
	tokRemote := httptest.NewRequest(http.MethodGet, "/auth/token", nil)
	tokRemote.RemoteAddr = "192.168.1.50:5555"
	tokRemoteRec := httptest.NewRecorder()
	handler.ServeHTTP(tokRemoteRec, tokRemote)
	if tokRemoteRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for remote /auth/token, got %d", tokRemoteRec.Code)
	}

	// /auth/token allowed from loopback
	tokLocal := httptest.NewRequest(http.MethodGet, "/auth/token", nil)
	tokLocal.RemoteAddr = "127.0.0.1:5555"
	tokLocalRec := httptest.NewRecorder()
	handler.ServeHTTP(tokLocalRec, tokLocal)
	if tokLocalRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for local /auth/token, got %d", tokLocalRec.Code)
	}

	// POST /print from LAN without token -> 401
	unauthReq := httptest.NewRequest(http.MethodPost, "/print", strings.NewReader(`{}`))
	unauthReq.RemoteAddr = "192.168.1.50:5555"
	unauthReq.Header.Set("Content-Type", "application/json")
	unauthRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token on LAN, got %d", unauthRec.Code)
	}

	// POST /printers/probe from LAN with valid X-Autobasix-Token -> passes auth
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start listener: %v", err)
	}
	defer ln.Close()
	go func() {
		c, e := ln.Accept()
		if e == nil {
			c.Close()
		}
	}()

	probeBody, _ := json.Marshal(map[string]any{
		"type":   "network",
		"target": ln.Addr().String(),
	})
	authReq := httptest.NewRequest(http.MethodPost, "/printers/probe", bytes.NewReader(probeBody))
	authReq.RemoteAddr = "192.168.1.50:5555"
	authReq.Header.Set("Content-Type", "application/json")
	authReq.Header.Set("X-Autobasix-Token", "secret-lan-token")
	authRec := httptest.NewRecorder()
	handler.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid LAN token, got %d: %s", authRec.Code, authRec.Body.String())
	}

	// GET /v1/diagnostics from LAN without token -> 401, with token -> 200
	diagUnauth := httptest.NewRequest(http.MethodGet, "/v1/diagnostics", nil)
	diagUnauth.RemoteAddr = "192.168.1.50:5555"
	diagUnauthRec := httptest.NewRecorder()
	handler.ServeHTTP(diagUnauthRec, diagUnauth)
	if diagUnauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated LAN /v1/diagnostics, got %d", diagUnauthRec.Code)
	}

	diagAuth := httptest.NewRequest(http.MethodGet, "/v1/diagnostics", nil)
	diagAuth.RemoteAddr = "192.168.1.50:5555"
	diagAuth.Header.Set("X-Autobasix-Token", "secret-lan-token")
	diagAuthRec := httptest.NewRecorder()
	handler.ServeHTTP(diagAuthRec, diagAuth)
	if diagAuthRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated LAN /v1/diagnostics, got %d", diagAuthRec.Code)
	}
}

func TestVersionedV1RoutesAndCloudStatus(t *testing.T) {
	handler := NewServer("8182").Handler()

	for _, path := range []string{"/v1/status", "/v1/capabilities", "/v1/jobs", "/v1/diagnostics", "/v1/cloud/status"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d, expected 200", path, rec.Code)
		}
	}

	// Verify /v1/capabilities exposes api_versions
	capReq := httptest.NewRequest(http.MethodGet, "/v1/capabilities", nil)
	capRec := httptest.NewRecorder()
	handler.ServeHTTP(capRec, capReq)

	var body struct {
		Capabilities struct {
			APIVersions []string `json:"api_versions"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(capRec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(body.Capabilities.APIVersions) == 0 || body.Capabilities.APIVersions[0] != "v1" {
		t.Fatalf("expected api_versions ['v1'], got %v", body.Capabilities.APIVersions)
	}
}

func TestDevicesAndUpdateCheckEndpoints(t *testing.T) {
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(updater.GitHubRelease{
			TagName: "v2.9.0",
			HTMLURL: "https://github.com/antguivy/autobasix-bridge/releases/tag/v2.9.0",
		})
	}))
	defer feedSrv.Close()

	js := jobs.NewStore("")
	up := updater.New(js, updater.WithFeedURL(feedSrv.URL))
	srv := NewServerWithOptions("8182", config.Config{ListenAddr: "127.0.0.1"}, js, nil, devices.NewRegistry(), up)
	handler := srv.Handler()

	devReq := httptest.NewRequest(http.MethodGet, "/v1/devices", nil)
	devRec := httptest.NewRecorder()
	handler.ServeHTTP(devRec, devReq)
	if devRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/devices returned %d", devRec.Code)
	}

	updReq := httptest.NewRequest(http.MethodGet, "/v1/update/check", nil)
	updRec := httptest.NewRecorder()
	handler.ServeHTTP(updRec, updReq)
	if updRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/update/check returned %d: %s", updRec.Code, updRec.Body.String())
	}

	var updBody updater.CheckResult
	if err := json.Unmarshal(updRec.Body.Bytes(), &updBody); err != nil {
		t.Fatalf("invalid update check json: %v", err)
	}
	if !updBody.UpdateAvailable || updBody.LatestVersion != "2.9.0" {
		t.Fatalf("unexpected update check result: %+v", updBody)
	}
}


