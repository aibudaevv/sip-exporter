package exporter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aibudaevv/sip-exporter/internal/mediatracker"
	"github.com/aibudaevv/sip-exporter/internal/rtp"
)

type qualityMetricser struct {
	mockMetricser

	mos, variants, rFactor []qualitySample
}

type qualitySample struct {
	labels rtpMetricLabels
	values []float64
}

func (m *qualityMetricser) UpdateRTPMOS(carrier, ua, codec, country, direction, _ string, mos float64) {
	labels := rtpMetricLabels{0, carrier, ua, codec, country, direction}
	m.mos = append(m.mos, qualitySample{labels, []float64{mos}})
}

func (m *qualityMetricser) UpdateRTPMOSVariants(carrier, ua, codec, country, direction string, f1, f2, adapt float64) {
	labels := rtpMetricLabels{0, carrier, ua, codec, country, direction}
	m.variants = append(m.variants, qualitySample{labels, []float64{f1, f2, adapt}})
}

func (m *qualityMetricser) UpdateRTPRFactor(carrier, ua, codec, country, direction string, r float64) {
	labels := rtpMetricLabels{0, carrier, ua, codec, country, direction}
	m.rFactor = append(m.rFactor, qualitySample{labels, []float64{r}})
}

func TestUpdateRTPMetricsQuality(t *testing.T) {
	tests := []struct {
		name                  string
		jitter                time.Duration
		mos, f1, f2, adapt, r float64
	}{
		{"strict and default discard", 63 * time.Millisecond, 3.1791, 1.4010, 4.4093, 4.4093, 61.5333},
		{"generous buffer discards", 210 * time.Millisecond, 1.1030, 1.1030, 3.1791, 4.4093, 14.0333},
		{"adaptive discards", 525 * time.Millisecond, 1.1030, 1.1030, 1.1030, 3.1791, 14.0333},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &qualityMetricser{}
			tr := mediatracker.NewTracker(30 * time.Second)
			e := exporter{mediaTracker: tr, services: services{metricser: m}}
			tr.Register("10.0.0.1", 5004, mediatracker.MediaLabels{
				CallID: "test", Carrier: "carrier-a", UAType: "yealink", SourceCountry: "US", Direction: "inbound",
			})
			// RFC 3550 smoothing turns the first delay variation into jitter of |D|/16.
			start := time.Unix(1000, 0)
			for i, arrival := range []time.Time{start, start.Add(20*time.Millisecond + 16*tt.jitter)} {
				h := rtp.Header{
					Version: 2, SSRC: 1, PayloadType: 0, SequenceNumber: uint16(i + 1), Timestamp: uint32(i) * 160,
				}
				_, ok := tr.Observe("10.0.0.2", 5006, "10.0.0.1", 5004, h, arrival)
				require.True(t, ok)
			}

			e.updateRTPMetrics()

			check := func(samples []qualitySample, want ...float64) {
				t.Helper()
				require.Len(t, samples, 1)
				require.Equal(t, rtpMetricLabels{0, "carrier-a", "yealink", "PCMU", "US", "inbound"}, samples[0].labels)
				require.InDeltaSlice(t, want, samples[0].values, 0.0001)
			}
			check(m.mos, tt.mos)
			check(m.variants, tt.f1, tt.f2, tt.adapt)
			check(m.rFactor, tt.r)
		})
	}
}
