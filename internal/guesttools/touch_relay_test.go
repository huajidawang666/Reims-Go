package guesttools

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTouchReadyLease(t *testing.T) {
	s := NewTransportServer(&memClipboard{})
	cfg := VMConfig{VMName: "mac", Token: "token-one"}
	s.RegisterVM(cfg)
	post := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, touchReadyPath, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.handleTouchReady(w, req)
		return w
	}
	if post("bad").Code != 401 || post(cfg.Token).Body.String() != "0" || s.Status("mac", time.Minute).Connected {
		t.Fatal("readiness must not replace guest login")
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/status", strings.NewReader(`{"agent_version":25,"mount_mode":"webdav","sleep_active":true}`))
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	s.handleStatus(httptest.NewRecorder(), req)
	status := s.Status("mac", time.Minute)
	if !status.TouchConsumer || !status.SleepActive || status.AgentVersion != 25 || status.MountMode != "webdav" {
		t.Fatal(status)
	}
	s.SetTouchRelay("mac", true, TouchSurface{WidthMM: 116, HeightMM: 53, MaxContacts: 5})
	if post(cfg.Token).Body.String() != "1" {
		t.Fatal("missing generation")
	}
	for _, vm := range s.vms {
		vm.touchReadyAt = time.Now().Add(-time.Minute)
	}
	if s.Status("mac", time.Minute).TouchConsumer {
		t.Fatal("stale readiness")
	}
	post(cfg.Token)
	cfg.Token = "token-two"
	s.RegisterVM(cfg)
	if s.Status("mac", time.Minute).TouchConsumer || post("token-one").Code != 401 || post(cfg.Token).Body.String() != "0" {
		t.Fatal("rotated credentials retained stream")
	}
}

func TestTouchRelay(t *testing.T) {
	srv := NewTransportServer(&memClipboard{})
	srv.RegisterVM(VMConfig{VMName: "mac", Token: "token-one"})
	port, err := srv.Start(-1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close(context.Background()) })
	base := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	get := func(path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+path, nil)
		req.Header.Set("Authorization", "Bearer token-one")
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
	generation := func() uint64 {
		var cfg struct {
			Generation uint64 `json:"touch_relay_generation"`
		}
		if err := json.NewDecoder(get("/v1/config").Body).Decode(&cfg); err != nil {
			t.Fatal(err)
		}
		return cfg.Generation
	}

	contacts := []TouchContact{{ID: 3, X: 100, Y: TouchScale, Tip: true}}
	if generation() != 0 || srv.RelayTouch("mac", 0, contacts) {
		t.Fatal("relay active before opt-in")
	}
	surface := TouchSurface{WidthMM: 116.9, HeightMM: 53, MaxContacts: 5}
	if !srv.SetTouchRelay("mac", true, surface) || srv.SetTouchRelay("missing", true, surface) {
		t.Fatal("unexpected opt-in result")
	}
	gen := generation()
	if resp := get(fmt.Sprintf("%s?generation=%d", touchStreamPath, gen+1)); resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale generation = %d", resp.StatusCode)
	}
	resp := get(fmt.Sprintf("%s?generation=%d", touchStreamPath, gen))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}
	lines := bufio.NewScanner(resp.Body)
	if !lines.Scan() {
		t.Fatal("no surface line")
	}
	var got TouchSurface
	if err := json.Unmarshal(lines.Bytes(), &got); err != nil || got != surface {
		t.Fatal(got, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !srv.TouchRelayAttached("mac") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !srv.RelayTouch("mac", 1500*time.Millisecond, contacts) || !srv.RelayTouch("mac", 1510*time.Millisecond, nil) {
		t.Fatal("relay refused a frame")
	}
	for _, want := range []string{
		`{"t":1500,"contacts":[{"id":3,"x":100,"y":65535,"tip":true}]}`,
		`{"t":1510,"contacts":[]}`,
	} {
		if !lines.Scan() || lines.Text() != want {
			t.Fatalf("frame = %q, want %q", lines.Text(), want)
		}
	}
	// Turning it off closes the stream and the generation.
	srv.SetTouchRelay("mac", false, surface)
	if lines.Scan() {
		t.Fatalf("stream still open: %q", lines.Text())
	}
	if generation() != 0 || srv.RelayTouch("mac", 0, contacts) {
		t.Fatal("relay still active after opt-out")
	}
}
