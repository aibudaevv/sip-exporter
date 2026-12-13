package mediatracker

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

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
