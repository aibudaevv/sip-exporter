package mediatracker

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/aibudaevv/sip-exporter/internal/rtp"
)

const benchStreams = 1000

// BenchmarkTracker_Observe_1000Streams measures per-packet ingestion cost
// across 1000 concurrent RTP streams (worst case for monitoring).
func BenchmarkTracker_Observe_1000Streams(b *testing.B) {
	tr := NewTracker(30 * time.Second)
	labels := MediaLabels{
		Carrier: "carrier-a", UAType: "yealink", CallID: "call",
		SDPCodecs:  map[uint8]string{0: "PCMU"},
		ClockRates: map[uint8]uint32{0: 8000},
	}
	// Precompute endpoints to isolate Observe cost (avoid fmt.Sprintf in the loop).
	ips := make([]string, benchStreams)
	for i := range benchStreams {
		ips[i] = fmt.Sprintf("10.0.%d.%d", i/256, i%256)
		tr.Register(ips[i], 5004, labels)
	}
	arrival := time.Unix(1000, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for n := range b.N {
		i := n % benchStreams
		h := rtp.Header{
			Version: 2, PayloadType: 0,
			SequenceNumber: uint16(n), Timestamp: uint32(n) * 160, SSRC: uint32(i),
		}
		_, _ = tr.Observe(ips[i], 5004, "0.0.0.0", 0, h, arrival.Add(time.Duration(n)*time.Millisecond))
	}
}

// BenchmarkTracker_Snapshot_1000Streams measures the periodic metrics-export cost.
func BenchmarkTracker_Snapshot_1000Streams(b *testing.B) {
	mixed := []string{"PCMU", "opus", "G722", "G723", "G726-32", "G728", "G729", "other"}
	for _, codec := range append(mixed, "PCMA", "G.729", "g729") {
		b.Run(codec, func(b *testing.B) {
			benchmarkSnapshot(b, []string{codec})
		})
	}
	b.Run("mixed", func(b *testing.B) {
		benchmarkSnapshot(b, mixed)
	})
}

func benchmarkSnapshot(b *testing.B, codecs []string) {
	tr := NewTracker(30 * time.Second)
	labels := MediaLabels{
		Carrier: "carrier-a", UAType: "yealink", CallID: "call",
		SDPCodecs: make(map[uint8]string, len(codecs)),
	}
	for i, codec := range codecs {
		labels.SDPCodecs[uint8(96+i)] = codec
	}
	arrival := time.Unix(1000, 0)
	for i := range benchStreams {
		ip := fmt.Sprintf("10.0.%d.%d", i/256, i%256)
		tr.Register(ip, 5004, labels)
		index := i % len(codecs)
		pt := uint8(96 + index)
		h := rtp.Header{Version: 2, PayloadType: pt, SequenceNumber: 1, Timestamp: 160, SSRC: uint32(i)}
		res, ok := tr.Observe(ip, 5004, "0.0.0.0", 0, h, arrival)
		if !ok || res.Codec != codecs[index] {
			b.Fatalf("stream %d: matched=%t, codec=%q, want %q", i, ok, res.Codec, codecs[index])
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = tr.Snapshot()
	}
}

func BenchmarkTrackerNegotiatedRTP(b *testing.B) {
	tr := NewTracker(30 * time.Second)
	sender, receiver := sampleLabels("call"), sampleLabels("call")
	sender.Role, receiver.Role = RoleSender, RoleReceiver
	sender.ReceiveLeg, receiver.ReceiveLeg = CalleeToCaller, CallerToCallee
	tr.Register("10.0.0.1", 5004, sender)
	tr.Register("10.0.0.2", 5006, receiver)
	start := time.Unix(1000, 0)
	h := newHeader(1, 160)
	tr.Observe("10.0.0.1", 5004, "10.0.0.2", 5006, h, start)
	b.ReportAllocs()
	for b.Loop() {
		h.SequenceNumber++
		h.Timestamp += 160
		start = start.Add(20 * time.Millisecond)
		tr.Observe("10.0.0.1", 5004, "10.0.0.2", 5006, h, start)
	}
}

func BenchmarkTrackerOwnershipChanges(b *testing.B) {
	for _, tt := range []struct{ name, target string }{{"unique", "10.0.0.4"}, {"shared", "10.0.0.3"}} {
		b.Run(tt.name, func(b *testing.B) {
			const n = benchStreams
			tr := NewTracker(time.Minute)
			a, z := [4]byte{10, 0, 0, 1}, [4]byte{10, 0, 0, 2}
			h := newHeader(1, 160)
			now := time.Unix(1, 0)
			for i := range n {
				id := strconv.Itoa(i)
				tr.Register("10.0.0.1", uint16(4000+i), MediaLabels{CallID: id, Role: RoleSender})
				tr.Register("10.0.0.2", uint16(6000+i), MediaLabels{CallID: id, Role: RoleReceiver})
				tr.ObserveIPv4(a, uint16(4000+i), z, uint16(6000+i), h, now)
				tr.Register("10.0.0.3", uint16(8000+i), MediaLabels{CallID: "existing"})
			}
			i := 0
			j := 0
			b.ReportAllocs()
			for b.Loop() {
				if i == 0 {
					if j == n {
						tr.Replace("other")
						j = 0
					}
					tr.Register(tt.target, uint16(8000+j), MediaLabels{CallID: "other"})
					j++
					h.SequenceNumber++
					h.Timestamp += 160
					now = now.Add(20 * time.Millisecond)
				}
				if _, ok := tr.ObserveIPv4(a, uint16(4000+i), z, uint16(6000+i), h, now); !ok {
					b.Fatal("no match")
				}
				i = (i + 1) % n
			}
		})
	}
}
