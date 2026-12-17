package exporter

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aibudaevv/sip-exporter/internal/dto"
	"github.com/aibudaevv/sip-exporter/internal/mediatracker"
	"github.com/aibudaevv/sip-exporter/internal/rtp"
	"github.com/aibudaevv/sip-exporter/internal/sdp"
	"github.com/aibudaevv/sip-exporter/internal/service"
)

type blockingRefreshDialoger struct {
	service.Dialoger

	started         chan struct{}
	continueRefresh chan struct{}
}

type blockingCleanupDialoger struct {
	service.Dialoger

	started chan struct{}
	release chan struct{}
}

type blockingCreateDialoger struct {
	service.Dialoger

	started chan struct{}
	release chan struct{}
}

func (d *blockingCreateDialoger) Create(p service.DialogParams) {
	close(d.started)
	<-d.release
	p.ExpiresAt = time.Now().Add(-time.Second)
	d.Dialoger.Create(p)
}

func (d *blockingCleanupDialoger) Cleanup() []service.CleanupResult {
	results := d.Dialoger.Cleanup()
	close(d.started)
	<-d.release
	return results
}

func (d *blockingRefreshDialoger) Refresh(dialogID string, expiresAt time.Time) (service.DialogParams, bool) {
	close(d.started)
	<-d.continueRefresh
	return d.Dialoger.Refresh(dialogID, expiresAt)
}

func makeRTPPayload(ssrc uint32) []byte {
	p := make([]byte, 12)
	p[0] = 0x80 // V=2, P=0, X=0, CC=0
	p[1] = 0x00 // M=0, PT=0 (PCMU)
	binary.BigEndian.PutUint16(p[2:4], 1)
	binary.BigEndian.PutUint32(p[4:8], 160)
	binary.BigEndian.PutUint32(p[8:12], ssrc)
	return p
}

// TestRTPCorrelationViaSDP verifies the full Group-4 pipeline: an INVITE with an
// SDP offer and a 200 OK with an SDP answer register two media endpoints, RTP
// from either endpoint is observed, and RTP without a correlated dialog is dropped.
func TestRTPCorrelationViaSDP(t *testing.T) {
	mm := &mockMetricser{}
	md := &mockDialoger{}
	e := &exporter{
		services:       services{metricser: mm, dialoger: md},
		inviteTracker:  make(map[string]inviteEntry),
		inviteSDP:      make(map[inviteSDPKey]inviteSDPEntity),
		optionsTracker: make(map[string]optionsEntry),
		mediaTracker:   mediatracker.NewTracker(rtpStreamTTL),
	}

	invite := []byte("INVITE sip:test SIP/2.0\r\n" +
		"From: <sip:a@b>;tag=fromtag\r\n" +
		"To: <sip:c@d>\r\n" +
		"Call-ID: rtp-corr-1\r\n" +
		"CSeq: 1 INVITE\r\n" +
		"Content-Type: application/sdp\r\n" +
		"\r\n" +
		"v=0\r\n" +
		"o=- 1 1 IN IP4 10.0.0.1\r\n" +
		"s=-\r\n" +
		"c=IN IP4 10.0.0.1\r\n" +
		"t=0 0\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"a=rtpmap:0 PCMU/8000\r\n")
	e.handleMessage("carrier-x", "", invite)

	ok200 := []byte("SIP/2.0 200 OK\r\n" +
		"From: <sip:a@b>;tag=fromtag\r\n" +
		"To: <sip:c@d>;tag=totag\r\n" +
		"Call-ID: rtp-corr-1\r\n" +
		"CSeq: 1 INVITE\r\n" +
		"Content-Type: application/sdp\r\n" +
		"\r\n" +
		"c=IN IP4 10.0.0.2\r\n" +
		"m=audio 5006 RTP/AVP 0\r\n" +
		"a=rtpmap:0 PCMU/8000\r\n")
	e.handleMessage("carrier-x", "", ok200)

	require.Len(t, md.created, 1, "INVITE 200 OK must create a dialog")

	// Caller-side RTP (matches the INVITE SDP endpoint).
	e.handleRTP(net.IPv4(10, 0, 0, 1), 5004, net.IPv4(0, 0, 0, 0), 0, makeRTPPayload(0xAABBCCDD))
	require.Equal(t, 1, e.mediaTracker.StreamCount(), "caller RTP must be observed")

	// Callee-side RTP (matches the 200 OK SDP endpoint).
	e.handleRTP(net.IPv4(10, 0, 0, 2), 5006, net.IPv4(0, 0, 0, 0), 0, makeRTPPayload(0x11223344))
	require.Equal(t, 2, e.mediaTracker.StreamCount(), "callee RTP must be observed")

	// RTP with no correlated endpoint is dropped.
	e.handleRTP(net.IPv4(9, 9, 9, 9), 1234, net.IPv4(0, 0, 0, 0), 0, makeRTPPayload(0xCAFEBABE))
	require.Equal(t, 2, e.mediaTracker.StreamCount(), "uncorrelated RTP must be dropped")

	// Labels (carrier/call-id) and codec propagate to the tracked streams.
	for _, s := range e.mediaTracker.Snapshot() {
		require.Equal(t, "carrier-x", s.Carrier)
		require.Equal(t, "rtp-corr-1", s.CallID)
		require.Equal(t, "PCMU", s.Codec)
	}
}

func TestRTPAcrossRevisionDoesNotEmitMissing(t *testing.T) {
	mm := &mockMetricser{}
	e := &exporter{
		services:     services{metricser: mm},
		mediaTracker: mediatracker.NewTracker(rtpStreamTTL),
	}
	labels := mediatracker.MediaLabels{CallID: "call-1"}
	e.mediaTracker.Register("10.0.0.1", 5004, labels)
	_, ok := e.mediaTracker.Observe(
		"10.0.0.99", 9999, "10.0.0.1", 5004,
		rtp.Header{Version: 2, SequenceNumber: 1, Timestamp: 160, SSRC: 1}, time.Unix(1000, 0),
	)
	require.True(t, ok)

	e.mediaTracker.Replace("call-1")
	e.mediaTracker.Register("10.0.1.1", 6004, labels)
	result, _ := e.mediaTracker.Unregister("call-1")
	e.handleRTPDialogResult(result, "carrier-a", "ua-a", "US", "ingress")

	require.True(t, result.RTPObserved)
	require.Zero(t, mm.missingRTPCalls)
}

func TestLateInvite200OKDoesNotConsumeNewerSDP(t *testing.T) {
	e := newSDPCSeqTestExporter()

	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPMessage(
		"cseq-call", "1", "", mediaSDP("10.0.0.1", 4000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPResponse(
		"cseq-call", "1", mediaSDP("10.0.0.2", 5000),
	)))
	requireEndpoint(t, e, "10.0.0.1", 4000, true)
	requireEndpoint(t, e, "10.0.0.2", 5000, true)

	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPMessage(
		"cseq-call", "2", "to-tag", mediaSDP("10.0.0.3", 6000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPResponse(
		"cseq-call", "1", mediaSDP("10.0.0.2", 5000),
	)))
	requireEndpoint(t, e, "10.0.0.3", 6000, false)

	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPResponse(
		"cseq-call", "2", mediaSDP("10.0.0.4", 7000),
	)))
	requireEndpoint(t, e, "10.0.0.1", 4000, false)
	requireEndpoint(t, e, "10.0.0.2", 5000, false)
	requireEndpoint(t, e, "10.0.0.3", 6000, true)
	requireEndpoint(t, e, "10.0.0.4", 7000, true)
	require.Equal(t, map[rtpEndpointKey]uint{
		{IP: 0x0A000003, Port: 6000}: 1,
		{IP: 0x0A000003, Port: 6001}: 1,
		{IP: 0x0A000004, Port: 7000}: 1,
		{IP: 0x0A000004, Port: 7001}: 1,
	}, e.rtpEndpointRefs)
}

func TestSDPCSeqRejectedOfferIsNotUsedByOfferlessRefresh(t *testing.T) {
	e := newSDPCSeqTestExporter()

	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPMessage(
		"rejected-call", "1", "", mediaSDP("10.0.1.1", 4000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPResponse(
		"rejected-call", "1", mediaSDP("10.0.1.2", 5000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPMessage(
		"rejected-call", "2", "to-tag", mediaSDP("10.0.1.3", 6000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteResponse(
		"488 Not Acceptable Here", "rejected-call", "2",
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteMessage(
		"rejected-call", "3", "to-tag",
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPResponse(
		"rejected-call", "3", mediaSDP("10.0.1.4", 7000),
	)))

	requireEndpoint(t, e, "10.0.1.1", 4000, true)
	requireEndpoint(t, e, "10.0.1.2", 5000, true)
	requireEndpoint(t, e, "10.0.1.3", 6000, false)
	requireEndpoint(t, e, "10.0.1.4", 7000, false)
}

func TestReinviteAfterExpiryDoesNotReplaceMedia(t *testing.T) {
	dialoger := &blockingRefreshDialoger{
		Dialoger:        service.NewDialoger(),
		started:         make(chan struct{}),
		continueRefresh: make(chan struct{}),
	}
	e := &exporter{
		services:        services{metricser: &mockMetricser{}, dialoger: dialoger},
		inviteTracker:   make(map[string]inviteEntry),
		inviteSDP:       make(map[inviteSDPKey]inviteSDPEntity),
		optionsTracker:  make(map[string]optionsEntry),
		mediaTracker:    mediatracker.NewTracker(rtpStreamTTL),
		rtpEndpointRefs: make(map[rtpEndpointKey]uint),
	}

	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPMessage(
		"expired-call", "1", "", mediaSDP("10.0.2.1", 4000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPResponse(
		"expired-call", "1", mediaSDP("10.0.2.2", 5000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPMessage(
		"expired-call", "2", "to-tag", mediaSDP("10.0.2.3", 6000),
	)))

	done := make(chan error, 1)
	go func() {
		done <- e.handleMessage("carrier-x", "", inviteSDPResponse(
			"expired-call", "2", mediaSDP("10.0.2.4", 7000),
		))
	}()
	<-dialoger.started
	dialogID, err := normalizeDialogID([]byte("expired-call"), []byte("from-tag"), []byte("to-tag"))
	require.NoError(t, err)
	dialoger.Delete(dialogID)
	e.unregisterMedia("expired-call", true)
	close(dialoger.continueRefresh)
	require.NoError(t, <-done)

	require.Empty(t, e.rtpEndpointRefs)
	requireEndpoint(t, e, "10.0.2.3", 6000, false)
	requireEndpoint(t, e, "10.0.2.4", 7000, false)
	offer, ok := e.takeInviteSDP("expired-call", "2", "from-tag")
	require.True(t, ok, "failed refresh must preserve the matching offer")
	require.Equal(t, mediaSDP("10.0.2.3", 6000), string(offer))
}

func TestDialogExpiryBlocksLateInvite200OKUntilTombstone(t *testing.T) {
	dialoger := &blockingCleanupDialoger{
		Dialoger: service.NewDialoger(),
		started:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	e := NewExporter(Deps{Metricser: &mockMetricser{}, Dialoger: dialoger}).(*exporter)
	dialogID, err := normalizeDialogID([]byte("expired-call"), []byte("from-tag"), []byte("to-tag"))
	require.NoError(t, err)
	dialoger.Create(service.DialogParams{
		DialogID: dialogID, ExpiresAt: time.Now().Add(-time.Second), CreatedAt: time.Now(), CallID: "expired-call",
	})

	releaseCleanup := sync.OnceFunc(func() { close(dialoger.release) })
	e.wg.Add(1)
	go e.sipDialogMetricsUpdate()
	t.Cleanup(func() {
		close(e.done)
		e.wg.Wait()
	})
	t.Cleanup(releaseCleanup)

	require.Eventually(t, func() bool {
		select {
		case <-dialoger.started:
			return true
		default:
			return false
		}
	}, 2*time.Second, 10*time.Millisecond)

	responseStarted := make(chan struct{})
	responseDone := make(chan error, 1)
	go func() {
		close(responseStarted)
		responseDone <- e.handleMessage("carrier", "", inviteSDPResponse(
			"expired-call", "1", mediaSDP("10.0.9.1", 9000),
		))
	}()
	<-responseStarted

	select {
	case responseErr := <-responseDone:
		require.NoError(t, responseErr)
		t.Fatal("late INVITE 200 OK completed before expiry installed its tombstone")
	case <-time.After(200 * time.Millisecond):
	}

	releaseCleanup()
	require.NoError(t, <-responseDone)
	require.False(t, dialoger.HasActiveDialog(dialogID))
	_, registered := e.mediaTracker.Lookup("10.0.9.1", 9000)
	require.False(t, registered)
}

func TestInvite200OKCompletesBeforeConcurrentDialogExpiry(t *testing.T) {
	dialoger := &blockingCreateDialoger{
		Dialoger: service.NewDialoger(),
		started:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	e := NewExporter(Deps{Metricser: &mockMetricser{}, Dialoger: dialoger}).(*exporter)

	responseDone := make(chan error, 1)
	go func() {
		responseDone <- e.handleMessage("carrier", "", inviteSDPResponse(
			"response-first", "1", mediaSDP("10.0.9.2", 9002),
		))
	}()
	<-dialoger.started

	cleanupDone := make(chan []expiredDialog, 1)
	go func() { cleanupDone <- e.cleanupExpiredDialogs() }()
	select {
	case <-cleanupDone:
		t.Fatal("expiry completed while INVITE 200 OK lifecycle was still in progress")
	case <-time.After(200 * time.Millisecond):
	}

	close(dialoger.release)
	require.NoError(t, <-responseDone)
	<-cleanupDone

	dialogID, err := normalizeDialogID([]byte("response-first"), []byte("from-tag"), []byte("to-tag"))
	require.NoError(t, err)
	require.False(t, dialoger.HasActiveDialog(dialogID))
	_, registered := e.mediaTracker.Lookup("10.0.9.2", 9002)
	require.False(t, registered)
}

func TestDialogExpiryTombstoneDoesNotRejectUnrelatedInvite200OK(t *testing.T) {
	dialoger := service.NewDialoger()
	e := NewExporter(Deps{Metricser: &mockMetricser{}, Dialoger: dialoger}).(*exporter)
	expiredID, err := normalizeDialogID([]byte("expired-call"), []byte("from-tag"), []byte("to-tag"))
	require.NoError(t, err)
	dialoger.Create(service.DialogParams{
		DialogID: expiredID, ExpiresAt: time.Now().Add(-time.Second), CreatedAt: time.Now(), CallID: "expired-call",
	})

	e.cleanupExpiredDialogs()
	require.NoError(t, e.handleMessage("carrier", "", inviteSDPResponse(
		"unrelated-call", "1", mediaSDP("10.0.9.3", 9003),
	)))

	unrelatedID, err := normalizeDialogID([]byte("unrelated-call"), []byte("from-tag"), []byte("to-tag"))
	require.NoError(t, err)
	require.True(t, dialoger.HasActiveDialog(unrelatedID))
	_, registered := e.mediaTracker.Lookup("10.0.9.3", 9003)
	require.True(t, registered)
}

func TestReinviteRefreshAppliesMatchingRevisionOnce(t *testing.T) {
	e := newSDPCSeqTestExporter()

	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPMessage(
		"refresh-call", "1", "", mediaSDP("10.0.3.1", 4000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPResponse(
		"refresh-call", "1", mediaSDP("10.0.3.2", 5000),
	)))
	require.NoError(t, e.handleMessage("carrier-x", "", inviteSDPMessage(
		"refresh-call", "2", "to-tag", mediaSDP("10.0.3.3", 6000),
	)))
	response := inviteSDPResponse("refresh-call", "2", mediaSDP("10.0.3.4", 7000))
	require.NoError(t, e.handleMessage("carrier-x", "", response))
	require.NoError(t, e.handleMessage("carrier-x", "", response))

	requireEndpoint(t, e, "10.0.3.1", 4000, false)
	requireEndpoint(t, e, "10.0.3.2", 5000, false)
	requireEndpoint(t, e, "10.0.3.3", 6000, true)
	requireEndpoint(t, e, "10.0.3.4", 7000, true)
	require.Equal(t, map[rtpEndpointKey]uint{
		{IP: 0x0A000303, Port: 6000}: 1,
		{IP: 0x0A000303, Port: 6001}: 1,
		{IP: 0x0A000304, Port: 7000}: 1,
		{IP: 0x0A000304, Port: 7001}: 1,
	}, e.rtpEndpointRefs)
	_, ok := e.takeInviteSDP("refresh-call", "2", "from-tag")
	require.False(t, ok, "successful refresh must consume the matching offer once")
}

func TestReplaceMediaRevisionRefCounts(t *testing.T) {
	oldEndpoint := mediatracker.MediaEndpoint{IP: "10.0.4.1", Port: 4000}
	newEndpoint := mediatracker.MediaEndpoint{IP: "10.0.4.2", Port: 5000}
	oldKey, ok := ipPortToKey(oldEndpoint.IP, oldEndpoint.Port)
	require.True(t, ok)
	newKey, ok := ipPortToKey(newEndpoint.IP, newEndpoint.Port)
	require.True(t, ok)

	tests := []struct {
		name          string
		next          []mediatracker.MediaEndpoint
		shared        bool
		wantAtNext    map[rtpEndpointKey]uint
		wantAfterward map[rtpEndpointKey]uint
	}{
		{
			name:       "unchanged revision retains old endpoint during registration",
			next:       []mediatracker.MediaEndpoint{oldEndpoint},
			wantAtNext: map[rtpEndpointKey]uint{oldKey: 1},
			wantAfterward: map[rtpEndpointKey]uint{
				oldKey: 1,
			},
		},
		{
			name:       "changed revision releases old endpoint",
			next:       []mediatracker.MediaEndpoint{newEndpoint},
			wantAtNext: map[rtpEndpointKey]uint{oldKey: 1},
			wantAfterward: map[rtpEndpointKey]uint{
				newKey: 1,
			},
		},
		{
			name:          "held revision releases old endpoint",
			wantAtNext:    map[rtpEndpointKey]uint{oldKey: 1},
			wantAfterward: map[rtpEndpointKey]uint{},
		},
		{
			name:       "shared endpoint retains the other dialog ownership",
			shared:     true,
			wantAtNext: map[rtpEndpointKey]uint{oldKey: 2},
			wantAfterward: map[rtpEndpointKey]uint{
				oldKey: 1,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &exporter{
				mediaTracker:    mediatracker.NewTracker(rtpStreamTTL),
				rtpEndpointRefs: make(map[rtpEndpointKey]uint),
			}
			labels := mediatracker.MediaLabels{CallID: "call-1"}
			require.True(t, e.mediaTracker.Register(oldEndpoint.IP, oldEndpoint.Port, labels).Added)
			e.retainRTPEndpoint(oldEndpoint.IP, oldEndpoint.Port)
			if tt.shared {
				sharedLabels := mediatracker.MediaLabels{CallID: "call-2"}
				require.True(t, e.mediaTracker.Register(oldEndpoint.IP, oldEndpoint.Port, sharedLabels).Added)
				e.retainRTPEndpoint(oldEndpoint.IP, oldEndpoint.Port)
			}

			e.replaceMediaRevision("call-1", func() {
				require.Equal(t, tt.wantAtNext, e.rtpEndpointRefs)
				if tt.shared {
					gotLabels, found := e.mediaTracker.Lookup(oldEndpoint.IP, oldEndpoint.Port)
					require.True(t, found)
					require.Equal(t, "call-2", gotLabels.CallID)
				}
				for _, endpoint := range tt.next {
					if e.mediaTracker.Register(endpoint.IP, endpoint.Port, labels).Added {
						e.retainRTPEndpoint(endpoint.IP, endpoint.Port)
					}
				}
			})

			require.Equal(t, tt.wantAfterward, e.rtpEndpointRefs)
		})
	}
}

func newSDPCSeqTestExporter() *exporter {
	return &exporter{
		services:       services{metricser: &mockMetricser{}, dialoger: &mockDialoger{}},
		inviteTracker:  make(map[string]inviteEntry),
		inviteSDP:      make(map[inviteSDPKey]inviteSDPEntity),
		optionsTracker: make(map[string]optionsEntry),
		mediaTracker:   mediatracker.NewTracker(rtpStreamTTL),
	}
}

func inviteSDPMessage(callID, cseq, toTag, body string) []byte {
	return append(inviteMessage(callID, cseq, toTag), []byte(
		"Content-Type: application/sdp\r\n\r\n"+body,
	)...)
}

func inviteMessage(callID, cseq, toTag string) []byte {
	to := "To: <sip:b@example.com>"
	if toTag != "" {
		to += ";tag=" + toTag
	}
	return []byte(fmt.Sprintf("INVITE sip:b@example.com SIP/2.0\r\n"+
		"From: <sip:a@example.com>;tag=from-tag\r\n"+
		"%s\r\nCall-ID: %s\r\nCSeq: %s INVITE\r\n", to, callID, cseq))
}

func inviteSDPResponse(callID, cseq, body string) []byte {
	return append(inviteResponse("200 OK", callID, cseq), []byte(
		"Content-Type: application/sdp\r\n\r\n"+body,
	)...)
}

func inviteResponse(status, callID, cseq string) []byte {
	return []byte(fmt.Sprintf("SIP/2.0 %s\r\n"+
		"From: <sip:a@example.com>;tag=from-tag\r\n"+
		"To: <sip:b@example.com>;tag=to-tag\r\n"+
		"Call-ID: %s\r\nCSeq: %s INVITE\r\n", status, callID, cseq))
}

func mediaSDP(ip string, port uint16) string {
	return fmt.Sprintf("v=0\r\nc=IN IP4 %s\r\nm=audio %d RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n", ip, port)
}

func requireEndpoint(t *testing.T, e *exporter, ip string, port uint16, want bool) {
	t.Helper()
	_, got := e.mediaTracker.Lookup(ip, port)
	require.Equal(t, want, got, "%s:%d lookup", ip, port)
}

func makeRTPPayloadSeq(ssrc uint32, seq uint16) []byte {
	return makeRTPPayloadSeqTimestamp(ssrc, seq, 160)
}

func makeRTPPayloadSeqTimestamp(ssrc uint32, seq uint16, timestamp uint32) []byte {
	p := make([]byte, 12)
	p[0] = 0x80
	p[1] = 0x00
	binary.BigEndian.PutUint16(p[2:4], seq)
	binary.BigEndian.PutUint32(p[4:8], timestamp)
	binary.BigEndian.PutUint32(p[8:12], ssrc)
	return p
}

// TestRTPHandleRTPBranches exercises the four decision branches in handleRTP:
// ParseHeader error (drop), Counted=true (UpdateRTPPackets), Counted=false (skip),
// and Lost>0 (UpdateRTPLoss).
func TestRTPHandleRTPBranches(t *testing.T) {
	mm := &mockMetricser{}
	md := &mockDialoger{}
	e := &exporter{
		services:       services{metricser: mm, dialoger: md},
		inviteTracker:  make(map[string]inviteEntry),
		inviteSDP:      make(map[inviteSDPKey]inviteSDPEntity),
		optionsTracker: make(map[string]optionsEntry),
		mediaTracker:   mediatracker.NewTracker(rtpStreamTTL),
	}
	e.mediaTracker.Register("10.0.0.1", 5004, mediatracker.MediaLabels{
		Carrier:    "c",
		UAType:     "u",
		CallID:     "call-x",
		SDPCodecs:  map[uint8]string{0: "PCMU"},
		ClockRates: map[uint8]uint32{0: 8000},
	})

	// 1. ParseHeader error: 5-byte payload with V=2 but too short
	shortPayload := []byte{0x80, 0x00, 0x00, 0x01, 0x00}
	e.handleRTP(net.IPv4(10, 0, 0, 1), 5004, net.IPv4(0, 0, 0, 0), 0, shortPayload)
	require.Equal(t, 0, e.mediaTracker.StreamCount(), "invalid RTP header must be dropped")
	require.Equal(t, 0, mm.rtpPacketsCalls, "ParseHeader error must not call UpdateRTPPackets")

	// 2. First packet: Counted=true → UpdateRTPPackets called, Lost=0
	e.handleRTP(net.IPv4(10, 0, 0, 1), 5004, net.IPv4(0, 0, 0, 0), 0, makeRTPPayloadSeq(0xAA, 1))
	require.Equal(t, 1, mm.rtpPacketsCalls, "first packet must be counted")
	require.Equal(t, 0, mm.rtpLossCalls, "first packet must not report loss")

	// 3. Gap packet (seq=5): Counted=true, Lost>0 → UpdateRTPLoss called
	e.handleRTP(net.IPv4(10, 0, 0, 1), 5004, net.IPv4(0, 0, 0, 0), 0, makeRTPPayloadSeq(0xAA, 5))
	require.Equal(t, 2, mm.rtpPacketsCalls)
	require.Equal(t, 1, mm.rtpLossCalls, "gap must report loss")
	require.Equal(t, uint64(3), mm.rtpLossValue)

	// 4. Duplicate (seq=5): Counted=false → UpdateRTPPackets NOT called
	e.handleRTP(net.IPv4(10, 0, 0, 1), 5004, net.IPv4(0, 0, 0, 0), 0, makeRTPPayloadSeq(0xAA, 5))
	require.Equal(t, 2, mm.rtpPacketsCalls, "duplicate must not be counted")
}

func TestRTPMetricHandlePreservesPacketOutcomes(t *testing.T) {
	tests := []struct {
		name           string
		sequences      []uint16
		wantPackets    int
		wantPDVSamples int
		wantDuplicates int
		wantReorders   int
		wantLossCalls  int
		wantLost       uint64
	}{
		{name: "first packet", sequences: []uint16{1}, wantPackets: 1},
		{name: "second forward packet", sequences: []uint16{1, 2}, wantPackets: 2, wantPDVSamples: 1},
		{name: "duplicate", sequences: []uint16{1, 1}, wantPackets: 1, wantDuplicates: 1},
		{name: "reorder", sequences: []uint16{5, 3}, wantPackets: 1, wantReorders: 1},
		{
			name: "new loss", sequences: []uint16{1, 5}, wantPackets: 2, wantPDVSamples: 1,
			wantLossCalls: 1, wantLost: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mm := &mockMetricser{}
			e := &exporter{
				services:     services{metricser: mm, dialoger: &mockDialoger{}},
				mediaTracker: mediatracker.NewTracker(rtpStreamTTL),
				pktTimestamp: time.Unix(1_700_000_000, 0),
			}
			e.mediaTracker.Register("10.0.0.1", 5004, mediatracker.MediaLabels{
				Carrier: "carrier-a", UAType: "yealink", SourceCountry: "US", Direction: "inbound",
				CallID: "call-metrics", SDPCodecs: map[uint8]string{0: "PCMU"},
				ClockRates: map[uint8]uint32{0: 8000},
			})

			for i, sequence := range tt.sequences {
				e.pktTimestamp = time.Unix(1_700_000_000, 0).Add(time.Duration(i) * 45 * time.Millisecond)
				_, err := e.handleRTPIPv4(
					[4]byte{10, 0, 0, 1}, 5004, [4]byte{}, 0,
					makeRTPPayloadSeqTimestamp(0xAABB, sequence, uint32(i+1)*160),
				)
				require.NoError(t, err)
			}

			require.Equal(t, 1, mm.rtpBindCalls)
			wantLabels := [][6]string{{"carrier-a", "yealink", "PCMU", "US", "inbound", "unknown"}}
			require.Equal(t, wantLabels, mm.rtpBindLabels)
			require.Equal(t, tt.wantPackets, mm.rtpPacketsCalls)
			require.Equal(t, tt.wantPDVSamples, mm.rtpPDVCalls)
			if tt.wantPDVSamples > 0 {
				require.InDelta(t, 25, mm.rtpPDVValue, 0.0001)
			}
			require.Equal(t, tt.wantDuplicates, mm.rtpDuplicateCalls)
			require.Equal(t, tt.wantReorders, mm.rtpOutOfOrderCalls)
			require.Equal(t, tt.wantLossCalls, mm.rtpLossCalls)
			require.Equal(t, tt.wantLost, mm.rtpLossValue)
		})
	}
}

func TestRTPMetricHandleCacheUsesEveryLabel(t *testing.T) {
	base := mediatracker.MediaLabels{
		Carrier: "carrier-a", UAType: "yealink", SourceCountry: "US", Direction: "inbound",
		SDPCodecs: map[uint8]string{0: "PCMU"}, ClockRates: map[uint8]uint32{0: 8000},
	}
	tests := []mediatracker.MediaLabels{
		base,
		base,
		{Carrier: "carrier-b", UAType: "yealink", SourceCountry: "US", Direction: "inbound",
			SDPCodecs: base.SDPCodecs, ClockRates: base.ClockRates},
		{Carrier: "carrier-a", UAType: "polycom", SourceCountry: "US", Direction: "inbound",
			SDPCodecs: base.SDPCodecs, ClockRates: base.ClockRates},
		{Carrier: "carrier-a", UAType: "yealink", SourceCountry: "DE", Direction: "inbound",
			SDPCodecs: base.SDPCodecs, ClockRates: base.ClockRates},
		{Carrier: "carrier-a", UAType: "yealink", SourceCountry: "US", Direction: "outbound",
			SDPCodecs: base.SDPCodecs, ClockRates: base.ClockRates},
		{Carrier: "carrier-a", UAType: "yealink", SourceCountry: "US", Direction: "inbound",
			SDPCodecs: map[uint8]string{0: "PCMA"}, ClockRates: base.ClockRates},
	}

	mm := &mockMetricser{}
	e := &exporter{
		services:     services{metricser: mm, dialoger: &mockDialoger{}},
		mediaTracker: mediatracker.NewTracker(rtpStreamTTL),
		pktTimestamp: time.Unix(1_700_000_000, 0),
	}
	for i, labels := range tests {
		labels.CallID = fmt.Sprintf("call-%d", i)
		ip := fmt.Sprintf("10.0.0.%d", i+1)
		e.mediaTracker.Register(ip, 5004, labels)
		_, err := e.handleRTP(
			net.ParseIP(ip), 5004, net.IPv4zero, 0,
			makeRTPPayloadSeq(uint32(i+1), 1),
		)
		require.NoError(t, err)
	}

	require.Equal(t, 6, mm.rtpBindCalls, "same labels share one handle; each independently changed label binds another")
}

func TestRTPSourceAliasLearning(t *testing.T) {
	tests := []struct {
		name         string
		sourceIP     net.IP
		wantAlias    bool
		wantRefCount uint
		wantLearned  int
	}{
		{
			name:         "destination match learns remapped peer port",
			sourceIP:     net.IPv4(10, 0, 0, 1),
			wantAlias:    true,
			wantRefCount: 1,
			wantLearned:  1,
		},
		{
			name:         "source IP mismatch counts packet without alias",
			sourceIP:     net.IPv4(10, 0, 0, 99),
			wantAlias:    false,
			wantRefCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mm := &mockMetricser{}
			e := &exporter{
				services:        services{metricser: mm, dialoger: &mockDialoger{}},
				mediaTracker:    mediatracker.NewTracker(rtpStreamTTL),
				rtpEndpointRefs: make(map[rtpEndpointKey]uint),
			}
			e.mediaTracker.Register("10.0.0.1", 4000, mediatracker.MediaLabels{
				Carrier: "carrier", UAType: "ua", CallID: "call-1",
				SDPCodecs: map[uint8]string{0: "PCMU"}, ClockRates: map[uint8]uint32{0: 8000},
			})
			e.mediaTracker.Register("10.0.0.2", 5000, mediatracker.MediaLabels{
				Carrier: "carrier", UAType: "ua", CallID: "call-1",
				SDPCodecs: map[uint8]string{0: "PCMU"}, ClockRates: map[uint8]uint32{0: 8000},
			})

			_, err := e.handleRTP(tt.sourceIP, 4100, net.IPv4(10, 0, 0, 2), 5000, makeRTPPayload(1))
			require.NoError(t, err)
			require.Equal(t, 1, mm.rtpPacketsCalls)
			if tt.wantAlias {
				_, err = e.handleRTP(
					tt.sourceIP, 4100, net.IPv4(10, 0, 0, 2), 5000, makeRTPPayloadSeq(1, 2),
				)
				require.NoError(t, err)
				require.Equal(t, 2, mm.rtpPacketsCalls)
			}

			alias := rtpEndpointKey{IP: 0x0A000001, Port: 4100}
			_, gotAlias := e.rtpEndpointRefs[alias]
			require.Equal(t, tt.wantAlias, gotAlias)
			require.Equal(t, tt.wantRefCount, e.rtpEndpointRefs[alias])
			require.Len(t, e.rtpEndpointRefs, int(tt.wantRefCount))
			require.Equal(t, tt.wantLearned, mm.rtpAliasLearnedCalls)
			if tt.wantLearned > 0 {
				require.Equal(t, "carrier", mm.rtpAliasCarrier)
				require.Empty(t, mm.rtpAliasDirection)
				require.Equal(t, "source_port", mm.rtpAliasMismatchType)
			}
		})
	}
}

func TestRTPSourceAliasReverseFlowCounted(t *testing.T) {
	e, mm := newLearnedAliasTestExporter(t)

	_, ok := e.mediaTracker.Lookup("10.0.0.1", 4100)
	require.True(t, ok, "learned alias must resolve in the tracker")
	_, err := e.handleRTP(
		net.IPv4(10, 0, 0, 2), 5000, net.IPv4(10, 0, 0, 1), 4100, makeRTPPayload(2),
	)
	require.NoError(t, err)
	require.Equal(t, 2, mm.rtpPacketsCalls, "reverse flow through learned alias must be counted")
	require.Equal(t, uint(1), e.rtpEndpointRefs[rtpEndpointKey{IP: 0x0A000001, Port: 4100}])
	result, _ := e.unregisterMedia("call-1", true)
	require.False(t, result.OneWay)
	require.Equal(t, 1, mm.rtpAliasLearnedCalls)
	require.Equal(t, 1, mm.rtpAliasReleasedCalls)
}

func TestRTPAliasMetricOwnershipIgnoresForeignRTCP(t *testing.T) {
	e, mm := newLearnedAliasTestExporter(t)
	require.True(t, e.mediaTracker.RegisterRTCP("10.0.0.1", 4100, "10.0.0.9", 9000, "call-2"))
	e.retainRTPEndpoint("10.0.0.1", 4100)

	e.unregisterMedia("call-2", true)
	require.Zero(t, mm.rtpAliasReleasedCalls)

	e.unregisterMedia("call-1", true)
	require.Equal(t, 1, mm.rtpAliasReleasedCalls)
}

func TestExplicitMediaEndpointTransfersLearnedAliasOwnership(t *testing.T) {
	e, mm := newLearnedAliasTestExporter(t)
	alias := rtpEndpointKey{IP: 0x0A000001, Port: 4100}
	endpointMap := &fakeRTPEndpointMap{present: map[rtpEndpointKey]bool{alias: true}}
	e.rtpEndpointsMaps = []rtpEndpointMap{endpointMap}
	_, err := e.handleRTP(
		net.IPv4(10, 0, 0, 2), 5000, net.IPv4(10, 0, 0, 1), 4100, makeRTPPayload(1),
	)
	require.NoError(t, err)

	e.mediaLifecycleMu.Lock()
	e.registerMediaEndpoints(sdp.Parse([]byte(mediaSDP("10.0.0.1", 4100))), sampleMediaLabels("call-2"))
	e.mediaLifecycleMu.Unlock()

	labels, ok := e.mediaTracker.Lookup("10.0.0.1", 4100)
	require.True(t, ok)
	require.Equal(t, "call-2", labels.CallID)
	require.Equal(t, uint(1), e.rtpEndpointRefs[alias])
	require.Equal(t, 1, mm.rtpAliasReleasedCalls)
	require.NotContains(t, e.rtpAliasLabels, rtpAliasKey{endpoint: alias, callID: "call-1"})
	require.True(t, endpointMap.present[alias], "transfer must not remove the BPF key")
	require.Empty(t, endpointMap.deletes, "transfer must not create a zero-ref gap")
	_, err = e.handleRTP(
		net.IPv4(10, 0, 0, 9), 9000, net.IPv4(10, 0, 0, 1), 4100, makeRTPPayload(1),
	)
	require.NoError(t, err)
	stats := e.mediaTracker.Snapshot()
	require.Len(t, stats, 2)
	callIDs := []string{stats[0].CallID, stats[1].CallID}
	require.ElementsMatch(t, []string{"call-1", "call-2"}, callIDs)

	e.unregisterMedia("call-1", true)
	require.Equal(t, uint(1), e.rtpEndpointRefs[alias])
	require.True(t, endpointMap.present[alias])
	require.NotContains(t, endpointMap.deletes, alias)

	e.unregisterMedia("call-2", true)
	require.NotContains(t, e.rtpEndpointRefs, alias)
	aliasDeletes := 0
	for _, key := range endpointMap.deletes {
		if key == alias {
			aliasDeletes++
		}
	}
	require.Equal(t, 1, aliasDeletes)
	require.False(t, endpointMap.present[alias])
}

func TestRTPLearnedAliasLifecycle(t *testing.T) {
	tests := []struct {
		name     string
		apply    func(*testing.T, *exporter)
		wantRefs map[rtpEndpointKey]uint
	}{
		{name: "BYE releases alias", apply: func(t *testing.T, e *exporter) {
			require.NoError(t, e.handleBye200OK(dto.Packet{
				CallID: []byte("call-1"), From: dto.From{Tag: []byte("from-tag")}, To: dto.To{Tag: []byte("to-tag")},
			}, ""))
			require.NoError(t, e.handleBye200OK(dto.Packet{
				CallID: []byte("call-1"), From: dto.From{Tag: []byte("from-tag")}, To: dto.To{Tag: []byte("to-tag")},
			}, ""))
		}, wantRefs: map[rtpEndpointKey]uint{}},
		{name: "hold re-INVITE releases alias", apply: func(t *testing.T, e *exporter) {
			e.storeInviteSDP("call-1", "2", []byte(fasSdpHeld), "from-tag")
			response := fasInvite200OK("call-1", fasSdpHeld)
			response.CSeq.ID = []byte("2")
			require.NoError(t, e.handleInvite200OK("carrier", "ua", "", "", response, true))
		}, wantRefs: map[rtpEndpointKey]uint{}},
		{name: "changed re-INVITE releases alias", apply: func(t *testing.T, e *exporter) {
			e.storeInviteSDP("call-1", "2", []byte(mediaSDP("10.0.1.1", 6000)), "from-tag")
			response := fasInvite200OK("call-1", mediaSDP("10.0.1.2", 7000))
			response.CSeq.ID = []byte("2")
			require.NoError(t, e.handleInvite200OK("carrier", "ua", "", "", response, true))
		}, wantRefs: map[rtpEndpointKey]uint{
			{IP: 0x0A000101, Port: 6000}: 1, {IP: 0x0A000101, Port: 6001}: 1,
			{IP: 0x0A000102, Port: 7000}: 1, {IP: 0x0A000102, Port: 7001}: 1,
		}},
		{name: "unchanged re-INVITE replaces alias", apply: func(t *testing.T, e *exporter) {
			e.storeInviteSDP("call-1", "2", []byte(mediaSDP("10.0.0.1", 4000)), "from-tag")
			response := fasInvite200OK("call-1", mediaSDP("10.0.0.2", 5000))
			response.CSeq.ID = []byte("2")
			require.NoError(t, e.handleInvite200OK("carrier", "ua", "", "", response, true))
		}, wantRefs: map[rtpEndpointKey]uint{
			{IP: 0x0A000001, Port: 4000}: 1, {IP: 0x0A000001, Port: 4001}: 1,
			{IP: 0x0A000002, Port: 5000}: 1, {IP: 0x0A000002, Port: 5001}: 1,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, mm := newLearnedAliasTestExporter(t)
			tt.apply(t, e)

			require.NotContains(t, e.rtpEndpointRefs, rtpEndpointKey{IP: 0x0A000001, Port: 4100})
			_, ok := e.mediaTracker.Lookup("10.0.0.1", 4100)
			require.False(t, ok)
			require.Equal(t, tt.wantRefs, e.rtpEndpointRefs)
			require.Equal(t, 1, mm.rtpAliasLearnedCalls)
			require.Equal(t, 1, mm.rtpAliasReleasedCalls)
		})
	}
}

func TestRTPLearnedAliasSessionExpiry(t *testing.T) {
	mm := &mockMetricser{}
	dialoger := service.NewDialoger()
	e := NewExporter(Deps{Metricser: mm, Dialoger: dialoger}).(*exporter)
	learnAliasOnExporter(t, e)
	dialogID, err := normalizeDialogID([]byte("call-1"), []byte("from-tag"), []byte("to-tag"))
	require.NoError(t, err)
	dialoger.Create(service.DialogParams{
		DialogID: dialogID, ExpiresAt: time.Now().Add(-time.Second), CreatedAt: time.Now(), CallID: "call-1",
	})
	e.wg.Add(1)
	go e.sipDialogMetricsUpdate()
	t.Cleanup(func() {
		close(e.done)
		e.wg.Wait()
	})

	require.Eventually(t, func() bool {
		e.rtpEndpointMutex.Lock()
		defer e.rtpEndpointMutex.Unlock()
		return len(e.rtpEndpointRefs) == 0
	}, 2*time.Second, 10*time.Millisecond)
	_, ok := e.mediaTracker.Lookup("10.0.0.1", 4100)
	require.False(t, ok)
	require.Equal(t, 1, mm.rtpAliasLearnedCalls)
	e.mediaLifecycleMu.Lock()
	defer e.mediaLifecycleMu.Unlock()
	require.Equal(t, 1, mm.rtpAliasReleasedCalls)
}

func newLearnedAliasTestExporter(t *testing.T) (*exporter, *mockMetricser) {
	t.Helper()
	mm := &mockMetricser{}
	e := &exporter{
		services:        services{metricser: mm, dialoger: &mockDialoger{}},
		mediaTracker:    mediatracker.NewTracker(rtpStreamTTL),
		rtpEndpointRefs: make(map[rtpEndpointKey]uint),
		inviteSDP:       make(map[inviteSDPKey]inviteSDPEntity),
	}
	createActiveTestDialog(t, e.services.dialoger)
	learnAliasOnExporter(t, e)
	return e, mm
}

func learnAliasOnExporter(t *testing.T, e *exporter) {
	t.Helper()
	for _, endpoint := range []mediatracker.MediaEndpoint{
		{IP: "10.0.0.1", Port: 4000}, {IP: "10.0.0.2", Port: 5000},
	} {
		require.True(t, e.mediaTracker.Register(endpoint.IP, endpoint.Port, sampleMediaLabels("call-1")).Added)
		e.retainRTPEndpoint(endpoint.IP, endpoint.Port)
	}
	_, err := e.handleRTP(
		net.IPv4(10, 0, 0, 1), 4100, net.IPv4(10, 0, 0, 2), 5000, makeRTPPayload(1),
	)
	require.NoError(t, err)
	require.Equal(t, uint(1), e.rtpEndpointRefs[rtpEndpointKey{IP: 0x0A000001, Port: 4100}])
}

func sampleMediaLabels(callID string) mediatracker.MediaLabels {
	return mediatracker.MediaLabels{
		Carrier: "carrier", UAType: "ua", CallID: callID,
		SDPCodecs: map[uint8]string{0: "PCMU"}, ClockRates: map[uint8]uint32{0: 8000},
	}
}

func TestRTPSourceAliasSharedDestinationCounted(t *testing.T) {
	mm := &mockMetricser{}
	e := &exporter{
		services:        services{metricser: mm, dialoger: &mockDialoger{}},
		mediaTracker:    mediatracker.NewTracker(rtpStreamTTL),
		rtpEndpointRefs: make(map[rtpEndpointKey]uint),
	}
	for _, registration := range []struct {
		ip     string
		port   uint16
		callID string
	}{
		{ip: "10.0.0.1", port: 4000, callID: "call-1"},
		{ip: "10.0.0.2", port: 5000, callID: "call-1"},
		{ip: "10.0.0.1", port: 4001, callID: "call-2"},
		{ip: "10.0.0.2", port: 5000, callID: "call-2"},
	} {
		e.mediaTracker.Register(registration.ip, registration.port, mediatracker.MediaLabels{
			Carrier: "carrier", UAType: "ua", CallID: registration.callID,
			SDPCodecs: map[uint8]string{0: "PCMU"}, ClockRates: map[uint8]uint32{0: 8000},
		})
	}

	_, err := e.handleRTP(
		net.IPv4(10, 0, 0, 1), 4100, net.IPv4(10, 0, 0, 2), 5000, makeRTPPayload(1),
	)
	require.NoError(t, err)
	require.Equal(t, 1, mm.rtpPacketsCalls)
	require.NotContains(t, e.rtpEndpointRefs, rtpEndpointKey{IP: 0x0A000001, Port: 4100})
}

func TestReinviteHoldReleasesLearnedAlias(t *testing.T) {
	dialoger := &mockDialoger{}
	e := &exporter{
		services:        services{metricser: &mockMetricser{}, dialoger: dialoger},
		inviteSDP:       make(map[inviteSDPKey]inviteSDPEntity),
		mediaTracker:    mediatracker.NewTracker(rtpStreamTTL),
		rtpEndpointRefs: make(map[rtpEndpointKey]uint),
	}
	createActiveTestDialog(t, dialoger)
	labels := mediatracker.MediaLabels{
		Carrier: "carrier", UAType: "ua", CallID: "call-1",
		SDPCodecs: map[uint8]string{0: "PCMU"}, ClockRates: map[uint8]uint32{0: 8000},
	}
	for _, endpoint := range []mediatracker.MediaEndpoint{
		{IP: "10.0.0.1", Port: 4000},
		{IP: "10.0.0.2", Port: 5000},
	} {
		e.mediaTracker.Register(endpoint.IP, endpoint.Port, labels)
		e.retainRTPEndpoint(endpoint.IP, endpoint.Port)
	}
	_, err := e.handleRTP(
		net.IPv4(10, 0, 0, 1), 4100, net.IPv4(10, 0, 0, 2), 5000, makeRTPPayload(1),
	)
	require.NoError(t, err)
	require.Len(t, e.rtpEndpointRefs, 3)
	e.storeInviteSDP("call-1", "", []byte(fasSdpHeld), "from-tag")

	require.NoError(t, e.handleInvite200OK(
		"carrier", "ua", "", "", fasInvite200OK("call-1", fasSdpHeld), true,
	))
	require.Empty(t, e.rtpEndpointRefs)
	_, ok := e.mediaTracker.Lookup("10.0.0.1", 4000)
	require.False(t, ok)
}

func TestInvite200OKRetransmitPreservesMediaRevision(t *testing.T) {
	dialoger := &mockDialoger{}
	e := &exporter{
		services:        services{metricser: &mockMetricser{}, dialoger: dialoger},
		mediaTracker:    mediatracker.NewTracker(rtpStreamTTL),
		rtpEndpointRefs: make(map[rtpEndpointKey]uint),
	}
	createActiveTestDialog(t, dialoger)
	labels := mediatracker.MediaLabels{CallID: "call-1"}
	for _, endpoint := range []mediatracker.MediaEndpoint{
		{IP: "10.0.0.1", Port: 4000},
		{IP: "10.0.0.2", Port: 5000},
	} {
		e.mediaTracker.Register(endpoint.IP, endpoint.Port, labels)
		e.retainRTPEndpoint(endpoint.IP, endpoint.Port)
	}

	require.NoError(t, e.handleInvite200OK(
		"carrier", "ua", "", "", fasInvite200OK("call-1", fasSdpNormal), true,
	))
	require.Equal(t, map[rtpEndpointKey]uint{
		{IP: 0x0A000001, Port: 4000}: 1,
		{IP: 0x0A000002, Port: 5000}: 1,
	}, e.rtpEndpointRefs)
	for _, endpoint := range []mediatracker.MediaEndpoint{
		{IP: "10.0.0.1", Port: 4000}, {IP: "10.0.0.2", Port: 5000},
	} {
		_, ok := e.mediaTracker.Lookup(endpoint.IP, endpoint.Port)
		require.True(t, ok)
	}
	_, err := e.handleRTP(
		net.IPv4(192, 0, 2, 1), 9000, net.IPv4(10, 0, 0, 1), 4000, makeRTPPayload(1),
	)
	require.NoError(t, err)
	_, err = e.handleRTP(
		net.IPv4(192, 0, 2, 2), 9002, net.IPv4(10, 0, 0, 2), 5000, makeRTPPayload(2),
	)
	require.NoError(t, err)
	require.Equal(t, 2, e.services.metricser.(*mockMetricser).rtpPacketsCalls)
}

// TestParseRawPacketRTPDetection verifies that parseRawPacket routes
// packets with RTP version-2 prefix byte to handleRTP (not SIP parsing).
func TestParseRawPacketRTPDetection(t *testing.T) {
	mm := &mockMetricser{}
	e := &exporter{
		services:       services{metricser: mm, dialoger: &mockDialoger{}},
		inviteTracker:  make(map[string]inviteEntry),
		inviteSDP:      make(map[inviteSDPKey]inviteSDPEntity),
		optionsTracker: make(map[string]optionsEntry),
		mediaTracker:   mediatracker.NewTracker(rtpStreamTTL),
	}
	e.mediaTracker.Register("10.0.0.1", 5004, mediatracker.MediaLabels{
		Carrier: "c", UAType: "u", CallID: "call-r",
		SDPCodecs:  map[uint8]string{0: "PCMU"},
		ClockRates: map[uint8]uint32{0: 8000},
	})

	// Build raw Ethernet/IPv4/UDP/RTP packet
	pkt := make([]byte, 54) // 14 eth + 20 ip + 8 udp + 12 rtp
	pkt[12] = 0x08          // IPv4
	pkt[13] = 0x00
	pkt[14] = 0x45 // IPv4, IHL=5
	pkt[23] = 17   // UDP
	pkt[26] = 10   // src IP 10.0.0.9
	pkt[30] = 10   // dst IP 10.0.0.1 (registered endpoint)
	pkt[31] = 0
	pkt[32] = 0
	pkt[33] = 1
	binary.BigEndian.PutUint16(pkt[34:36], 12345) // src port
	binary.BigEndian.PutUint16(pkt[36:38], 5004)  // dst port (RTP endpoint)
	// RTP header at offset 42
	rtpHdr := makeRTPPayloadSeq(0xBB, 1)
	copy(pkt[42:], rtpHdr)

	errType, err := e.parseRawPacket(pkt)
	require.NoError(t, err, "RTP packet must not produce parse error")
	require.Empty(t, errType)
	require.Equal(t, 1, e.mediaTracker.StreamCount(), "RTP must be observed via parseRawPacket")
}

// TestIsRTCPPayload verifies the RTCP/RTP disambiguation by payload-type byte.
// RTP and RTCP share V=2; the PT range is disjoint (RFC 5761). isRTCPPayload is
// called inside the V=2 branch of parseRawPacket, so it checks only PT + length.
func TestIsRTCPPayload(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
		want    bool
	}{
		{"SR (PT 200)", []byte{0x80, 200}, true},
		{"RR (PT 201)", []byte{0x80, 201}, true},
		{"APP (PT 204, upper bound)", []byte{0x80, 204}, true},
		{"below range (PT 199)", []byte{0x80, 199}, false},
		{"above range (PT 205)", []byte{0x80, 205}, false},
		{"RTP PCMU (PT 0)", []byte{0x80, 0}, false},
		{"RTP dynamic (PT 127)", []byte{0x80, 127}, false},
		{"single byte (no PT byte)", []byte{0x80}, false},
		{"empty", []byte{}, false},
		{"nil", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, isRTCPPayload(tt.payload))
		})
	}
}

func TestRTPMediaLegCache(t *testing.T) {
	m := &mockMetricser{}
	e := newFasTestExporter(m, time.Hour)
	e.observeInviteTransaction(dto.Packet{CallID: []byte("call"), From: dto.From{Tag: []byte("from-tag")}}, false)
	e.storeInviteSDP("call", "", []byte(fasSdpOffer), "from-tag")
	require.NoError(t, e.handleInvite200OK("a", "", "", "inbound", fasInvite200OK("call", fasSdpNormal), false))
	a, b := net.IPv4(10, 0, 0, 2), net.IPv4(10, 0, 0, 1)
	for _, seq := range []uint16{1, 2, 3} {
		e.pktTimestamp = time.Unix(1000, 0).Add(time.Duration(seq) * 20 * time.Millisecond)
		_, err := e.handleRTP(a, 5004, b, 5004, makeRTPPayloadSeqTimestamp(1, seq, uint32(seq)*160))
		require.NoError(t, err)
	}
	for _, seq := range []uint16{1, 3} {
		e.pktTimestamp = time.Unix(1000, 0).Add(time.Duration(seq) * 36 * time.Millisecond)
		_, err := e.handleRTP(b, 5004, a, 5004, makeRTPPayloadSeqTimestamp(1, seq, uint32(seq)*160))
		require.NoError(t, err)
	}
	require.Equal(t, 2, m.rtpBindCalls)
	require.Equal(t, "caller_to_callee", m.rtpBindLabels[0][5])
	require.Equal(t, "callee_to_caller", m.rtpBindLabels[1][5])
	require.Equal(t, 5, m.rtpPacketsCalls)
	require.Equal(t, uint64(1), m.rtpLossValue)
	streams := e.mediaTracker.Snapshot()
	require.Len(t, streams, 2)
	for _, stream := range streams {
		if stream.Leg == mediatracker.CallerToCallee {
			require.Zero(t, stream.JitterMs)
			require.InDelta(t, 4.4093, stream.MOS, 0.0001)
			continue
		}
		require.Equal(t, mediatracker.CalleeToCaller, stream.Leg)
		require.InDelta(t, 2, stream.JitterMs, 0.0001)
		require.Less(t, stream.MOS, 2.0)
	}
}

func TestRTPNegotiatedDirection(t *testing.T) {
	const (
		fwd      = mediatracker.CallerToCallee
		rev      = mediatracker.CalleeToCaller
		both     = fwd | rev
		send     = "a=sendonly\r\n"
		recv     = "a=recvonly\r\n"
		inactive = "a=inactive\r\n"
		extra    = "m=audio 5010 RTP/AVP 0\r\na=rtcp:5011\r\n"
		rejected = "m=audio 0 RTP/AVP 0\r\na=rtcp:6011\r\n"
	)
	observed := mediatracker.RTPDialogResult{MediaExpected: true, RTPObserved: true}
	oneWay := mediatracker.RTPDialogResult{MediaExpected: true, RTPObserved: true, OneWay: true}
	tests := []struct {
		name, offer, answer string
		forward, reverse    bool
		want                mediatracker.RTPDialogResult
		expected, seen      mediatracker.MediaLeg
	}{
		{"sendonly to recvonly", send, recv, true, false, observed, fwd, fwd},
		{"sendrecv missing reverse", "", "", true, false, oneWay, both, fwd},
		{"sendrecv missing forward", "", "", false, true, oneWay, both, rev},
		{"sendrecv both", "", "", true, true, observed, both, both},
		{"recvonly to sendonly", recv, send, false, true, observed, rev, rev},
		{"default to recvonly", "", recv, true, false, observed, fwd, fwd},
		{"default to sendonly", "", send, false, true, observed, rev, rev},
		{"unexpected reverse", send, recv, false, true, oneWay, fwd, 0},
		{"unexpected forward", recv, send, true, false, oneWay, rev, 0},
		{"both", send, recv, true, true, observed, fwd, fwd},
		{"missing", send, recv, false, false, mediatracker.RTPDialogResult{MediaExpected: true}, fwd, 0},
		{"no packets", "", "", false, false, mediatracker.RTPDialogResult{MediaExpected: true}, both, 0},
		{"inactive", "", inactive, false, false, mediatracker.RTPDialogResult{}, 0, 0},
		{"invalid answer", send, send, true, false, oneWay, 0, 0},
		{"multiple audio", send + extra, recv, true, false, oneWay, 0, 0},
		{"partial rejection forward", send + extra, recv + rejected, true, false, observed, fwd, fwd},
		{"partial rejection reverse", send + extra, recv + rejected, false, true, oneWay, fwd, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newSDPCSeqTestExporter()
			offer := inviteSDPMessage("call", "1", "", mediaSDP("10.0.0.1", 5004)+tt.offer)
			require.NoError(t, e.handleMessage("carrier", "", offer))
			answer := inviteSDPResponse("call", "1", mediaSDP("10.0.0.2", 5006)+tt.answer)
			require.NoError(t, e.handleMessage("carrier", "", answer))
			if tt.answer == recv+rejected {
				require.Equal(t, map[rtpEndpointKey]uint{
					{IP: 0x0A000001, Port: 5004}: 1, {IP: 0x0A000001, Port: 5005}: 1,
					{IP: 0x0A000002, Port: 5006}: 1, {IP: 0x0A000002, Port: 5007}: 1,
				}, e.rtpEndpointRefs)
			}
			a, b := net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2)
			if tt.forward {
				_, err := e.handleRTP(a, 5004, b, 5006, makeRTPPayload(1))
				require.NoError(t, err)
			}
			if tt.reverse {
				_, err := e.handleRTP(b, 5006, a, 5004, makeRTPPayload(2))
				require.NoError(t, err)
			}
			require.NoError(t, e.handleMessage("carrier", "", answer))
			result, _ := e.unregisterMedia("call", true)
			tt.want.ExpectedLegs, tt.want.ObservedLegs = tt.expected, tt.seen
			require.Equal(t, tt.want, result)
			require.Empty(t, e.rtpEndpointRefs)
		})
	}
}

func TestFASOfferAvailability(t *testing.T) {
	const (
		second = "m=audio 5006 RTP/AVP 0\r\n"
		fqdn   = "c=IN IP4 media.example.org\r\n"
	)
	reject := strings.Replace(fasSdpNormal, "5004", "0", 1) + second
	tests := []struct {
		name, offer, answer string
		port                uint16
		initial, callerFAS  int
	}{
		{"no offer", "", fasSdpNormal, 5004, 1, 0},
		{"both endpoints", fasSdpOffer, fasSdpNormal, 5004, 1, 1},
		{"offer only", fasSdpOffer, fasSdpNormal + fqdn, 5004, 1, 1},
		{"rejected then IPv4", fasSdpOffer + second, reject, 5006, 1, 1},
		{"rejected then FQDN", fasSdpOffer + second + fqdn, reject, 5006, 1, 1},
		{"FQDN", fasSdpOffer + fqdn, fasSdpNormal, 5004, 1, 1},
		{"invalid PT", strings.Replace(fasSdpOffer, "AVP 0", "AVP 0 256", 1), fasSdpNormal, 5004, 1, 1},
		{"IPv6", fasSdpOffer + "c=IN IP6 2001:db8::1\r\n", fasSdpNormal, 5004, 1, 1},
		{"range", strings.Replace(fasSdpOffer, "5004", "5004/2", 1), fasSdpNormal, 5004, 1, 1},
		{"neither endpoint", fasSdpOffer + fqdn, fasSdpNormal + fqdn, 5004, 0, 0},
	}
	caller, callee := net.IPv4(10, 0, 0, 2), net.IPv4(10, 0, 0, 1)
	for _, tt := range tests {
		invite := append(inviteMessage("call", "1", ""), []byte("Content-Length: 0\r\n\r\n")...)
		if tt.offer != "" {
			invite = inviteSDPMessage("call", "1", "", tt.offer)
		}
		for _, flow := range []struct {
			name     string
			src, dst net.IP
			wantFAS  int
		}{
			{"caller", caller, callee, tt.callerFAS},
			{"callee", callee, caller, 0},
		} {
			for _, path := range []string{"sweep", "bye"} {
				t.Run(tt.name+"/"+flow.name+"/"+path, func(t *testing.T) {
					mm := &mockMetricser{}
					e := newFasTestExporter(mm, time.Second)
					now := time.Unix(1000, 0)
					e.fasTracker.SetNow(func() time.Time { return now })
					require.NoError(t, e.handleMessage("carrier", "", invite))
					require.NoError(t, e.handleMessage("carrier", "", inviteSDPResponse("call", "1", tt.answer)))
					require.Equal(t, tt.initial, e.fasTracker.Size())
					_, err := e.handleRTP(flow.src, tt.port, flow.dst, tt.port, fasRTPPacket(1))
					require.NoError(t, err)
					require.Equal(t, tt.initial, e.fasTracker.Size())
					_, err = e.handleRTP(flow.src, tt.port, flow.dst, tt.port, fasRTPPacket(2))
					require.NoError(t, err)
					require.Equal(t, tt.initial, e.mediaTracker.StreamCount())
					require.Equal(t, flow.wantFAS, e.fasTracker.Size())
					now = now.Add(10 * time.Second)
					if path == "sweep" {
						e.fasTracker.sweep(mm)
						require.Equal(t, flow.wantFAS, mm.fasCalls)
					}
					require.NoError(t, e.handleMessage("carrier", "", makeBye200OK("call", "from-tag", "to-tag")))
					require.Equal(t, flow.wantFAS, mm.fasCalls)
					require.Zero(t, e.fasTracker.Size())
					require.Empty(t, e.fasTracker.offer)
					require.Empty(t, e.rtpEndpointRefs)
					require.Zero(t, e.mediaTracker.StreamCount())
				})
			}
		}
	}
}

func TestFASOfferAvailabilityReinvite(t *testing.T) {
	const fqdn = "c=IN IP4 media.example.org\r\n"
	for _, finish := range []string{"answer source", "offer destination", "inactive"} {
		t.Run(finish, func(t *testing.T) {
			mm := &mockMetricser{}
			e := newFasTestExporter(mm, time.Second)
			start := time.Unix(1000, 0)
			now := start
			e.fasTracker.SetNow(func() time.Time { return now })
			send := func(msg []byte) {
				t.Helper()
				require.NoError(t, e.handleMessage("carrier", "", msg))
			}
			revise := func(seq, offer, answer string) {
				t.Helper()
				send(inviteSDPMessage("call", seq, "to-tag", offer))
				send(inviteSDPResponse("call", seq, answer))
			}
			checkTimer := func() {
				t.Helper()
				entry := e.fasTracker.entries["call"]
				require.Equal(t, start, entry.createdAt)
				require.Equal(t, start.Add(fasByeFloor), entry.byeFloor)
				require.Equal(t, start.Add(time.Second+fasSRTPGrace), entry.deadline)
			}
			send(inviteSDPMessage("call", "1", "", fasSdpOffer))
			send(inviteSDPResponse("call", "1", fasSdpNormal))
			require.Equal(t, start.Add(time.Second), e.fasTracker.entries["call"].deadline)
			now = now.Add(500 * time.Millisecond)
			revise("2", fasSdpOffer+fqdn, fasSdpSRTP)
			send(inviteSDPResponse("call", "2", fasSdpSRTP))
			checkTimer()
			requireEndpoint(t, e, "10.0.0.2", 5004, false)
			require.Len(t, e.rtpEndpointRefs, 2)
			caller, callee := net.IPv4(10, 0, 0, 2), net.IPv4(10, 0, 0, 1)
			for _, seq := range []uint16{1, 2} {
				// NAT changed the only advertised source port. Neither endpoint matches.
				_, err := e.handleRTP(callee, 6000, caller, 5004, fasRTPPacket(seq))
				require.NoError(t, err)
			}
			require.Zero(t, e.mediaTracker.StreamCount())
			require.Equal(t, 1, e.fasTracker.Size())
			sendRTP := func(src, dst net.IP, seq uint16) {
				t.Helper()
				_, err := e.handleRTP(src, 5004, dst, 5004, fasRTPPacket(seq))
				require.NoError(t, err)
			}
			sendRTP(callee, caller, 1)
			sendRTP(callee, caller, 1)
			require.Equal(t, 1, e.fasTracker.Size())
			if finish == "answer source" {
				sendRTP(callee, caller, 2)
			} else {
				revise("3", fasSdpOffer+fqdn, fasSdpNormal+fqdn)
				checkTimer()
				require.Empty(t, e.rtpEndpointRefs)
				require.Contains(t, e.fasTracker.offer["call"], fasEndpoint{ip: 0x0A000001, port: 5004})
				require.True(t, e.fasTracker.entries["call"].answerOnly)
				revise("4", fasSdpOffer2, fasSdpNormal)
				checkTimer()
				caller = net.IPv4(10, 0, 0, 3)
				sendRTP(caller, callee, 1)
				sendRTP(caller, callee, 2)
				require.Equal(t, 1, e.fasTracker.Size())
				if finish == "inactive" {
					revise("5", fasSdpOffer2, fasSdpNormal+"a=inactive\r\n")
					require.Empty(t, e.rtpEndpointRefs)
				} else {
					sendRTP(callee, caller, 1)
					sendRTP(callee, caller, 2)
				}
			}
			require.Zero(t, e.fasTracker.Size())
			require.Empty(t, e.fasTracker.offer)
			revise("6", fasSdpOffer, fasSdpNormal)
			require.Len(t, e.rtpEndpointRefs, 4)
			require.Zero(t, e.fasTracker.Size())
			send(makeBye200OK("call", "from-tag", "to-tag"))
			require.Zero(t, mm.fasCalls)
			require.Empty(t, e.rtpEndpointRefs)
		})
	}
}

func TestRTPInactiveFAS(t *testing.T) {
	const sessionHold = "v=0\r\nc=IN IP4 10.0.0.1\r\na=inactive\r\nm=audio 5004 RTP/AVP 0\r\n"
	const (
		offerHold   = "v=0\r\nc=IN IP4 10.0.0.2\r\na=inactive\r\nm=audio 5004 RTP/AVP 0\r\n"
		second      = "m=audio 5006 RTP/AVP 8\r\n"
		rejected    = "m=audio 0 RTP/AVP 8\r\n"
		rejectFirst = "v=0\r\nc=IN IP4 10.0.0.1\r\nm=audio 0 RTP/AVP 0\r\n"
		idle        = fasSdpNormal + "a=inactive\r\n"
		fqdn        = "c=IN IP4 media.example.org\r\n"
		ipv6        = "c=IN IP6 ::\r\n"
		multi       = "m=audio 5010/2 RTP/AVP 8\r\n"
	)
	tests := []struct {
		name, offer, answer  string
		reinvite             bool
		wantFAS, wantMissing int
	}{
		{"both inactive", offerHold + second, sessionHold + second, true, 0, 0},
		{"inactive then rejected", offerHold + second, sessionHold + rejected, true, 0, 0},
		{"rejected on both sides", offerHold + rejected, sessionHold + rejected, true, 0, 0},
		{"rejected then inactive", fasSdpOffer + second, rejectFirst + second + "a=inactive\r\n", true, 0, 0},
		{"both rejected", fasSdpOffer + second, rejectFirst + rejected, true, 0, 0},
		{"omitted second", offerHold + second, sessionHold, true, 1, 0},
		{"rejected IPv4", fasSdpOffer + second, idle + rejected, true, 0, 0},
		{"separator space", fasSdpOffer + second, idle + "m=audio 0 RTP/AVP 8 96\r\n", true, 0, 0},
		{"separator VT", fasSdpOffer + second, idle + "m=audio 0 RTP/AVP 8\v96\r\n", true, 1, 1},
		{"separator FF", fasSdpOffer + second, idle + "m=audio 0 RTP/AVP 8\f96\r\n", true, 1, 1},
		{"separator NBSP", fasSdpOffer + second, idle + "m=audio 0 RTP/AVP 8\u00a096\r\n", true, 1, 1},
		{"rejected FQDN", fasSdpOffer + second, idle + rejected + fqdn, true, 0, 0},
		{"rejected IPv6", fasSdpOffer + second, idle + rejected + ipv6, true, 0, 0},
		{"omitted IPv4", fasSdpOffer + second, idle, true, 1, 1},
		{"omitted FQDN", fasSdpOffer + second + fqdn, idle, true, 1, 0},
		{"active FQDN", fasSdpOffer + second + fqdn, idle + second + fqdn, true, 1, 0},
		{"active IPv6", fasSdpOffer + second + ipv6, idle + second + ipv6, true, 1, 0},
		{"active port range", fasSdpOffer + multi, idle + multi, true, 1, 0},
		{"rejected port range", fasSdpOffer + multi, idle + rejected, true, 0, 0},
		{"inactive port range", fasSdpOffer + multi, idle + second + "a=inactive\r\n", true, 0, 0},
		{"overflow offer", fasSdpOffer + "m=audio 65534/3 RTP/AVP 8", idle + rejected, true, 1, 0},
		{"overflow answer", fasSdpOffer + second, idle + "m=audio 65534/3 RTP/AVP 8\r\na=inactive\r\n", true, 1, 1},
		{"invalid protocol", fasSdpOffer + second, idle + "m=audio 0 / 8", true, 1, 1},
		{"invalid format", fasSdpOffer + second, idle + "m=audio 0 RTP/AVP a=sendrecv", true, 1, 1},
		{"invalid payload type", fasSdpOffer + second, idle + "m=audio 0 RTP/AVP 256", true, 1, 1},
		{"truncated rejection", fasSdpOffer + second, idle + "m=audio 0", true, 1, 1},
		{"missing format", fasSdpOffer + second, idle + "m=audio 0 RTP/AVP", true, 1, 1},
		{"invalid port", fasSdpOffer, idle + "m=audio -1 RTP/AVP 8", true, 1, 0},
		{"invalid count", fasSdpOffer + "m=audio 5010/0 RTP/AVP 8", idle, true, 1, 0},
		{"initial FQDN", fasSdpOffer + fqdn, fasSdpNormal + fqdn, false, 0, 0},
		{"second remains active", fasSdpOffer + second, rejectFirst + second, true, 1, 1},
		{"initial hold", fasSdpOffer, sessionHold, false, 0, 0},
		{"inactive on zero address", fasSdpOffer, fasSdpHeld + "a=inactive\r\n", true, 0, 0},
		{"conflicting answer", fasSdpOffer, fasSdpNormal + "a=inactive\r\na=sendrecv\r\n", true, 1, 1},
		{"conflicting answer reversed", fasSdpOffer, fasSdpNormal + "a=sendrecv\r\na=inactive\r\n", true, 1, 1},
		{"zero offer media inactive", fasSdpHeld, fasSdpNormal + "a=inactive\r\n", true, 0, 0},
		{"zero offer session inactive", fasSdpHeld, sessionHold, true, 0, 0},
		{"zero offer active answer", fasSdpHeld, fasSdpNormal, true, 1, 1},
		{"hold clears pending", fasSdpOffer, sessionHold, true, 0, 0},
		{"override restores audio", fasSdpOffer, sessionHold + "a=sendrecv\r\n", false, 1, 1},
		{"active recvonly still tracked", fasSdpOffer, fasSdpNormal + "a=recvonly\r\n", false, 1, 1},
	}
	for _, tt := range tests {
		for _, path := range []string{"sweep", "bye"} {
			t.Run(tt.name+"/"+path, func(t *testing.T) {
				m := &mockMetricser{}
				e := newFasTestExporter(m, time.Second)
				start := time.Unix(1000, 0)
				e.fasTracker.SetNow(func() time.Time { return start })
				if tt.reinvite {
					e.storeInviteSDP("call", "", []byte(fasSdpOffer), "from-tag")
					initial := fasInvite200OK("call", fasSdpNormal)
					require.NoError(t, e.handleInvite200OK("a", "", "", "", initial, false))
					require.Equal(t, 1, e.fasTracker.Size())
					require.Len(t, e.rtpEndpointRefs, 4)
				}
				e.storeInviteSDP("call", "", []byte(tt.offer), "from-tag")
				answer := fasInvite200OK("call", tt.answer)
				require.NoError(t, e.handleInvite200OK("a", "", "", "", answer, tt.reinvite))
				require.Equal(t, tt.wantFAS, e.fasTracker.Size())
				for key := range e.rtpEndpointRefs {
					require.NotZero(t, key.IP)
				}
				switch {
				case tt.wantMissing == 0:
					require.Empty(t, e.rtpEndpointRefs)
				case tt.offer == fasSdpHeld, strings.HasPrefix(tt.answer, idle):
					require.Len(t, e.rtpEndpointRefs, 2)
				}
				e.fasTracker.SetNow(func() time.Time { return start.Add(10 * time.Second) })
				if path == "sweep" {
					e.fasTracker.sweep(m)
					require.Equal(t, tt.wantFAS, m.fasCalls)
				}
				require.NoError(t, e.handleBye200OK(answer, ""))
				require.Equal(t, tt.wantFAS, m.fasCalls)
				require.Equal(t, tt.wantMissing, m.missingRTPCalls)
				require.Zero(t, m.oneWayCalls)
				require.Zero(t, e.fasTracker.Size())
				require.Empty(t, e.rtpEndpointRefs)
			})
		}
	}
}

func TestRTPMidDialogStart(t *testing.T) {
	for _, tt := range []struct {
		name, tag string
		noOffer   bool
	}{
		{"with offer", ";tag=to-tag", false},
		{"without offer", ";tag=to-tag", true},
		{"spaced tag", "; tag = to-tag", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newFasTestExporter(&mockMetricser{}, time.Hour)
			for _, cseq := range []string{"8", "9"} {
				offer := inviteSDPMessage("call", cseq, "to-tag", mediaSDP("10.0.0.1", 5004))
				if tt.noOffer && cseq == "8" {
					offer = append(inviteMessage("call", cseq, "to-tag"), '\r', '\n')
				}
				if cseq == "8" {
					offer = bytes.Replace(offer, []byte(";tag=to-tag"), []byte(tt.tag), 1)
				}
				require.NoError(t, e.handleMessage("c", "", offer))
				answer := inviteSDPResponse("call", cseq, mediaSDP("10.0.0.2", 5006))
				require.NoError(t, e.handleMessage("c", "", answer))
				require.Equal(t, 1, e.services.dialoger.Size())
				_, err := e.handleRTP(net.IPv4(10, 0, 0, 1), 5004, net.IPv4(10, 0, 0, 2), 5006, makeRTPPayload(3))
				require.NoError(t, err)
				streams := e.mediaTracker.Snapshot()
				require.Len(t, streams, 1)
				require.Zero(t, streams[0].Leg, cseq)
			}
			result, _ := e.unregisterMedia("call", true)
			require.True(t, result.RTPObserved)
			require.Zero(t, result.ExpectedLegs)
			require.Zero(t, result.ObservedLegs)
		})
	}
}

type legOutcomeMetrics struct {
	mockMetricser

	missing []string
}

func (m *legOutcomeMetrics) RTPLegOutcome(_, _, _, _, leg string, observed bool) {
	if !observed {
		m.missing = append(m.missing, leg)
	}
}

func TestRTPForkBye(t *testing.T) {
	m := &legOutcomeMetrics{}
	e := newFasTestExporter(&m.mockMetricser, time.Hour)
	e.services.metricser = m
	send := func(msg []byte) {
		t.Helper()
		require.NoError(t, e.handleMessage("c", "", msg))
	}
	send(inviteSDPMessage("call", "1", "", mediaSDP("10.0.0.1", 5004)))
	send(inviteSDPResponse("call", "1", mediaSDP("10.0.0.2", 5006)))
	other := inviteSDPResponse("call", "1", mediaSDP("10.0.0.3", 5008))
	send(bytes.ReplaceAll(other, []byte("tag=to-tag"), []byte("tag=other")))
	send(makeBye200OK("call", "from-tag", "other"))
	require.Equal(t, 1, e.services.dialoger.Size())
	requireEndpoint(t, e, "10.0.0.2", 5006, true)
	requireEndpoint(t, e, "10.0.0.3", 5008, false)
	require.Equal(t, 1, e.fasTracker.Size())
	require.Empty(t, m.missing)
	require.NotContains(t, e.closedInviteCalls, "call")

	for range 2 {
		send(makeBye200OK("call", "from-tag", "to-tag"))
		require.Zero(t, e.services.dialoger.Size())
		requireEndpoint(t, e, "10.0.0.2", 5006, false)
		require.Zero(t, e.fasTracker.Size())
		require.ElementsMatch(t, []string{"caller_to_callee", "callee_to_caller"}, m.missing)
		require.Contains(t, e.closedInviteCalls, "call")
	}
}

func TestRTPReinviteDirection(t *testing.T) {
	const (
		fwd = mediatracker.CallerToCallee
		rev = mediatracker.CalleeToCaller
	)
	tests := []struct {
		name, initial, next string
		swap, wantOneWay    bool
		expected, seen      mediatracker.MediaLeg
	}{
		{"hold music", "", "a=recvonly\r\n", false, false, fwd, fwd},
		{"resume from hold", "a=inactive\r\n", "", false, true, fwd | rev, fwd},
		{"resume from music", "a=recvonly\r\n", "", false, true, fwd | rev, fwd},
		{"opposite initiator", "", "a=sendonly\r\n", true, false, fwd, fwd},
		{"opposite initiator wrong direction", "", "a=recvonly\r\n", true, true, rev, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFasTestExporter(&mockMetricser{}, time.Hour)
			e.storeInviteSDP("call", "", []byte(fasSdpOffer), "from-tag")
			initial := fasInvite200OK("call", fasSdpNormal+tt.initial)
			e.observeInviteTransaction(dto.Packet{CallID: initial.CallID, From: initial.From}, false)
			require.NoError(t, e.handleInvite200OK("a", "", "", "inbound", initial, false))
			offer, answer := fasSdpOffer, fasSdpNormal
			if tt.swap {
				offer, answer = answer, offer
			}
			next := fasInvite200OK("call", answer+tt.next)
			if tt.swap {
				next.From.Tag, next.To.Tag = next.To.Tag, next.From.Tag
			}
			e.storeInviteSDP("call", "", []byte(offer), string(next.From.Tag))
			require.NoError(t, e.handleInvite200OK("b", "", "", "outbound", next, true))
			require.Len(t, e.rtpEndpointRefs, 4)
			if tt.initial == "a=inactive\r\n" {
				require.Zero(t, e.fasTracker.Size())
			}
			_, err := e.handleRTP(net.IPv4(10, 0, 0, 2), 5004, net.IPv4(10, 0, 0, 1), 5004, makeRTPPayload(1))
			require.NoError(t, err)
			streams := e.mediaTracker.Snapshot()
			require.Len(t, streams, 1)
			require.Equal(t, fwd, streams[0].Leg)
			require.Equal(t, "inbound", streams[0].Direction)
			require.Equal(t, "a", streams[0].Carrier)
			// A retransmitted answer without a cached offer leaves the revision intact.
			require.NoError(t, e.handleInvite200OK("b", "", "", "outbound", next, true))
			id, err := normalizeDialogID(next.CallID, next.From.Tag, next.To.Tag)
			require.NoError(t, err)
			_, refreshed := e.services.dialoger.Refresh(id, time.Now().Add(-time.Second))
			require.True(t, refreshed)
			expired := e.cleanupExpiredDialogs()
			require.Len(t, expired, 1)
			want := mediatracker.RTPDialogResult{MediaExpected: true, RTPObserved: true, OneWay: tt.wantOneWay}
			want.ExpectedLegs, want.ObservedLegs = tt.expected, tt.seen
			require.Equal(t, want, expired[0].rtp)
			require.Empty(t, e.cleanupExpiredDialogs())
			require.Empty(t, e.rtpEndpointRefs)
			require.Zero(t, e.fasTracker.Size())
		})
	}
}
