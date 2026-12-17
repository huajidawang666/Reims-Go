package guesttools

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

// The touch relay streams a Windows precision touchpad's raw contact frames
// to a guest consumer, which hands them to a multitouch driver (VoodooInput
// through our client kext) so macOS sees a trackpad and runs its own
// gestures. It is off until the host enables it for a VM; the generation in
// /v1/config tells the consumer which stream to open.
const (
	touchStreamPath = "/v1/touch-stream"
	touchReadyPath  = "/v1/touch-ready"
	touchQueueSize  = 128
	touchKeepAlive  = 10 * time.Second
	// TouchScale is the range of a contact coordinate on the wire.
	TouchScale = 65535
	// The PTP spec allows up to 10 contacts.
	maxTouchContacts = 10
)

// TouchSurface is the first line of every stream: the touchpad's size and
// how many contacts it reports.
type TouchSurface struct {
	WidthMM     float64 `json:"width_mm"`
	HeightMM    float64 `json:"height_mm"`
	MaxContacts int     `json:"max_contacts"`
}

// TouchContact is one finger: X and Y in 0..TouchScale, origin top left.
type TouchContact struct {
	ID  uint32 `json:"id"`
	X   uint16 `json:"x"`
	Y   uint16 `json:"y"`
	Tip bool   `json:"tip"`
}

// touchFrame is one NDJSON line: milliseconds since the host reader opened,
// and every contact of the scan. An empty list means every finger lifted.
type touchFrame struct {
	T        int64          `json:"t"`
	Contacts []TouchContact `json:"contacts"`
}

type touchRelay struct {
	gen      uint64
	token    string
	surface  TouchSurface
	stream   chan touchFrame
	streamID uint64
	done     chan struct{}
}

func (r *touchRelay) detach() {
	if r.done != nil {
		close(r.done)
	}
	r.stream, r.done = nil, nil
}

// SetTouchRelay asks the guest to open (or close) its touch stream for the
// given surface. It returns false when the VM is not registered.
func (s *Server) SetTouchRelay(vmKey string, enabled bool, surface TouchSurface) bool {
	key := normalizeVMRegistryKey(vmKey)
	s.mu.Lock()
	defer s.mu.Unlock()
	vm := s.vms[key]
	if vm == nil {
		return false
	}
	cur := s.touchRelays[key]
	if enabled && cur != nil && cur.token == vm.token && cur.surface == surface {
		return true
	}
	s.dropTouchRelayLocked(key)
	if enabled {
		if s.touchRelays == nil {
			s.touchRelays = make(map[string]*touchRelay)
		}
		s.nextTouchGen++
		s.touchRelays[key] = &touchRelay{gen: s.nextTouchGen, token: vm.token, surface: surface}
	}
	return true
}

func (s *Server) dropTouchRelayLocked(key string) {
	if cur := s.touchRelays[key]; cur != nil {
		cur.detach()
		delete(s.touchRelays, key)
	}
}

func (s *Server) touchRelayGeneration(key, token string) uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if cur := s.touchRelays[key]; cur != nil && cur.token == token {
		return cur.gen
	}
	return 0
}

// TouchRelayAttached reports whether a guest consumer holds the stream.
func (s *Server) TouchRelayAttached(vmKey string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cur := s.touchRelays[normalizeVMRegistryKey(vmKey)]
	return cur != nil && cur.stream != nil
}

// RelayTouch forwards one frame. It returns false when no consumer is
// attached or its queue is full, so the caller keeps Windows' own handling.
func (s *Server) RelayTouch(vmKey string, at time.Duration, contacts []TouchContact) bool {
	if len(contacts) > maxTouchContacts {
		contacts = contacts[:maxTouchContacts]
	}
	frame := touchFrame{T: at.Milliseconds(), Contacts: append([]TouchContact{}, contacts...)}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.touchRelays[normalizeVMRegistryKey(vmKey)]
	if cur == nil || cur.stream == nil {
		return false
	}
	select {
	case cur.stream <- frame:
		return true
	default:
		return false
	}
}

// The root helper cannot replace the login agent's status or keep a
// logged-out session alive. Its short lease bridges the VM poll until the
// stream opens. A live stream then replaces readiness polling.
func (s *Server) touchReadyLocked(vm *registeredVM) bool {
	cur := s.touchRelays[vm.key]
	return time.Since(vm.touchReadyAt) < 20*time.Second || cur != nil && cur.token == vm.token && cur.stream != nil
}

func (s *Server) handleTouchReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	vm := s.lookupToken(bearerToken(r), false)
	if vm == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	cur := s.vms[vm.key]
	if cur == nil || cur.token != vm.token {
		s.mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	cur.touchReadyAt = time.Now()
	var gen uint64
	if relay := s.touchRelays[vm.key]; relay != nil && relay.token == vm.token && time.Since(cur.lastStatus) <= 30*time.Second {
		gen = relay.gen
	}
	s.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(strconv.FormatUint(gen, 10)))
}

// handleTouchStream holds one NDJSON stream per VM; a newer one replaces an
// older one.
func (s *Server) handleTouchStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	vm := s.authenticate(r)
	if vm == nil {
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
		return
	}
	gen, err := strconv.ParseUint(r.URL.Query().Get("generation"), 10, 64)
	if err != nil || gen == 0 {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	cur := s.touchRelays[vm.key]
	if cur == nil || cur.token != vm.token || cur.gen != gen {
		s.mu.Unlock()
		http.Error(w, "touch relay expired", http.StatusConflict)
		return
	}
	cur.detach()
	cur.streamID++
	id := cur.streamID
	stream := make(chan touchFrame, touchQueueSize)
	done := make(chan struct{})
	cur.stream, cur.done = stream, done
	surface := cur.surface
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if live := s.touchRelays[vm.key]; live == cur && cur.streamID == id {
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
	if !write(surface) {
		return
	}
	keepAlive := time.NewTicker(touchKeepAlive)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-done:
			return
		case f := <-stream:
			if !write(f) {
				return
			}
		case <-keepAlive.C:
			if !write(struct{}{}) {
				return
			}
		}
	}
}
