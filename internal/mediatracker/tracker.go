// Package mediatracker correlates RTP streams with SIP dialogs, computing
// jitter, loss, and MOS (RFC 3550 / ITU-T G.107) from observed packets.
package mediatracker

import (
	"sync"
	"time"

	"github.com/aibudaevv/sip-exporter/internal/rtp"
)

const (
	defaultClockRate  = 8000
	pairEndpointCount = 2
)

const (
	matchedByDst = "dst"
	matchedBySrc = "src"
)

// RTPRole is set only for a negotiated unidirectional audio pair.
type RTPRole uint8

const (
	RoleUnknown RTPRole = iota
	RoleSender
	RoleReceiver
)

// MediaLeg identifies the direction of RTP relative to the original INVITE.
// The zero value means unknown. Dialog summaries combine the two bits.
type MediaLeg uint8

const (
	CallerToCallee MediaLeg = 1 << iota
	CalleeToCaller
)

func (leg MediaLeg) String() string {
	switch leg {
	case CallerToCallee:
		return "caller_to_callee"
	case CalleeToCaller:
		return "callee_to_caller"
	default:
		return "unknown"
	}
}

type rtpEvidence uint8

const (
	expectedRTP rtpEvidence = 1 << iota
	reverseRTP
	ambiguousRTP
)

type (
	// MediaLabels is the SIP-dialog context attached to a media endpoint via SDP.
	MediaLabels struct {
		Role          RTPRole
		ReceiveLeg    MediaLeg // direction when this endpoint is the destination
		Carrier       string
		UAType        string
		SourceCountry string
		Direction     string
		CallID        string
		SDPCodecs     map[uint8]string // payload type → codec name (from SDP a=rtpmap)
		ClockRates    map[uint8]uint32 // payload type → clock rate (Hz, from SDP)
	}

	// StreamStats is a point-in-time view of an RTP stream, used for metric export.
	StreamStats struct {
		SSRC             uint32
		Leg              MediaLeg
		Codec            string
		Carrier          string
		UAType           string
		SourceCountry    string
		Direction        string
		CallID           string
		PacketsTotal     uint64
		PacketsLost      uint64
		PacketsDuplicate uint64
		JitterMs         float64
		MOS              float64
		MOSF1            float64
		MOSF2            float64
		MOSAdaptive      float64
		RFactor          float64
		BurstLossDensity float64
		GapLossDensity   float64
		LastSeen         time.Time
	}

	// ObserveResult is the per-packet outcome of an RTP observation.
	ObserveResult struct {
		Leg                MediaLeg
		Counted            bool    // packet counted as received (not duplicate/reorder)
		Duplicate          bool    // packet is a duplicate (same sequence number)
		Reorder            bool    // packet is out-of-order (seq < maxSeq, not duplicate)
		Lost               uint64  // packets newly marked lost by this observation
		DelayVariationMs   float64 // raw per-packet PDV (|arrivalDelta − tsDelta|, ms) of the last forward packet; not updated on duplicate/reorder (only emitted when Counted)
		StreamPacketsTotal uint64  // stream's total forward-counted packets after this Observe
		MatchedIP          string  // IP of the correlated media endpoint the stream is keyed by (dst-first, then src)
		MatchedIPv4        [4]byte // binary IPv4 companion used by the packet hot path
		MatchedPort        uint16  // port of the correlated media endpoint (companion of MatchedIP)
		MatchedBy          string  // which candidate matched: "dst" (local receive endpoint) or "src" (sender, NAT fallback)
		Codec              string  // resolved codec name
		Carrier            string  // dialog carrier (for metric labels)
		UAType             string  // dialog UA type (for metric labels)
		SourceCountry      string  // dialog source country (for metric labels)
		Direction          string  // dialog direction (for metric labels)
		CallID             string  // dialog Call-ID (used to clear FAS pending once media is established)
		LearnedEndpoint    *MediaEndpoint
	}

	// RTPDialogResult is the per-dialog RTP summary returned at teardown.
	RTPDialogResult struct {
		ExpectedLegs  MediaLeg
		ObservedLegs  MediaLeg
		MediaExpected bool // at least 1 media endpoint was registered (SDP seen)
		RTPObserved   bool // at least 1 RTP stream was active
		OneWay        bool // unexpected one-way RTP in the current media revision
	}

	// MediaEndpoint identifies a registered RTP media endpoint (IP:port from SDP).
	MediaEndpoint struct {
		IP   string
		Port uint16
	}

	// RegisterResult describes explicit SDP endpoint registration.
	RegisterResult struct {
		Added          bool
		DisplacedAlias *AliasOwnership
	}

	// AliasOwnership identifies a learned endpoint displaced by explicit SDP.
	AliasOwnership struct {
		Endpoint MediaEndpoint
		CallID   string
	}

	rtcpMediaEntry struct {
		callID      string
		rtpEndpoint binaryEndpointKey
	}

	// streamKey identifies one RTP flow: a media endpoint plus an SSRC. SSRCs are
	// only unique within a flow, so keying by SSRC alone would collide when two
	// dialogs reuse an SSRC within the TTL window.
	streamKey struct {
		endpoint binaryEndpointKey
		ssrc     uint32
	}

	// A packet matching another dialog's stream can make the direction
	// ambiguous without establishing an RTP stream for this revision.
	revisionRTP struct {
		endpoints          map[binaryEndpointKey]struct{}
		evidence           rtpEvidence
		expected, observed MediaLeg
		ambiguousLegs      bool
		shared             int // endpoints currently owned by multiple dialogs
	}

	// Tracker keeps per-flow RTP statistics and correlates RTP flows to SIP
	// dialogs via the media-endpoint map (IP:port → labels) populated from SDP.
	Tracker struct {
		mu             sync.Mutex
		streams        map[streamKey]*streamEntry
		media          map[binaryEndpointKey]MediaLabels
		mediaOwners    map[binaryEndpointKey][]string
		callMedia      map[string]map[binaryEndpointKey]MediaLabels
		callMediaOrder map[string][]binaryEndpointKey
		sourceAliases  map[string]map[binaryEndpointKey]binaryEndpointKey
		mediaAliases   map[binaryEndpointKey]MediaLabels
		rtcpMedia      map[binaryEndpointKey]rtcpMediaEntry // RTCP endpoints for BPF cleanup and RTCP→RTP correlation
		rtcpOwners     map[binaryEndpointKey][]string
		callRTCP       map[string]map[binaryEndpointKey]rtcpMediaEntry
		callRTP        map[string]*revisionRTP // independent of stream TTL

		dialogRTPObserved map[string]bool

		ssrcIndex map[uint32][]streamKey // SSRC → stream keys (multi-valued: an SSRC may be reused across endpoints)
		ttl       time.Duration
		now       func() time.Time
	}

	// streamEntry bundles a stream state with its correlation labels.
	streamEntry struct {
		state        *StreamState
		labels       MediaLabels
		codec        string
		lastRTCP     time.Time // last RTCP arrival (TTL refresh only; does NOT affect jitter)
		rtcpPrevLoss int32     // last RTCP cumulative-lost seen for this SSRC (delta tracking)
		revision     *revisionRTP
		leg          MediaLeg
		rtcpLossSeen bool // whether an RTCP RR has established the loss baseline
	}

	// RTCPContext is the resolved context of an RTP stream needed to emit RTCP
	// metrics for a report block that names the stream's SSRC.
	RTCPContext struct {
		Labels    MediaLabels
		Codec     string
		ClockRate uint32
	}
)

// NewTracker creates a Tracker that expires idle streams after ttl.
func NewTracker(ttl time.Duration) *Tracker {
	return &Tracker{
		streams:        make(map[streamKey]*streamEntry),
		media:          make(map[binaryEndpointKey]MediaLabels),
		mediaOwners:    make(map[binaryEndpointKey][]string),
		callMedia:      make(map[string]map[binaryEndpointKey]MediaLabels),
		callMediaOrder: make(map[string][]binaryEndpointKey),
		sourceAliases:  make(map[string]map[binaryEndpointKey]binaryEndpointKey),
		mediaAliases:   make(map[binaryEndpointKey]MediaLabels),
		rtcpMedia:      make(map[binaryEndpointKey]rtcpMediaEntry),
		rtcpOwners:     make(map[binaryEndpointKey][]string),
		callRTCP:       make(map[string]map[binaryEndpointKey]rtcpMediaEntry),
		callRTP:        make(map[string]*revisionRTP),

		dialogRTPObserved: make(map[string]bool),

		ssrcIndex: make(map[uint32][]streamKey),
		ttl:       ttl,
		now:       time.Now,
	}
}

// SetNow overrides the clock used for expiry (for testing).
func (t *Tracker) SetNow(now func() time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.now = now
}

// SetTTL updates the idle-stream expiry threshold (RFC 3550 §6.3.5 timeout).
// Used to tune expiry from config (SIP_EXPORTER_RTP_STREAM_TTL) after construction.
func (t *Tracker) SetTTL(ttl time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ttl = ttl
}

// ExpectedLeg returns the direction expected at this receiver, or zero for a sender or unknown leg.
func (labels MediaLabels) ExpectedLeg() MediaLeg {
	if labels.Role == RoleSender {
		return 0
	}
	return labels.ReceiveLeg
}

// Register associates a media endpoint (IP:port) with SIP-dialog labels and
// reports whether the dialog newly owns the endpoint or displaced a learned alias.
func (t *Tracker) Register(ip string, port uint16, labels MediaLabels) RegisterResult {
	key := newBinaryEndpointKey(ip, port)
	t.mu.Lock()
	defer t.mu.Unlock()
	result := RegisterResult{}
	if aliasLabels, occupied := t.mediaAliases[key]; occupied {
		for peer, alias := range t.sourceAliases[aliasLabels.CallID] {
			if alias == key {
				delete(t.sourceAliases[aliasLabels.CallID], peer)
				break
			}
		}
		if len(t.sourceAliases[aliasLabels.CallID]) == 0 {
			delete(t.sourceAliases, aliasLabels.CallID)
		}
		delete(t.mediaAliases, key)
		for stream, entry := range t.streams {
			if stream.endpoint == key && entry.labels.CallID == aliasLabels.CallID {
				t.removeSSRCIndex(stream)
				delete(t.streams, stream)
			}
		}
		result.DisplacedAlias = &AliasOwnership{
			Endpoint: MediaEndpoint{IP: ip, Port: port},
			CallID:   aliasLabels.CallID,
		}
	}
	if t.callMedia[labels.CallID] == nil {
		t.callMedia[labels.CallID] = make(map[binaryEndpointKey]MediaLabels)
		t.callRTP[labels.CallID] = &revisionRTP{}
	}
	_, owned := t.callMedia[labels.CallID][key]
	t.callMedia[labels.CallID][key] = labels
	t.callRTP[labels.CallID].expected |= labels.ExpectedLeg()
	if !owned {
		owners := t.mediaOwners[key]
		if len(owners) == 1 {
			t.callRTP[owners[0]].shared++
		}
		if len(owners) > 0 {
			t.callRTP[labels.CallID].shared++
		}
		t.mediaOwners[key] = append(t.mediaOwners[key], labels.CallID)
		t.callMediaOrder[labels.CallID] = append(t.callMediaOrder[labels.CallID], key)
	}
	t.media[key] = labels
	result.Added = !owned
	return result
}

// RegisterRTCP records a separate RTCP endpoint (IP:port) for BPF-map cleanup
// and maps it to its RTP endpoint for SSRC-collision disambiguation.
func (t *Tracker) RegisterRTCP(
	ip string, port uint16,
	rtpIP string, rtpPort uint16,
	callID string,
) bool {
	key := newBinaryEndpointKey(ip, port)
	rtpEndpoint := newBinaryEndpointKey(rtpIP, rtpPort)
	t.mu.Lock()
	defer t.mu.Unlock()
	entry := rtcpMediaEntry{
		callID:      callID,
		rtpEndpoint: rtpEndpoint,
	}
	if t.callRTCP[callID] == nil {
		t.callRTCP[callID] = make(map[binaryEndpointKey]rtcpMediaEntry)
	}
	_, owned := t.callRTCP[callID][key]
	t.callRTCP[callID][key] = entry
	if !owned {
		t.rtcpOwners[key] = append(t.rtcpOwners[key], callID)
	}
	t.rtcpMedia[key] = entry
	return !owned
}

// Unregister removes all media endpoints and RTP streams belonging to a SIP
// dialog (called on BYE 200 OK or Session-Expires cleanup) and returns a
// summary of the RTP activity observed for that dialog, plus the list of
// deleted media endpoints (for BPF map cleanup).
func (t *Tracker) Unregister(callID string) (RTPDialogResult, []MediaEndpoint) {
	t.mu.Lock()
	defer t.mu.Unlock()

	mediaCount := len(t.callMedia[callID])
	oneWay := t.oneWay(callID, mediaCount)
	rtpObserved := t.dialogRTPObserved[callID]
	var expected, observed MediaLeg
	if rev := t.callRTP[callID]; rev != nil && rev.shared == 0 && !rev.ambiguousLegs {
		expected = rev.expected
		observed = rev.observed & expected
	}
	deleted := t.removeCallMedia(callID)
	delete(t.dialogRTPObserved, callID)

	return RTPDialogResult{
		ExpectedLegs: expected, ObservedLegs: observed,
		MediaExpected: mediaCount > 0,
		RTPObserved:   rtpObserved,
		OneWay:        oneWay,
	}, deleted
}

// oneWay falls back to endpoint counts when the media legs cannot be identified.
// The caller holds t.mu and has not removed the current revision yet.
func (t *Tracker) oneWay(callID string, mediaCount int) bool {
	seen := t.callRTP[callID]
	if seen == nil {
		return false
	}
	legacy := mediaCount >= pairEndpointCount && len(seen.endpoints) == 1
	if mediaCount != pairEndpointCount || seen.shared != 0 {
		return legacy
	}
	if seen.evidence == 0 || seen.evidence&ambiguousRTP != 0 {
		return legacy
	}
	return seen.evidence == reverseRTP
}

// A stream key may match both as source and destination, or change owners.
// Never attribute its mixed quality samples to one side of the call.
func (entry *streamEntry) recordLeg(matchedBy string, existing bool) {
	rev := entry.revision
	leg := entry.labels.ReceiveLeg
	if leg == 0 {
		return
	}
	if matchedBy == matchedBySrc {
		leg ^= CallerToCallee | CalleeToCaller
	}
	if rev.shared != 0 || (existing && entry.leg != leg) {
		rev.ambiguousLegs = true
		entry.leg = 0
		return
	}
	if !existing {
		entry.leg = leg
		rev.observed |= leg
	}
}

// A destination match identifies the receiver, a source fallback the sender.
// One SSRC can have both matches. Keep the dialog evidence beyond stream TTL.
func (entry *streamEntry) recordDirection(matchedBy string) {
	rev := entry.revision
	switch {
	case rev.shared != 0:
		rev.evidence |= ambiguousRTP
	case (entry.labels.Role == RoleSender) == (matchedBy == matchedBySrc):
		rev.evidence |= expectedRTP
	default:
		rev.evidence |= reverseRTP
	}
}

func (t *Tracker) markSharedOwners(ep, src binaryEndpointKey, matchedBy string) {
	owners := t.mediaOwners[ep]
	if len(owners) <= 1 {
		return
	}
	// Keep the ambiguity even after the other owners leave.
	for _, owner := range owners {
		t.callRTP[owner].ambiguousLegs = true
	}
	if matchedBy == matchedByDst {
		t.markSharedSource(src, ep)
	}
}

// A changed SSRC or expired stream can hide the original owner. A unique
// source identifies it without changing destination-first stream correlation.
func (t *Tracker) markSharedSource(src, dst binaryEndpointKey) {
	owners := t.mediaOwners[src]
	var callID string
	switch len(owners) {
	case 0:
		alias, ok := t.mediaAliases[src]
		if !ok {
			return
		}
		callID = alias.CallID
	case 1:
		callID = owners[0]
	default:
		return
	}
	labels := t.callMedia[callID][dst]
	if labels.Role != RoleUnknown {
		t.callRTP[callID].evidence |= ambiguousRTP
	}
}

// Replace removes the current media revision of an active dialog and returns
// its endpoints for BPF map cleanup before a re-INVITE revision is registered.
func (t *Tracker) Replace(callID string) []MediaEndpoint {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.removeCallMedia(callID)
}

// OwnedEndpoints returns the current media revision's BPF endpoint owners.
func (t *Tracker) OwnedEndpoints(callID string) []MediaEndpoint {
	t.mu.Lock()
	defer t.mu.Unlock()

	var owned []MediaEndpoint
	for k := range t.callMedia[callID] {
		owned = append(owned, MediaEndpoint{IP: k.ipString(), Port: k.port})
	}
	for _, alias := range t.sourceAliases[callID] {
		owned = append(owned, MediaEndpoint{IP: alias.ipString(), Port: alias.port})
	}
	for k := range t.callRTCP[callID] {
		owned = append(owned, MediaEndpoint{IP: k.ipString(), Port: k.port})
	}
	return owned
}

func (t *Tracker) removeCallMedia(callID string) []MediaEndpoint {
	var deleted []MediaEndpoint
	for k := range t.callMedia[callID] {
		deleted = append(deleted, MediaEndpoint{IP: k.ipString(), Port: k.port})
		t.mediaOwners[k] = removeOwner(t.mediaOwners[k], callID)
		if len(t.mediaOwners[k]) == 0 {
			delete(t.mediaOwners, k)
			delete(t.media, k)
			continue
		}
		owner := t.mediaOwners[k][len(t.mediaOwners[k])-1]
		t.media[k] = t.callMedia[owner][k]
		if len(t.mediaOwners[k]) == 1 {
			t.callRTP[owner].shared--
		}
	}
	delete(t.callMedia, callID)
	delete(t.callMediaOrder, callID)
	for _, alias := range t.sourceAliases[callID] {
		deleted = append(deleted, MediaEndpoint{IP: alias.ipString(), Port: alias.port})
		delete(t.mediaAliases, alias)
	}
	delete(t.sourceAliases, callID)

	for k := range t.callRTCP[callID] {
		deleted = append(deleted, MediaEndpoint{IP: k.ipString(), Port: k.port})
		t.rtcpOwners[k] = removeOwner(t.rtcpOwners[k], callID)
		if len(t.rtcpOwners[k]) == 0 {
			delete(t.rtcpOwners, k)
			delete(t.rtcpMedia, k)
			continue
		}
		owner := t.rtcpOwners[k][len(t.rtcpOwners[k])-1]
		t.rtcpMedia[k] = t.callRTCP[owner][k]
	}
	delete(t.callRTCP, callID)

	delete(t.callRTP, callID)

	for k, e := range t.streams {
		if e.labels.CallID == callID {
			t.removeSSRCIndex(k)
			delete(t.streams, k)
		}
	}

	return deleted
}

func removeOwner(owners []string, callID string) []string {
	for i, owner := range owners {
		if owner == callID {
			return append(owners[:i], owners[i+1:]...)
		}
	}
	return owners
}

// LearnSourceAlias returns a source-port alias for the peer endpoint of a
// correlated RTP packet. Learning is limited to two-endpoint dialogs, keeps
// the advertised peer IP unchanged, and records at most one alias per peer
// endpoint until the dialog media revision is replaced.
func (t *Tracker) LearnSourceAlias(
	callID, matchedIP string, matchedPort uint16, sourceIP string, sourcePort uint16,
) (MediaEndpoint, bool) {
	matched := newBinaryEndpointKey(matchedIP, matchedPort)
	source := newBinaryEndpointKey(sourceIP, sourcePort)
	t.mu.Lock()
	defer t.mu.Unlock()
	alias := t.learnSourceAlias(callID, matched, source)
	if alias == nil {
		return MediaEndpoint{}, false
	}
	return *alias, true
}

func (t *Tracker) learnSourceAlias(
	callID string, matched, source binaryEndpointKey,
) *MediaEndpoint {
	endpoints := t.callMediaOrder[callID]
	if len(endpoints) != pairEndpointCount || !t.canLearnSourceAlias(callID, matched) {
		return nil
	}

	peer := endpoints[0]
	if peer == matched {
		peer = endpoints[1]
	} else if endpoints[1] != matched {
		return nil
	}
	if !peer.sameIP(source) || peer.port == source.port {
		return nil
	}
	if _, exists := t.media[source]; exists {
		return nil
	}
	if _, exists := t.mediaAliases[source]; exists {
		return nil
	}
	if t.sourceAliases[callID] == nil {
		t.sourceAliases[callID] = make(map[binaryEndpointKey]binaryEndpointKey)
	}
	if _, exists := t.sourceAliases[callID][peer]; exists {
		return nil
	}
	t.sourceAliases[callID][peer] = source
	t.mediaAliases[source] = t.callMedia[callID][peer]
	return &MediaEndpoint{IP: source.ipString(), Port: source.port}
}

func (t *Tracker) canLearnSourceAlias(callID string, matched binaryEndpointKey) bool {
	owners := t.mediaOwners[matched]
	return len(owners) == 1 && owners[0] == callID
}

// Lookup resolves a media endpoint to its labels.
func (t *Tracker) Lookup(ip string, port uint16) (MediaLabels, bool) {
	key := newBinaryEndpointKey(ip, port)
	t.mu.Lock()
	defer t.mu.Unlock()
	l, ok := t.media[key]
	if !ok {
		l, ok = t.mediaAliases[key]
	}
	return l, ok
}

// lookupLabels resolves a packet's media endpoint trying destination first
// (local receive endpoint, NAT-robust), then source. Returns the matched labels,
// the endpoint key used for flow identity, and which candidate matched ("dst" or
// "src") so FAS side-gating can reject src-fallback matches on offer endpoints.
func (t *Tracker) lookupLabels(
	src, dst binaryEndpointKey,
) (MediaLabels, binaryEndpointKey, string, bool) {
	if l, ok := t.media[dst]; ok {
		return l, dst, matchedByDst, true
	}
	if l, ok := t.mediaAliases[dst]; ok {
		return l, dst, matchedByDst, true
	}
	if l, ok := t.media[src]; ok {
		return l, src, matchedBySrc, true
	}
	if l, ok := t.mediaAliases[src]; ok {
		return l, src, matchedBySrc, true
	}
	return MediaLabels{}, binaryEndpointKey{}, "", false
}

// Observe ingests an RTP packet. Correlation tries the destination endpoint
// first (the local media endpoint that receives the stream — robust to NAT/asymmetric
// RTP where the source port is remapped), then falls back to the source endpoint.
// Returns (result, false) when neither is correlated to a SIP dialog (drop).
func (t *Tracker) Observe(
	srcIP string, srcPort uint16,
	dstIP string, dstPort uint16,
	h rtp.Header, arrival time.Time,
) (ObserveResult, bool) {
	src := newBinaryEndpointKey(srcIP, srcPort)
	dst := newBinaryEndpointKey(dstIP, dstPort)
	result, ok := t.observe(src, dst, h, arrival)
	if !ok {
		return ObserveResult{}, false
	}
	result.MatchedIP = dstIP
	if result.MatchedBy == matchedBySrc {
		result.MatchedIP = srcIP
	}
	return result, true
}

// ObserveIPv4 ingests an RTP packet without rendering packet addresses as strings.
func (t *Tracker) ObserveIPv4(
	srcIP [4]byte, srcPort uint16,
	dstIP [4]byte, dstPort uint16,
	h rtp.Header, arrival time.Time,
) (ObserveResult, bool) {
	return t.observe(
		newIPv4EndpointKey(srcIP, srcPort), newIPv4EndpointKey(dstIP, dstPort), h, arrival,
	)
}

func (t *Tracker) observe(
	src, dst binaryEndpointKey,
	h rtp.Header, arrival time.Time,
) (ObserveResult, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	labels, ep, matchedBy, ok := t.lookupLabels(src, dst)
	if !ok {
		return ObserveResult{}, false
	}

	codec := rtp.CodecName(h.PayloadType, labels.SDPCodecs)
	clockRate := uint32(defaultClockRate)
	if cr, crOk := labels.ClockRates[h.PayloadType]; crOk && cr > 0 {
		clockRate = cr
	}

	key := streamKey{endpoint: ep, ssrc: h.SSRC}
	entry, exists := t.streams[key]
	if !exists {
		entry = &streamEntry{
			revision: t.callRTP[labels.CallID],
			state:    newStreamState(h.SSRC, codec, clockRate, arrival),
			labels:   labels,
			codec:    codec,
		}
		t.streams[key] = entry
		t.ssrcIndex[h.SSRC] = append(t.ssrcIndex[h.SSRC], key)
		seen := entry.revision
		if seen.endpoints == nil {
			seen.endpoints = make(map[binaryEndpointKey]struct{})
		}
		seen.endpoints[ep] = struct{}{}
		t.dialogRTPObserved[labels.CallID] = true
	}

	if entry.revision.shared != 0 {
		t.markSharedOwners(ep, src, matchedBy)
	}
	if entry.labels.CallID != labels.CallID {
		entry.leg = 0
		entry.revision.ambiguousLegs = true
		t.callRTP[labels.CallID].ambiguousLegs = true
		// Preserve both directions' ambiguity without crediting a foreign stream.
		if entry.labels.Role != RoleUnknown {
			entry.revision.evidence |= ambiguousRTP
		}
		if labels.Role != RoleUnknown {
			t.callRTP[labels.CallID].evidence |= ambiguousRTP
		}
	} else {
		entry.recordLeg(matchedBy, exists)
		if labels.Role != RoleUnknown {
			entry.recordDirection(matchedBy)
		}
	}

	prevLost := entry.state.packetsLost
	prevTotal := entry.state.packetsTotal
	prevDup := entry.state.packetsDuplicate
	prevReorder := entry.state.packetsReorder
	if rtp.IsAudioCodec(codec) {
		entry.state.Observe(h, arrival)
	} else {
		entry.state.ObserveNonAudio(h, arrival)
	}
	counted := entry.state.packetsTotal > prevTotal
	var learned *MediaEndpoint
	if counted && matchedBy == matchedByDst {
		learned = t.learnSourceAlias(labels.CallID, ep, src)
	}

	var lostDelta uint64
	if entry.state.packetsLost >= prevLost {
		lostDelta = entry.state.packetsLost - prevLost
	}
	return ObserveResult{
		Leg:                entry.leg,
		Counted:            counted,
		Duplicate:          entry.state.packetsDuplicate > prevDup,
		Reorder:            entry.state.packetsReorder > prevReorder,
		Lost:               lostDelta,
		DelayVariationMs:   entry.state.lastPacketDelayVariationMs,
		StreamPacketsTotal: entry.state.packetsTotal,
		MatchedIPv4:        ep.ipv4,
		MatchedPort:        ep.port,
		MatchedBy:          matchedBy,
		Codec:              codec,
		Carrier:            labels.Carrier,
		UAType:             labels.UAType,
		SourceCountry:      labels.SourceCountry,
		Direction:          labels.Direction,
		CallID:             labels.CallID,
		LearnedEndpoint:    learned,
	}, true
}

// Snapshot returns the current statistics of all active RTP streams.
// Raw counters and cheap divisions are copied under the lock; expensive
// MOS/R-factor computation is deferred outside to minimize contention
// with Observe.
func (t *Tracker) Snapshot() []StreamStats {
	t.mu.Lock()
	out := make([]StreamStats, 0, len(t.streams))
	for _, e := range t.streams {
		s := e.state
		s.classifyLossRun()
		out = append(out, StreamStats{
			SSRC:             s.SSRC,
			Leg:              e.leg,
			Codec:            e.codec,
			Carrier:          e.labels.Carrier,
			UAType:           e.labels.UAType,
			SourceCountry:    e.labels.SourceCountry,
			Direction:        e.labels.Direction,
			CallID:           e.labels.CallID,
			PacketsTotal:     s.packetsTotal,
			PacketsLost:      s.packetsLost,
			PacketsDuplicate: s.packetsDuplicate,
			JitterMs:         s.JitterMs(),
			BurstLossDensity: s.BurstLossDensity(),
			GapLossDensity:   s.GapLossDensity(),
			LastSeen:         s.lastArrival,
		})
	}
	t.mu.Unlock()

	for i := range out {
		st := &out[i]
		expected := st.PacketsTotal + st.PacketsLost
		var lossRate float64
		if expected > 0 {
			lossRate = float64(st.PacketsLost) / float64(expected)
		}
		p := codecParams(st.Codec)
		r := computeRFactorWithJB(p, lossRate, st.JitterMs, jbMsDefault)
		st.RFactor = r
		st.MOS = mosFromR(r)
		st.MOSF1 = mosFromR(computeRFactorWithJB(p, lossRate, st.JitterMs, jbMsF1))
		st.MOSF2 = mosFromR(computeRFactorWithJB(p, lossRate, st.JitterMs, jbMsF2))
		st.MOSAdaptive = mosFromR(computeRFactorWithJB(p, lossRate, st.JitterMs, jbMsAdapt))
	}
	return out
}

// Cleanup removes streams idle for longer than the configured TTL. A stream is
// considered active if either RTP or RTCP has been observed within the TTL
// window — RTCP reports (sent every 5s per RFC 3550) keep the stream alive
// during RTP pauses (hold, mute, one-way audio), preventing quality metrics
// from degrading to orphans.
func (t *Tracker) Cleanup() {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for key, e := range t.streams {
		last := e.state.lastArrival
		if e.lastRTCP.After(last) {
			last = e.lastRTCP
		}
		if now.Sub(last) > t.ttl {
			t.removeSSRCIndex(key)
			delete(t.streams, key)
		}
	}
}

// removeSSRCIndex drops a stream key from the SSRC index. Caller holds t.mu.
func (t *Tracker) removeSSRCIndex(key streamKey) {
	keys := t.ssrcIndex[key.ssrc]
	for i, k := range keys {
		if k == key {
			if len(keys) == 1 {
				delete(t.ssrcIndex, key.ssrc)
				return
			}
			t.ssrcIndex[key.ssrc] = append(keys[:i], keys[i+1:]...)
			return
		}
	}
}

// LookupBySSRC resolves an SSRC (carried in an RTCP report block) to the context of
// the tracked RTP stream sending with that SSRC, enabling RTCP↔RTP correlation.
// When multiple streams share an SSRC (reuse across endpoints), the RTCP packet's
// endpoints disambiguate — destination first (NAT-robust, mirroring lookupLabels),
// then source. A unique SSRC resolves even without an endpoint match; an ambiguous
// SSRC (collision) without a matching endpoint returns false (cannot attribute
// safely). Returns false if no stream tracks the SSRC.
//
// Read-only: use this when you need just the context. The RTCP metric hot path
// uses RecordRTCP, which resolves the context and records the loss delta under a
// single lock (do NOT pair this lookup with a separate mutation — that reintroduces
// a TOCTOU window).
func (t *Tracker) LookupBySSRC(
	ssrc uint32,
	srcIP string, srcPort uint16,
	dstIP string, dstPort uint16,
) (RTCPContext, bool) {
	src := newBinaryEndpointKey(srcIP, srcPort)
	dst := newBinaryEndpointKey(dstIP, dstPort)
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.selectStream(ssrc, src, dst)
	if e == nil {
		return RTCPContext{}, false
	}
	return rtcpContext(e), true
}

// RecordRTCP records an RTCP RR observation for an SSRC and atomically returns
// the resolved stream context together with the cumulative-loss delta since the
// previous RR — the amount to add to rtcp_cumulative_loss_total. Performing the
// lookup and the delta update under a single lock guarantees the labels and the
// delta attribute to the SAME stream (no TOCTOU window where Cleanup could
// remove or replace the stream between a separate lookup and update). The first
// observation establishes the baseline and returns a zero delta (avoiding a
// rate() spike from cumulative-0 at hot start). A negative cumulative-lost
// (duplicates exceeding losses, RFC 3550 §6.4.1) returns a zero delta and
// preserves the baseline. A 24-bit wrap or session reset (current less than
// previous) yields the current value as the delta. Returns ok=false when the
// SSRC is untracked or cannot be attributed unambiguously (caller counts it as
// an uncorrelated report).
func (t *Tracker) RecordRTCP(
	ssrc uint32, cumulative int32,
	srcIP string, srcPort uint16,
	dstIP string, dstPort uint16,
) (RTCPContext, uint64, bool) {
	src := newBinaryEndpointKey(srcIP, srcPort)
	dst := newBinaryEndpointKey(dstIP, dstPort)
	return t.recordRTCP(ssrc, cumulative, src, dst)
}

// RecordRTCPIPv4 correlates an RTCP report without rendering packet addresses as strings.
func (t *Tracker) RecordRTCPIPv4(
	ssrc uint32, cumulative int32,
	srcIP [4]byte, srcPort uint16,
	dstIP [4]byte, dstPort uint16,
) (RTCPContext, uint64, bool) {
	return t.recordRTCP(
		ssrc, cumulative, newIPv4EndpointKey(srcIP, srcPort), newIPv4EndpointKey(dstIP, dstPort),
	)
}

func (t *Tracker) recordRTCP(
	ssrc uint32, cumulative int32,
	src, dst binaryEndpointKey,
) (RTCPContext, uint64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.selectStream(ssrc, src, dst)
	if e == nil {
		return RTCPContext{}, 0, false
	}
	e.lastRTCP = t.now()
	if cumulative < 0 {
		if !e.rtcpLossSeen {
			e.rtcpLossSeen = true
			e.rtcpPrevLoss = cumulative
		}
		return rtcpContext(e), 0, true
	}
	var delta uint64
	switch {
	case !e.rtcpLossSeen:
		e.rtcpLossSeen = true
	case cumulative >= e.rtcpPrevLoss:
		delta = uint64(cumulative - e.rtcpPrevLoss)
	default:
		delta = uint64(cumulative) // 24-bit wrap or session reset
	}
	e.rtcpPrevLoss = cumulative
	return rtcpContext(e), delta, true
}

// selectStream finds the tracked stream for an SSRC, disambiguating collisions by
// the RTCP packet's endpoints (destination first, then source). A unique SSRC
// (one stream) resolves even without an endpoint match — there is no collision
// to mis-attribute. An ambiguous SSRC (collision) without a matching endpoint
// returns nil so the caller counts the report as uncorrelated rather than
// attributing it to an arbitrary stream's labels. Caller holds t.mu.
func (t *Tracker) selectStream(
	ssrc uint32,
	src, dst binaryEndpointKey,
) *streamEntry {
	keys, ok := t.ssrcIndex[ssrc]
	if !ok || len(keys) == 0 {
		return nil
	}
	for _, ep := range []binaryEndpointKey{dst, src} {
		if rtcp, found := t.rtcpMedia[ep]; found {
			ep = rtcp.rtpEndpoint
		}
		for _, k := range keys {
			if k.endpoint != ep {
				continue
			}
			if e, found := t.streams[k]; found {
				return e
			}
		}
	}
	if len(keys) == 1 {
		// Unique SSRC: no collision possible, safe to attribute.
		if e, found := t.streams[keys[0]]; found {
			return e
		}
	}
	// Ambiguous SSRC without an endpoint match: cannot attribute safely.
	return nil
}

// rtcpContext builds the RTCP correlation context from a stream entry.
func rtcpContext(e *streamEntry) RTCPContext {
	return RTCPContext{Labels: e.labels, Codec: e.codec, ClockRate: e.state.clockRate}
}

// StreamCount returns the number of active RTP streams.
func (t *Tracker) StreamCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.streams)
}
