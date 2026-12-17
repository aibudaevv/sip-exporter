package mediatracker

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aibudaevv/sip-exporter/internal/rtp"
	"github.com/aibudaevv/sip-exporter/internal/sdp"
)

func TestCodecParamsAliases(t *testing.T) {
	tests := []struct {
		names []string
		want  CodecParams
	}{
		{[]string{"PCMU", "pcmu", "PCMA", "PcMa", "pcma", "opus", "OPUS", "oPuS"}, CodecParams{Ie: 0, Bpl: 10}},
		{[]string{"G.722", "G722", "g.722", "g722"}, CodecParams{Ie: 0, Bpl: 10}},
		{[]string{"G.726-32", "G726-32", "g.726-32", "g726-32"}, CodecParams{Ie: 7, Bpl: 19}},
		{[]string{"G.723", "G723", "g.723", "g723"}, CodecParams{Ie: 15, Bpl: 19}},
		{[]string{"G.723.1", "G723.1", "g.723.1", "g723.1"}, CodecParams{Ie: 15, Bpl: 19}},
		{[]string{"G.728", "G728", "g.728", "g728", "G.729", "G729", "g.729", "g729"}, CodecParams{Ie: 11, Bpl: 19}},
		{[]string{"other", "G722.1", "G729D", "G726-24", "G723.10", "G..729"}, CodecParams{Ie: 10, Bpl: 10}},
		{[]string{"", "G", "g.", "729", "X729", "PCM", "PCMU2", "opus1"}, CodecParams{Ie: 10, Bpl: 10}},
	}
	for _, tt := range tests {
		for _, name := range tt.names {
			t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
				require.Equal(t, tt.want, codecParams(name))
				allocs := testing.AllocsPerRun(100, func() {
					_ = codecParams(name)
				})
				require.Zero(t, allocs)
			})
		}
	}
}

func TestSnapshotSDPCodecQuality(t *testing.T) {
	tests := []struct {
		pt             uint8
		rtpmap, label  string
		wantR, wantMOS float64
	}{
		{18, "", "G.729", 70.7455, 3.6318},
		{18, "G729", "G729", 70.7455, 3.6318},
		{96, "g729", "g729", 70.7455, 3.6318},
		{9, "", "G.722", 71.2769, 3.6563},
		{9, "G722", "G722", 71.2769, 3.6563},
		{97, "g.722", "g.722", 71.2769, 3.6563},
		{8, "PcMa", "PcMa", 71.2769, 3.6563},
		{4, "g723.1", "g723.1", 67.2909, 3.4675},
		{99, "g.726-32", "g.726-32", 74.2, 3.7873},
		{15, "g728", "g728", 70.7455, 3.6318},
		{18, "G729D", "G729D", 63.5846, 3.2836},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("PT%d_%s", tt.pt, tt.label), func(t *testing.T) {
			body := fmt.Sprintf("v=0\r\nc=IN IP4 10.0.0.1\r\nm=audio 5004 RTP/AVP %d\r\n", tt.pt)
			if tt.rtpmap != "" {
				body += fmt.Sprintf("a=rtpmap:%d %s/8000\r\n", tt.pt, tt.rtpmap)
			}
			media := sdp.Parse([]byte(body))
			require.Len(t, media, 1)
			m := media[0]
			tr := NewTracker(30 * time.Second)
			tr.Register(m.IP, m.Port, MediaLabels{CallID: "test", SDPCodecs: m.Codecs, ClockRates: m.ClockRates})
			start := time.Unix(1000, 0)
			for seq := uint16(1); seq <= 100; seq++ {
				if seq%30 == 0 {
					continue // 3% loss, preserving the 20 ms clock across gaps.
				}
				h := rtp.Header{
					Version: 2, SSRC: 1, PayloadType: tt.pt, SequenceNumber: seq, Timestamp: uint32(seq) * 160,
				}
				arrival := start.Add(time.Duration(seq) * 20 * time.Millisecond)
				_, ok := tr.Observe("10.0.0.2", 5006, m.IP, m.Port, h, arrival)
				require.True(t, ok)
			}
			stats := tr.Snapshot()
			require.Len(t, stats, 1)
			s := stats[0]
			require.Equal(t, tt.label, s.Codec)
			require.Equal(t, uint64(3), s.PacketsLost)
			require.Zero(t, s.JitterMs)
			require.InDelta(t, tt.wantR, s.RFactor, 0.0001)
			for _, mos := range []float64{s.MOS, s.MOSF1, s.MOSF2, s.MOSAdaptive} {
				require.InDelta(t, tt.wantMOS, mos, 0.0001)
			}
		})
	}
}

func TestMOSFromR(t *testing.T) {
	require.InDelta(t, 1.0, mosFromR(-10), 0.0001) // R<0 → 1.0
	require.InDelta(t, 1.0, mosFromR(0), 0.0001)   // R=0 → 1.0
	require.InDelta(t, 1.0, mosFromR(5), 0.0001)   // polynomial dips below 1 for small positive R
	require.InDelta(t, 4.5, mosFromR(100), 0.0001) // R=100 → 4.5
	require.InDelta(t, 4.5, mosFromR(150), 0.0001) // R>100 → 4.5
	// mid-range is within [1,4.5]
	mid := mosFromR(50)
	require.True(t, mid > 1.0 && mid < 4.5)
}

func TestPacketLossQuality(t *testing.T) {
	// G.107 (06/2015), equations 7-29 and B-4, with R0=93.2, BurstR=1
	// and the exporter's assumed Ie/Bpl values. Loss inputs are fractions.
	tests := []struct {
		name, codec          string
		loss, wantR, wantMOS float64
	}{
		{"clean", "PCMU", 0, 93.2, 4.4093},
		{"one percent", "PCMU", 0.01, 84.5636, 4.1842},
		{"three percent", "PCMU", 0.03, 71.2769, 3.6563},
		{"five percent", "PCMU", 0.05, 61.5333, 3.1791},
		{"ten percent", "PCMU", 0.10, 45.7, 2.3511},
		{"twenty percent", "PCMU", 0.20, 29.8667, 1.6035},
		{"G.726-32", "G.726-32", 0.05, 67.8667, 3.4954},
		{"G.723", "G.723", 0.10, 50.6138, 2.6072},
		{"G.729", "G.729", 0.05, 64.7, 3.3396},
		{"unknown", "other", 0.05, 54.8667, 2.8314},
		{"unknown at full loss", "other", 1, 5.9273, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.InDelta(t, tt.wantR, ComputeRFactor(tt.codec, tt.loss, 0), 0.0001)
			require.InDelta(t, tt.wantMOS, ComputeMOS(tt.codec, tt.loss, 0), 0.0001)
		})
	}
}

func TestMOSLossMonotonicity(t *testing.T) {
	for _, codec := range []string{"PCMU", "PCMA", "G.722", "opus", "G.726-32", "G.723", "G.728", "G.729", "other"} {
		t.Run(codec, func(t *testing.T) {
			previous := 4.5
			for percent := range 101 {
				mos := ComputeMOS(codec, float64(percent)/100, 0)
				require.GreaterOrEqual(t, mos, 1.0, "loss %d%%", percent)
				require.LessOrEqual(t, mos, previous, "loss %d%%", percent)
				previous = mos
			}
		})
	}
}

func TestMOSJitterBufferThresholds(t *testing.T) {
	tests := []struct {
		name     string
		bufferMs float64
		compute  func(string, float64, float64) float64
	}{
		{"strict", 50, ComputeMOSF1},
		{"default", 60, ComputeMOS},
		{"generous", 200, ComputeMOSF2},
		{"adaptive", 500, ComputeMOSAdaptive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.InDelta(t, 4.4093, tt.compute("PCMU", 0, tt.bufferMs-1), 0.0001)
			require.InDelta(t, 4.4093, tt.compute("PCMU", 0, tt.bufferMs), 0.0001)
			// A 5% buffer overrun adds 5 percentage points of effective loss.
			require.InDelta(t, 3.1791, tt.compute("PCMU", 0, tt.bufferMs*1.05), 0.0001)
			require.InDelta(t, 2.3511, tt.compute("PCMU", 0.05, tt.bufferMs*1.05), 0.0001)
		})
	}
}

func TestComputeMOSPCMUHighJitterReducesMOS(t *testing.T) {
	// jitter 150ms > JB 60ms → discard rate capped at 0.5 → effective loss 0.5
	mos := ComputeMOS("PCMU", 0, 150)
	require.Less(t, mos, 3.0, "high jitter must degrade MOS significantly")
	require.InDelta(t, 1.1030, mos, 0.0001)
}

func TestComputeMOSPCMULowJitterNoDiscard(t *testing.T) {
	// jitter below JB threshold (60ms) → no extra discard
	mos := ComputeMOS("PCMU", 0, 30)
	clean := ComputeMOS("PCMU", 0, 0)
	require.InDelta(t, clean, mos, 0.0001)
}

func TestComputeMOSG729LowerThanPCMU(t *testing.T) {
	pcmu := ComputeMOS("PCMU", 0, 0)
	g729 := ComputeMOS("G.729", 0, 0)
	require.Less(t, g729, pcmu, "G.729 must score lower than G.711")
}

func TestComputeMOSUnknownCodec(t *testing.T) {
	mos := ComputeMOS("other", 0, 0)
	require.True(t, mos >= 1.0 && mos <= 4.5)
	pcmu := ComputeMOS("PCMU", 0, 0)
	require.Less(t, mos, pcmu, "unknown codec (default Ie=10) must score lower than G.711")
}

func TestComputeMOSLossClampedNegative(t *testing.T) {
	// negative loss treated as 0 (no NaN / nonsense)
	mos := ComputeMOS("PCMU", -0.5, 0)
	require.False(t, math.IsNaN(mos))
	require.InDelta(t, ComputeMOS("PCMU", 0, 0), mos, 0.0001)
}

func TestJitterDiscardRateUncappedRegion(t *testing.T) {
	// jitter 75ms → (75-60)/60 = 0.25 — within uncapped region (0 < r < 0.5)
	r := jitterDiscardRate(75, jbMsDefault)
	require.InDelta(t, 0.25, r, 0.001)
	// jitter exactly at JB threshold → 0
	require.InDelta(t, 0.0, jitterDiscardRate(60, jbMsDefault), 0.0001)
	// jitter above cap → capped at 0.5
	require.InDelta(t, 0.5, jitterDiscardRate(150, jbMsDefault), 0.0001)
}

func TestComputeMOSG726LowerThanPCMU(t *testing.T) {
	pcmu := ComputeMOS("PCMU", 0, 0)
	g726 := ComputeMOS("G.726-32", 0, 0)
	require.Less(t, g726, pcmu, "G.726-32 (Ie=7) must score lower than G.711 (Ie=0)")
}

func TestComputeMOSG723LowerThanG726(t *testing.T) {
	g726 := ComputeMOS("G.726-32", 0, 0)
	g723 := ComputeMOS("G.723", 0, 0)
	require.Less(t, g723, g726, "G.723 (Ie=15) must score lower than G.726 (Ie=7)")
}

func TestComputeMOSHighLossClampsEffLoss(t *testing.T) {
	// loss=0.6 + jitter-discard=0.5 → effLoss=1.1 → clamped to 1.0
	require.InDelta(t, 1.0023, ComputeMOS("PCMU", 0.6, 150), 0.0001)
	require.InDelta(t, 1.0023, ComputeMOS("PCMU", 1.1, 0), 0.0001)
}

func TestComputeRFactorPCMUClean(t *testing.T) {
	r := ComputeRFactor("PCMU", 0, 0)
	require.InDelta(t, 93.2, r, 0.01)
}

func TestComputeRFactorLossReducesR(t *testing.T) {
	clean := ComputeRFactor("PCMU", 0, 0)
	degraded := ComputeRFactor("PCMU", 0.05, 0)
	require.Less(t, degraded, clean)
}

func TestComputeRFactorHighLossClamped(t *testing.T) {
	r := ComputeRFactor("PCMU", 0.6, 150)
	require.GreaterOrEqual(t, r, 0.0)
	require.LessOrEqual(t, r, 100.0)
}

func TestComputeRFactorMOSConsistency(t *testing.T) {
	// MOS computed from ComputeMOS must match mosFromR(ComputeRFactor)
	r := ComputeRFactor("PCMU", 0.05, 30)
	mos := ComputeMOS("PCMU", 0.05, 30)
	require.InDelta(t, mos, mosFromR(r), 0.0001)
}

func TestJitterDiscardRateParameterized(t *testing.T) {
	// jbMs=50: jitter 75ms → (75-50)/50 = 0.5 (at cap)
	require.InDelta(t, 0.5, jitterDiscardRate(75, 50), 0.001)
	// jbMs=200: jitter 75ms ≤ 200 → 0 discard
	require.InDelta(t, 0.0, jitterDiscardRate(75, 200), 0.0001)
	// jbMs=500: jitter 300ms ≤ 500 → 0 discard
	require.InDelta(t, 0.0, jitterDiscardRate(300, 500), 0.0001)
	// jbMs=500: jitter 750ms → (750-500)/500 = 0.5 (at cap)
	require.InDelta(t, 0.5, jitterDiscardRate(750, 500), 0.001)
}

func TestComputeMOSF1StricterJBLowerMOS(t *testing.T) {
	// F1 jbMs=50 is stricter than default 60 → more discard → lower MOS
	// jitter=70ms: F1 discard=(70-50)/50=0.4, default=(70-60)/60≈0.167
	base := ComputeMOS("PCMU", 0, 70)
	f1 := ComputeMOSF1("PCMU", 0, 70)
	require.Less(t, f1, base, "F1 (jb=50) must degrade more than default (jb=60) under jitter")
}

func TestComputeMOSF2GenerousJBHigherMOS(t *testing.T) {
	// F2 jbMs=200 absorbs more jitter → higher MOS than default
	base := ComputeMOS("PCMU", 0, 150)
	f2 := ComputeMOSF2("PCMU", 0, 150)
	require.Greater(t, f2, base, "F2 (jb=200) must degrade less than default (jb=60) under jitter")
}

func TestComputeMOSAdaptiveMostGenerousJB(t *testing.T) {
	// Adaptive jbMs=500 absorbs most jitter → highest MOS
	f2 := ComputeMOSF2("PCMU", 0, 150)
	adapt := ComputeMOSAdaptive("PCMU", 0, 150)
	require.GreaterOrEqual(t, adapt, f2, "Adaptive (jb=500) must be ≥ F2 (jb=200)")
}

func TestComputeMOSF1NoJitterSameAsDefault(t *testing.T) {
	// Without jitter, jbMs doesn't matter → all variants equal
	clean := ComputeMOS("PCMU", 0, 0)
	require.InDelta(t, clean, ComputeMOSF1("PCMU", 0, 0), 0.0001)
	require.InDelta(t, clean, ComputeMOSF2("PCMU", 0, 0), 0.0001)
	require.InDelta(t, clean, ComputeMOSAdaptive("PCMU", 0, 0), 0.0001)
}
