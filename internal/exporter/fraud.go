package exporter

import (
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/aibudaevv/sip-exporter/internal/service"
)

const registerScanMaxEntriesPerIP = 10000

const fasMediaPacketsThreshold = 2

// fasSRTPGrace extends the FAS threshold for calls whose answer SDP carries a
// DTLS-SRTP fingerprint (a=fingerprint): ICE/DTLS setup delays first media by
// up to ~15 s after the 200 OK, which would otherwise false-positive.
const fasSRTPGrace = 15 * time.Second

// fasByeFloor is the minimum answer→BYE duration for a BYE-path FAS report.
// Below this the caller likely abandoned before the callee could send media
// (not fraud); above it with zero answer-side RTP, the dead air is suspect.
const fasByeFloor = 3 * time.Second

type registerScanTracker struct {
	mu        sync.Mutex
	threshold int
	window    time.Duration
	entries   map[string]map[string]time.Time
}

func newRegisterScanTracker(threshold int, window time.Duration) *registerScanTracker {
	if threshold <= 0 || window <= 0 {
		return nil
	}
	return &registerScanTracker{
		threshold: threshold,
		window:    window,
		entries:   make(map[string]map[string]time.Time),
	}
}

func (t *registerScanTracker) record(
	srcIP, aor, carrier, sourceCountry, direction string,
	metricser service.Metricser,
) {
	if t == nil || srcIP == "" || aor == "" {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-t.window)

	if t.entries[srcIP] == nil {
		t.entries[srcIP] = make(map[string]time.Time)
	}

	for a, ts := range t.entries[srcIP] {
		if ts.Before(cutoff) {
			delete(t.entries[srcIP], a)
		}
	}

	if len(t.entries[srcIP]) < registerScanMaxEntriesPerIP {
		t.entries[srcIP][aor] = now
	}

	if len(t.entries[srcIP]) >= t.threshold {
		metricser.RegisterScan(carrier, sourceCountry, direction)
	}
}

func (t *registerScanTracker) cleanup() {
	if t == nil {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	cutoff := time.Now().Add(-t.window)
	for ip, aors := range t.entries {
		for a, ts := range aors {
			if ts.Before(cutoff) {
				delete(aors, a)
			}
		}
		if len(aors) == 0 {
			delete(t.entries, ip)
		}
	}
}

type inviteBurstTracker struct {
	mu        sync.Mutex
	threshold int
	window    time.Duration
	entries   map[string][]time.Time
}

func newInviteBurstTracker(threshold int, window time.Duration) *inviteBurstTracker {
	if threshold <= 0 || window <= 0 {
		return nil
	}
	return &inviteBurstTracker{
		threshold: threshold,
		window:    window,
		entries:   make(map[string][]time.Time),
	}
}

func (t *inviteBurstTracker) record(
	srcIP, carrier, sourceCountry, direction string,
	metricser service.Metricser,
) {
	if t == nil || srcIP == "" {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-t.window)

	entries := t.entries[srcIP]

	i := 0
	for i < len(entries) && entries[i].Before(cutoff) {
		i++
	}
	entries = append(entries[i:], now)

	if len(entries) > t.threshold+1 {
		entries = entries[len(entries)-t.threshold-1:]
	}

	t.entries[srcIP] = entries

	if len(entries) >= t.threshold {
		metricser.InviteBurst(carrier, sourceCountry, direction)
	}
}

func (t *inviteBurstTracker) cleanup() {
	if t == nil {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	cutoff := time.Now().Add(-t.window)
	for ip, entries := range t.entries {
		i := 0
		for i < len(entries) && entries[i].Before(cutoff) {
			i++
		}
		entries = entries[i:]
		if len(entries) == 0 {
			delete(t.entries, ip)
		} else {
			t.entries[ip] = entries
		}
	}
}

type fasEntry struct {
	createdAt     time.Time
	deadline      time.Time // createdAt + threshold (+ fasSRTPGrace when SRTP); sweep fires after this
	byeFloor      time.Time // earliest teardown time at which finalizeOnBye may report FAS (createdAt + fasByeFloor, independent of SRTP)
	answerOnly    bool
	carrier       string
	uaType        string
	sourceCountry string
	direction     string
}

// fasEndpoint identifies a media endpoint (IP:port) registered from SDP, used to
// gate FAS clearing by the originating SDP side (offer vs answer).
type fasEndpoint struct {
	fallbackIP string
	ip         uint32
	port       uint16
}

type fasGate struct {
	endpoints  []fasEndpoint
	answerOnly bool
}

func toOfferSet(eps []fasEndpoint) map[fasEndpoint]struct{} {
	set := make(map[fasEndpoint]struct{}, len(eps))
	for _, ep := range eps {
		set[ep] = struct{}{}
	}
	return set
}

type fasTracker struct {
	mu        sync.Mutex
	threshold time.Duration
	entries   map[string]fasEntry
	// offer stores offer destinations or, in answerOnly mode, answer sources.
	// An uncached offer leaves the set empty and either direction qualifies.
	offer map[string]map[fasEndpoint]struct{}
	now   func() time.Time
}

func newFasTracker(threshold time.Duration) *fasTracker {
	if threshold <= 0 {
		return nil
	}
	return &fasTracker{
		threshold: threshold,
		entries:   make(map[string]fasEntry),
		offer:     make(map[string]map[fasEndpoint]struct{}),
		now:       time.Now,
	}
}

// SetNow overrides the clock used for FAS timing (for testing).
func (t *fasTracker) SetNow(now func() time.Time) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.now = now
	t.mu.Unlock()
}

func (t *fasTracker) store(callID string, e fasEntry, gate fasGate, srtp bool) {
	if t == nil || callID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	e.createdAt = now
	deadline := now.Add(t.threshold)
	byeFloor := now.Add(fasByeFloor)
	if srtp {
		deadline = deadline.Add(fasSRTPGrace)
	}
	e.deadline = deadline
	e.byeFloor = byeFloor
	e.answerOnly = gate.answerOnly
	t.entries[callID] = e
	if len(gate.endpoints) > 0 {
		t.offer[callID] = toOfferSet(gate.endpoints)
	} else {
		delete(t.offer, callID)
	}
}

// updateOffer preserves the previous gate on an empty revision and applies
// SRTP grace relative to the original answer time.
func (t *fasTracker) updateOffer(callID string, gate fasGate, srtp bool) {
	if t == nil || callID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[callID]
	if !ok {
		return
	}
	if len(gate.endpoints) > 0 {
		e.answerOnly = gate.answerOnly
		t.offer[callID] = toOfferSet(gate.endpoints)
	}
	if srtp {
		graceDeadline := e.createdAt.Add(t.threshold + fasSRTPGrace)
		if e.deadline.Before(graceDeadline) {
			e.deadline = graceDeadline
		}
	}
	t.entries[callID] = e
}

func (t *fasTracker) clear(callID string) {
	if t == nil || callID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, callID)
	delete(t.offer, callID)
}

func (t *fasTracker) Size() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

// clearIfAnswerMedia requires forward RTP to the offer or, if the received
// offer has no usable endpoints, from the answer.
func (t *fasTracker) clearIfAnswerMedia(callID string, ep fasEndpoint, packetsTotal uint64, matchedBy string) {
	if t == nil || callID == "" || packetsTotal < fasMediaPacketsThreshold {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[callID]
	if !ok {
		return
	}
	offer, hasOffer := t.offer[callID]
	if !hasOffer || len(offer) == 0 {
		delete(t.entries, callID)
		delete(t.offer, callID)
		return
	}
	want := "dst"
	if e.answerOnly {
		want = "src"
	}
	if _, found := offer[ep]; found && matchedBy == want {
		delete(t.entries, callID)
		delete(t.offer, callID)
	}
}

// finalizeOnBye reports FAS at teardown when the entry is still pending (the
// answer side never sent media) and the call lasted beyond its byeFloor, then
// clears. A no-op when media already cleared the entry earlier (normal case).
// byeFloor is fasByeFloor for all calls; the SRTP grace extends only the sweep
// deadline, not the BYE path — a fake a=fingerprint must not let a fraudster
// evade detection by hanging up within the grace window.
func (t *fasTracker) finalizeOnBye(callID string, metricser service.Metricser) {
	if t == nil || callID == "" {
		return
	}
	t.mu.Lock()
	e, ok := t.entries[callID]
	now := t.now()
	if ok {
		delete(t.entries, callID)
		delete(t.offer, callID)
	}
	shouldReport := ok && now.After(e.byeFloor)
	t.mu.Unlock()
	if shouldReport {
		t.reportFAS(callID, e, "bye", now, metricser)
	}
}

// reportFAS increments the FAS counter and logs a structured warning. path is
// "sweep" (periodic threshold timeout) or "bye" (teardown with no media). now
// is captured under t.mu by the caller and passed here so this method runs
// entirely WITHOUT the lock (metricser/zap must not stall packet processing).
func (t *fasTracker) reportFAS(callID string, e fasEntry, path string, now time.Time, metricser service.Metricser) {
	metricser.FasCall(e.carrier, e.uaType, e.sourceCountry, e.direction)
	zap.L().Warn("FAS suspected: answered call with no answer-side RTP",
		zap.String("path", path),
		zap.String("call_id", callID),
		zap.String("carrier", e.carrier),
		zap.String("ua_type", e.uaType),
		zap.String("source_country", e.sourceCountry),
		zap.String("direction", e.direction),
		zap.Duration("duration", now.Sub(e.createdAt)),
	)
}

func (t *fasTracker) sweep(metricser service.Metricser) {
	if t == nil {
		return
	}
	t.mu.Lock()
	now := t.now()
	type firedEntry struct {
		callID string
		e      fasEntry
	}
	var fired []firedEntry
	for callID, e := range t.entries {
		if now.After(e.deadline) {
			fired = append(fired, firedEntry{callID: callID, e: e})
			delete(t.entries, callID)
			delete(t.offer, callID)
		}
	}
	t.mu.Unlock()
	for _, f := range fired {
		t.reportFAS(f.callID, f.e, "sweep", now, metricser)
	}
}
