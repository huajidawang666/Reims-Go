package guesttools

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// The scroll relay carries precise (touchpad) scrolling from host windows into
// the macOS guest. QMP only offers whole wheel detents, so a Windows precision
// touchpad's small deltas either vanish or arrive as coarse jumps. Guest Tools
// instead streams pixel deltas to scroll-relay.js, which posts continuous
// CGEvent scroll-wheel events carrying macOS scroll phases.
//
// Posting CGEvents requires the guest to grant Accessibility to the relay;
// the guest reports trust and callers fall back to QMP until it is granted.
const (
	scrollStreamPath = "/v1/scroll-stream"
	scrollStatusPath = "/v1/scroll-status"

	// A gap longer than this ends the current gesture (kCGScrollPhaseEnded).
	scrollGestureIdle = 120 * time.Millisecond
	scrollQueueSize   = 64
	scrollKeepAlive   = 10 * time.Second
	// The relay re-reports trust every 30 s; a stale report is not trusted.
	scrollStatusMaxAge = 75 * time.Second
	maxScrollStatus    = 256
	// One event never moves more than this many points per axis.
	maxScrollPoints = 4096
)

// macOS kCGScrollPhase values, passed through unchanged to the guest.
const (
	scrollPhaseBegan   = 1
	scrollPhaseChanged = 2
	scrollPhaseEnded   = 4
)

// scrollEvent is one NDJSON line on the stream. DX/DY are points, positive
// meaning scroll left/up, matching kCGScrollWheelEventPointDeltaAxis2/1.
type scrollEvent struct {
	DX    int `json:"dx"`
	DY    int `json:"dy"`
	Phase int `json:"phase"`
}

type scrollRelay struct {
	gen      uint64
	token    string
	trusted  bool
	statusAt time.Time

	stream   chan scrollEvent
	streamID uint64
	done     chan struct{}

	last     time.Time
	endTimer *time.Timer
}

func (r *scrollRelay) detach() {
	if r.done != nil {
		close(r.done)
	}
	r.stream, r.done = nil, nil
	if r.endTimer != nil {
		r.endTimer.Stop()
		r.endTimer = nil
	}
	r.last = time.Time{}
}

// SetScrollRelay asks the guest to start (or stop) its scroll relay. It
// returns false when the VM is not registered.
func (s *Server) SetScrollRelay(vmKey string, enabled bool) bool {
	key := normalizeVMRegistryKey(vmKey)
	s.mu.Lock()
	defer s.mu.Unlock()
	vm := s.vms[key]
	if vm == nil {
		return false
	}
	cur := s.scrollRelays[key]
	if enabled && cur != nil && cur.token == vm.token {
		return true
	}
	if cur != nil {
		cur.detach()
		delete(s.scrollRelays, key)
	}
	if enabled {
		if s.scrollRelays == nil {
			s.scrollRelays = make(map[string]*scrollRelay)
		}
		s.nextScrollGen++
		s.scrollRelays[key] = &scrollRelay{gen: s.nextScrollGen, token: vm.token}
	}
	return true
}

func (s *Server) dropScrollRelayLocked(key string) {
	if cur := s.scrollRelays[key]; cur != nil {
		cur.detach()
		delete(s.scrollRelays, key)
	}
}

func (s *Server) scrollRelayGeneration(key, token string) uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if cur := s.scrollRelays[key]; cur != nil && cur.token == token {
		return cur.gen
	}
	return 0
}

// ScrollRelayStatus reports whether a guest relay is attached and whether it
// is allowed to post events.
func (s *Server) ScrollRelayStatus(vmKey string) (attached, trusted bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cur := s.scrollRelays[normalizeVMRegistryKey(vmKey)]
	if cur == nil || cur.stream == nil {
		return false, false
	}
	return true, cur.trusted && time.Since(cur.statusAt) <= scrollStatusMaxAge
}

// RelayScroll forwards one precise scroll step in points (positive = up/left,
// the macOS convention). It returns false when the relay cannot take the
// event, so the caller can fall back to QMP for it.
func (s *Server) RelayScroll(vmKey string, dx, dy int) bool {
	if dx == 0 && dy == 0 {
		return true
	}
	dx = clampScroll(dx)
	dy = clampScroll(dy)
	key := normalizeVMRegistryKey(vmKey)
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.scrollRelays[key]
	if cur == nil || cur.stream == nil || !cur.trusted || time.Since(cur.statusAt) > scrollStatusMaxAge {
		return false
	}
	now := time.Now()
	phase := scrollPhaseChanged
	if cur.last.IsZero() || now.Sub(cur.last) > scrollGestureIdle {
		phase = scrollPhaseBegan
	}
	select {
	case cur.stream <- scrollEvent{DX: dx, DY: dy, Phase: phase}:
	default:
		return false
	}
	cur.last = now
	if cur.endTimer != nil {
		cur.endTimer.Stop()
	}
	id := cur.streamID
	cur.endTimer = time.AfterFunc(scrollGestureIdle, func() { s.endScrollGesture(key, id) })
	return true
}

func clampScroll(v int) int {
	return max(-maxScrollPoints, min(maxScrollPoints, v))
}

func (s *Server) endScrollGesture(key string, streamID uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.scrollRelays[key]
	if cur == nil || cur.stream == nil || cur.streamID != streamID || cur.last.IsZero() ||
		time.Since(cur.last) < scrollGestureIdle {
		return
	}
	select {
	case cur.stream <- scrollEvent{Phase: scrollPhaseEnded}:
	default:
	}
	cur.last = time.Time{}
	cur.endTimer = nil
}

func (s *Server) scrollRelayFor(r *http.Request) (*registeredVM, uint64, int) {
	vm := s.authenticate(r)
	if vm == nil {
		return nil, 0, http.StatusUnauthorized
	}
	gen, err := strconv.ParseUint(r.URL.Query().Get("generation"), 10, 64)
	if err != nil || gen == 0 {
		return nil, 0, http.StatusBadRequest
	}
	return vm, gen, 0
}

// handleScrollStream holds one NDJSON stream per VM. A newer stream replaces
// an older one, so a restarted relay never competes with its predecessor.
func (s *Server) handleScrollStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	vm, gen, code := s.scrollRelayFor(r)
	if code != 0 {
		http.Error(w, http.StatusText(code), code)
		return
	}
	s.mu.Lock()
	cur := s.scrollRelays[vm.key]
	if cur == nil || cur.token != vm.token || cur.gen != gen {
		s.mu.Unlock()
		http.Error(w, "scroll relay expired", http.StatusConflict)
		return
	}
	cur.detach()
	cur.streamID++
	id := cur.streamID
	stream := make(chan scrollEvent, scrollQueueSize)
	done := make(chan struct{})
	cur.stream, cur.done = stream, done
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if live := s.scrollRelays[vm.key]; live == cur && cur.streamID == id {
			cur.detach()
		}
		s.mu.Unlock()
	}()

	controller := http.NewResponseController(w)
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	write := func(v any) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return enc.Encode(v) == nil && controller.Flush() == nil
	}
	if !write(struct{}{}) {
		return
	}
	keepAlive := time.NewTicker(scrollKeepAlive)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-done:
			return
		case ev := <-stream:
			if !write(ev) {
				return
			}
		case <-keepAlive.C:
			if !write(struct{}{}) {
				return
			}
		}
	}
}

func (s *Server) handleScrollStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	vm, gen, code := s.scrollRelayFor(r)
	if code != 0 {
		http.Error(w, http.StatusText(code), code)
		return
	}
	var req struct {
		Trusted bool `json:"trusted"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxScrollStatus))
	dec.DisallowUnknownFields()
	err := dec.Decode(&req)
	if err == nil {
		if err = dec.Decode(&struct{}{}); err == io.EOF {
			err = nil
		} else if err == nil {
			err = errors.New("multiple JSON values")
		}
	}
	if err != nil {
		http.Error(w, "invalid scroll status", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	cur := s.scrollRelays[vm.key]
	current := cur != nil && cur.token == vm.token && cur.gen == gen
	if current {
		cur.trusted, cur.statusAt = req.Trusted, time.Now()
	}
	s.mu.Unlock()
	if !current {
		http.Error(w, "scroll relay expired", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
