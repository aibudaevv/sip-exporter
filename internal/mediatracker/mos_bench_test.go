package mediatracker

import "testing"

func BenchmarkCodecParams(b *testing.B) {
	for _, codec := range []string{
		"PCMU", "PCMA", "pcmu", "PcMa", "opus", "OPUS",
		"G.722", "G722", "g722", "G.723", "G723", "G723.1", "G.723.1",
		"G.726-32", "G726-32", "G.728", "G728", "G.729", "G729", "g729",
		"other", "G729D", "G722.1", "G726-24",
	} {
		b.Run(codec, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = codecParams(codec)
			}
		})
	}
}
