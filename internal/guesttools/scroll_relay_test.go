package guesttools

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestScrollRelay(t *testing.T) {
	srv := NewTransportServer(&memClipboard{})
	srv.RegisterVM(VMConfig{VMName: "mac-one", Token: "token-one"})
	srv.RegisterVM(VMConfig{VMName: "mac-two", Token: "token-two"})
	port, err := srv.Start(-1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close(context.Background()) })
	base := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	client := &http.Client{Timeout: 5 * time.Second}
	do := func(method, path, token, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
	generation := func(token string) uint64 {
		t.Helper()
		var cfg struct {
			Generation uint64 `json:"scroll_relay_generation"`
		}
		resp := do(http.MethodGet, "/v1/config", token, "")
		if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
			t.Fatal(err)
		}
		return cfg.Generation
	}
	status := func(token string, gen uint64, trusted bool) int {
		t.Helper()
		path := fmt.Sprintf("%s?generation=%d", scrollStatusPath, gen)
		return do(http.MethodPost, path, token, fmt.Sprintf(`{"trusted":%t}`, trusted)).StatusCode
	}

	if generation("token-one") != 0 || srv.RelayScroll("mac-one", 0, 10) {
		t.Fatal("relay active before opt-in")
	}
	if !srv.SetScrollRelay("mac-one", true) || srv.SetScrollRelay("missing", true) {
		t.Fatal("unexpected opt-in result")
	}
	gen := generation("token-one")
	if gen == 0 || generation("token-two") != 0 {
		t.Fatal("relay opt-in did not stay within the VM")
	}
	if code := status("token-one", gen+1, true); code != http.StatusConflict {
		t.Fatalf("stale generation status = %d", code)
	}
	if code := status("token-two", gen, true); code != http.StatusConflict {
		t.Fatalf("foreign VM status = %d", code)
	}

	resp := do(http.MethodGet, fmt.Sprintf("%s?generation=%d", scrollStreamPath, gen), "token-one", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}
	lines := bufio.NewScanner(resp.Body)
	next := func() scrollEvent {
		t.Helper()
		for lines.Scan() {
			var ev scrollEvent
			if err := json.Unmarshal(lines.Bytes(), &ev); err != nil {
				t.Fatal(err)
			}
			if ev.Phase != 0 {
				return ev
			}
		}
		t.Fatal("stream ended", lines.Err())
		return scrollEvent{}
	}
	lines.Scan() // initial keep-alive
	waitAttached := func() {
		t.Helper()
		for range 100 {
			if attached, _ := srv.ScrollRelayStatus("mac-one"); attached {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("stream never attached")
	}
	waitAttached()

	// Untrusted guests must not receive events; callers fall back to QMP.
	if srv.RelayScroll("mac-one", 0, 10) {
		t.Fatal("relay accepted events before trust was reported")
	}
	if code := status("token-one", gen, true); code != http.StatusNoContent {
		t.Fatalf("status = %d", code)
	}
	if _, trusted := srv.ScrollRelayStatus("mac-one"); !trusted {
		t.Fatal("trust not recorded")
	}
	if !srv.RelayScroll("mac-one", 3, -12) || !srv.RelayScroll("mac-one", 0, 99999) {
		t.Fatal("trusted relay refused events")
	}
	if ev := next(); ev != (scrollEvent{DX: 3, DY: -12, Phase: scrollPhaseBegan}) {
		t.Fatalf("first event = %+v", ev)
	}
	if ev := next(); ev != (scrollEvent{DY: maxScrollPoints, Phase: scrollPhaseChanged}) {
		t.Fatalf("second event = %+v", ev)
	}
	if ev := next(); ev.Phase != scrollPhaseEnded || ev.DX != 0 || ev.DY != 0 {
		t.Fatalf("idle did not end the gesture: %+v", ev)
	}
	if !srv.RelayScroll("mac-one", 1, 0) || next().Phase != scrollPhaseBegan {
		t.Fatal("a new gesture did not begin after idle")
	}

	// Opting out closes the stream and clears the generation.
	srv.SetScrollRelay("mac-one", false)
	for lines.Scan() {
	}
	if generation("token-one") != 0 || srv.RelayScroll("mac-one", 0, 1) {
		t.Fatal("relay still active after opt-out")
	}
	if code := do(http.MethodGet, fmt.Sprintf("%s?generation=%d", scrollStreamPath, gen), "token-one", "").StatusCode; code != http.StatusConflict {
		t.Fatalf("expired stream status = %d", code)
	}

	// Unregistering the VM drops its relay.
	srv.SetScrollRelay("mac-two", true)
	srv.UnregisterVM("mac-two")
	if attached, _ := srv.ScrollRelayStatus("mac-two"); attached || srv.SetScrollRelay("mac-two", true) {
		t.Fatal("relay survived unregister")
	}
}
