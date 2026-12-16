package service

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"

	"github.com/aibudaevv/sip-exporter/internal/mediatracker"
	"github.com/aibudaevv/sip-exporter/internal/rtp"
)

func (m *metrics) rtpCounter(cv *prometheus.CounterVec, carrier, uaType, codec string, leg ...string) float64 {
	if cv == nil {
		return 0
	}
	var d dto.Metric
	if err := cv.WithLabelValues(append([]string{carrier, uaType, codec, "", ""}, leg...)...).Write(&d); err != nil {
		return 0
	}
	return d.GetCounter().GetValue()
}

func (m *metrics) rtpHist(hv *prometheus.HistogramVec, carrier, uaType, codec string, leg ...string) (float64, uint64) {
	if hv == nil {
		return 0, 0
	}
	hist, ok := hv.WithLabelValues(append([]string{carrier, uaType, codec, "", ""}, leg...)...).(prometheus.Histogram)
	if !ok {
		return 0, 0
	}
	var d dto.Metric
	if err := hist.Write(&d); err != nil {
		return 0, 0
	}
	h := d.GetHistogram()
	return h.GetSampleSum(), h.GetSampleCount()
}

func (m *metrics) rtpGauge(gv *prometheus.GaugeVec, carrier, uaType, codec string) float64 {
	if gv == nil {
		return 0
	}
	var d dto.Metric
	if err := gv.WithLabelValues(carrier, uaType, codec, "", "").Write(&d); err != nil {
		return 0
	}
	return d.GetGauge().GetValue()
}

func requireRTPMetric(
	t *testing.T,
	families []*dto.MetricFamily,
	name string,
	labels map[string]string,
) *dto.Metric {
	t.Helper()
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			if len(metric.GetLabel()) != len(labels) {
				continue
			}
			matches := true
			for _, pair := range metric.GetLabel() {
				want, ok := labels[pair.GetName()]
				if !ok || want != pair.GetValue() {
					matches = false
					break
				}
			}
			if matches {
				return metric
			}
		}
	}
	t.Fatalf("metric %q with labels %v not found", name, labels)
	return nil
}

func metricFamilyNames(families []*dto.MetricFamily) map[string]struct{} {
	names := make(map[string]struct{}, len(families))
	for _, family := range families {
		names[family.GetName()] = struct{}{}
	}
	return names
}

func TestRTPMetricserIsolatesEveryLabel(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := newMetricserWithRegistry(reg)
	tests := []struct {
		name    string
		labels  [5]string
		packets int
		pdv     float64
	}{
		{name: "base", labels: [5]string{"carrier-a", "yealink", "PCMU", "US", "inbound"}, packets: 1, pdv: 11},
		{name: "carrier", labels: [5]string{"carrier-b", "yealink", "PCMU", "US", "inbound"}, packets: 2, pdv: 22},
		{name: "ua type", labels: [5]string{"carrier-a", "cisco", "PCMU", "US", "inbound"}, packets: 3, pdv: 33},
		{name: "codec", labels: [5]string{"carrier-a", "yealink", "PCMA", "US", "inbound"}, packets: 4, pdv: 44},
		{
			name: "source country", labels: [5]string{"carrier-a", "yealink", "PCMU", "DE", "inbound"},
			packets: 5, pdv: 55,
		},
		{name: "direction", labels: [5]string{"carrier-a", "yealink", "PCMU", "US", "outbound"}, packets: 6, pdv: 66},
	}

	for _, tt := range tests {
		handle := m.BindRTPMetrics(tt.labels[0], tt.labels[1], tt.labels[2], tt.labels[3], tt.labels[4], "unknown")
		for range tt.packets {
			handle.UpdateRTPPackets()
		}
		handle.UpdateRTPPDV(tt.pdv)
	}

	families, err := reg.Gather()
	require.NoError(t, err)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			labels := map[string]string{
				"carrier": tt.labels[0], "ua_type": tt.labels[1], "codec": tt.labels[2],
				"source_country": tt.labels[3], "direction": tt.labels[4],
			}
			labels["media_leg"] = "unknown"
			counter := requireRTPMetric(t, families, "sip_exporter_rtp_packets_total", labels)
			delete(labels, "media_leg")
			require.InDelta(t, float64(tt.packets), counter.GetCounter().GetValue(), 0.001)
			histogram := requireRTPMetric(t, families, "sip_exporter_rtp_pdv_milliseconds", labels)
			require.Equal(t, uint64(1), histogram.GetHistogram().GetSampleCount())
			require.InDelta(t, tt.pdv, histogram.GetHistogram().GetSampleSum(), 0.001)
		})
	}
}

func TestRTPMetricserRepeatedBindReusesExistingFamilies(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := newMetricserWithRegistry(reg)
	labels := [5]string{"carrier-a", "yealink", "PCMU", "US", "inbound"}
	m.UpdateRTPPackets(labels[0], labels[1], labels[2], labels[3], labels[4], "unknown")
	m.UpdateRTPPDV(labels[0], labels[1], labels[2], labels[3], labels[4], 10)
	first := m.BindRTPMetrics(labels[0], labels[1], labels[2], labels[3], labels[4], "unknown")
	before, err := reg.Gather()
	require.NoError(t, err)

	m.UpdateRTPLoss(labels[0], labels[1], labels[2], labels[3], labels[4], "unknown", 3)
	second := m.BindRTPMetrics(labels[0], labels[1], labels[2], labels[3], labels[4], "unknown")
	first.UpdateRTPPackets()
	first.UpdateRTPPDV(20)
	second.UpdateRTPPackets()
	second.UpdateRTPPDV(30)

	after, err := reg.Gather()
	require.NoError(t, err)
	require.Equal(t, metricFamilyNames(before), metricFamilyNames(after))
	wantLabels := map[string]string{
		"carrier": labels[0], "ua_type": labels[1], "codec": labels[2],
		"source_country": labels[3], "direction": labels[4],
	}
	wantLabels["media_leg"] = "unknown"
	const lost = "sip_exporter_rtp_packets_lost_total"
	require.Zero(t, requireRTPMetric(t, before, lost, wantLabels).GetCounter().GetValue())
	require.InDelta(t, 3.0, requireRTPMetric(t, after, lost, wantLabels).GetCounter().GetValue(), 0.001)
	counter := requireRTPMetric(t, after, "sip_exporter_rtp_packets_total", wantLabels)
	delete(wantLabels, "media_leg")
	require.InDelta(t, 3.0, counter.GetCounter().GetValue(), 0.001)
	histogram := requireRTPMetric(t, after, "sip_exporter_rtp_pdv_milliseconds", wantLabels)
	require.Equal(t, uint64(3), histogram.GetHistogram().GetSampleCount())
	require.InDelta(t, 60.0, histogram.GetHistogram().GetSampleSum(), 0.001)
}

func TestRTPLegOutcomes(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := newMetricserWithRegistry(reg)
	const forward, reverse = "caller_to_callee", "callee_to_caller"
	initLegs := func() {
		for _, leg := range []string{forward, reverse} {
			m.InitRTPLegOutcomes("carrier-a", "phone", "US", "outbound", leg)
		}
	}
	check := func(want float64) {
		t.Helper()
		families, err := reg.Gather()
		require.NoError(t, err)
		for leg, outcome := range map[string]string{forward: "observed", reverse: "missing"} {
			for _, result := range []string{"observed", "missing"} {
				sample := requireRTPMetric(t, families, "sip_exporter_rtp_leg_outcomes_total", map[string]string{
					"carrier": "carrier-a", "ua_type": "phone", "source_country": "US", "direction": "outbound",
					"media_leg": leg, "result": result,
				})
				if result == outcome {
					require.InDelta(t, want, sample.GetCounter().GetValue(), 0.001)
				} else {
					require.Zero(t, sample.GetCounter().GetValue())
				}
			}
		}
	}
	initLegs()
	check(0)
	m.RTPLegOutcome("carrier-a", "phone", "US", "outbound", forward, true)
	m.RTPLegOutcome("carrier-a", "phone", "US", "outbound", reverse, false)
	initLegs()
	check(1)
}

func TestRTPPacketsAndLoss(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.UpdateRTPPackets("carrier-a", "yealink", "PCMU", "", "", "unknown")
	m.UpdateRTPPackets("carrier-a", "yealink", "PCMU", "", "", "unknown")
	m.UpdateRTPLoss("carrier-a", "yealink", "PCMU", "", "", "unknown", 3)

	require.InDelta(t, 2.0, m.rtpCounter(m.rtpPackets, "carrier-a", "yealink", "PCMU", "unknown"), 0.01)
	require.InDelta(t, 3.0, m.rtpCounter(m.rtpLost, "carrier-a", "yealink", "PCMU", "unknown"), 0.01)

	// zero loss is a no-op (no Add(0))
	m.UpdateRTPLoss("carrier-a", "yealink", "PCMU", "", "", "unknown", 0)
	require.InDelta(t, 3.0, m.rtpCounter(m.rtpLost, "carrier-a", "yealink", "PCMU", "unknown"), 0.01)
}

func TestRTPDuplicates(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.UpdateRTPDuplicates("carrier-a", "yealink", "PCMU", "", "")
	m.UpdateRTPDuplicates("carrier-a", "yealink", "PCMU", "", "")

	require.InDelta(t, 2.0, m.rtpCounter(m.rtpDuplicate, "carrier-a", "yealink", "PCMU"), 0.01)

	// distinct label set → separate counter
	m.UpdateRTPDuplicates("carrier-b", "cisco", "G.729", "", "")
	require.InDelta(t, 1.0, m.rtpCounter(m.rtpDuplicate, "carrier-b", "cisco", "G.729"), 0.01)
}

func TestRTPOutOfOrder(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.UpdateRTPOutOfOrder("carrier-a", "yealink", "PCMU", "", "")
	m.UpdateRTPOutOfOrder("carrier-a", "yealink", "PCMU", "", "")
	m.UpdateRTPOutOfOrder("carrier-a", "yealink", "PCMU", "", "")

	require.InDelta(t, 3.0, m.rtpCounter(m.rtpOutOfOrder, "carrier-a", "yealink", "PCMU"), 0.01)

	// distinct label set → separate counter
	m.UpdateRTPOutOfOrder("carrier-b", "cisco", "G.729", "", "")
	require.InDelta(t, 1.0, m.rtpCounter(m.rtpOutOfOrder, "carrier-b", "cisco", "G.729"), 0.01)
}

func TestRTPQualityWithFivePercentLoss(t *testing.T) {
	tracker := mediatracker.NewTracker(30 * time.Second)
	tracker.Register("10.0.0.1", 5004, mediatracker.MediaLabels{
		CallID: "loss", Carrier: "carrier-a", UAType: "yealink", SourceCountry: "US", Direction: "inbound",
	})
	start := time.Unix(1000, 0)
	for seq := uint16(1); seq <= 100; seq++ {
		if seq%20 == 10 {
			continue // Drop five packets, preserving the 20 ms clock across each gap.
		}
		h := rtp.Header{Version: 2, SSRC: 1, PayloadType: 0, SequenceNumber: seq, Timestamp: uint32(seq) * 160}
		arrival := start.Add(time.Duration(seq) * 20 * time.Millisecond)
		_, ok := tracker.Observe("10.0.0.2", 5006, "10.0.0.1", 5004, h, arrival)
		require.True(t, ok)
	}
	stats := tracker.Snapshot()
	require.Len(t, stats, 1)
	s := stats[0]
	require.Equal(t, uint64(95), s.PacketsTotal)
	require.Equal(t, uint64(5), s.PacketsLost)
	require.Zero(t, s.JitterMs)

	reg := prometheus.NewRegistry()
	m := newMetricserWithRegistry(reg)
	m.UpdateRTPMOS(s.Carrier, s.UAType, s.Codec, s.SourceCountry, s.Direction, s.Leg.String(), s.MOS)
	m.UpdateRTPMOSVariants(s.Carrier, s.UAType, s.Codec, s.SourceCountry, s.Direction, s.MOSF1, s.MOSF2, s.MOSAdaptive)
	m.UpdateRTPRFactor(s.Carrier, s.UAType, s.Codec, s.SourceCountry, s.Direction, s.RFactor)
	families, err := reg.Gather()
	require.NoError(t, err)
	labels := map[string]string{
		"carrier": "carrier-a", "ua_type": "yealink", "codec": "PCMU", "source_country": "US", "direction": "inbound",
	}
	tests := []struct {
		name string
		want float64
	}{
		{"sip_exporter_rtp_mos_score", 3.1791},
		{"sip_exporter_rtp_mos_f1", 3.1791},
		{"sip_exporter_rtp_mos_f2", 3.1791},
		{"sip_exporter_rtp_mos_adaptive", 3.1791},
		{"sip_exporter_rtp_r_factor", 61.5333},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name == "sip_exporter_rtp_mos_score" {
				labels["media_leg"] = "unknown"
				defer delete(labels, "media_leg")
			}
			h := requireRTPMetric(t, families, tt.name, labels).GetHistogram()
			require.Equal(t, uint64(1), h.GetSampleCount())
			require.InDelta(t, tt.want, h.GetSampleSum(), 0.0001)
		})
	}
}

func TestRTPJitterAndMOS(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.UpdateRTPJitter("carrier-a", "yealink", "PCMU", "", "", "unknown", 5.5)
	m.UpdateRTPJitter("carrier-a", "yealink", "PCMU", "", "", "unknown", 10.5)

	sum, count := m.rtpHist(m.rtpJitter, "carrier-a", "yealink", "PCMU", "unknown")
	require.InDelta(t, 16.0, sum, 0.01)
	require.Equal(t, uint64(2), count)

	m.UpdateRTPMOS("carrier-a", "yealink", "PCMU", "", "", "unknown", 4.1)
	msum, mcount := m.rtpHist(m.rtpMOS, "carrier-a", "yealink", "PCMU", "unknown")
	require.InDelta(t, 4.1, msum, 0.01)
	require.Equal(t, uint64(1), mcount)
}

func TestRTPRFactor(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.UpdateRTPRFactor("carrier-a", "polycom", "PCMU", "", "", 93.2)
	m.UpdateRTPRFactor("carrier-a", "polycom", "PCMU", "", "", 70.0)

	sum, count := m.rtpHist(m.rtpRFactor, "carrier-a", "polycom", "PCMU")
	require.InDelta(t, 163.2, sum, 0.01)
	require.Equal(t, uint64(2), count)
}

func TestRTPLossDistribution(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.UpdateRTPLossDistribution("carrier-b", "cisco", "G.729", "", "", 75.0, 25.0)
	m.UpdateRTPLossDistribution("carrier-b", "cisco", "G.729", "", "", 50.0, 50.0)

	bSum, bCount := m.rtpHist(m.rtpBurstLoss, "carrier-b", "cisco", "G.729")
	require.InDelta(t, 125.0, bSum, 0.01)
	require.Equal(t, uint64(2), bCount)

	gSum, gCount := m.rtpHist(m.rtpGapLoss, "carrier-b", "cisco", "G.729")
	require.InDelta(t, 75.0, gSum, 0.01)
	require.Equal(t, uint64(2), gCount)
}

func TestRTPMOSVariants(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.UpdateRTPMOSVariants("carrier-c", "grandstream", "PCMA", "", "", 3.5, 4.0, 4.2)
	m.UpdateRTPMOSVariants("carrier-c", "grandstream", "PCMA", "", "", 3.0, 3.8, 4.1)

	f1Sum, f1Count := m.rtpHist(m.rtpMOSF1, "carrier-c", "grandstream", "PCMA")
	require.InDelta(t, 6.5, f1Sum, 0.01)
	require.Equal(t, uint64(2), f1Count)

	f2Sum, f2Count := m.rtpHist(m.rtpMOSF2, "carrier-c", "grandstream", "PCMA")
	require.InDelta(t, 7.8, f2Sum, 0.01)
	require.Equal(t, uint64(2), f2Count)

	adaptSum, adaptCount := m.rtpHist(m.rtpMOSAdaptive, "carrier-c", "grandstream", "PCMA")
	require.InDelta(t, 8.3, adaptSum, 0.01)
	require.Equal(t, uint64(2), adaptCount)
}

func TestRTPOneWayAndMissing(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.OneWayCall("carrier-a", "yealink", "US", "")
	m.OneWayCall("carrier-a", "yealink", "US", "")
	m.MissingRTP("carrier-b", "cisco", "", "")

	var d dto.Metric
	require.NoError(t, m.rtpOneWayCalls.WithLabelValues("carrier-a", "yealink", "US", "").Write(&d))
	require.InDelta(t, 2.0, d.GetCounter().GetValue(), 0.01)

	require.NoError(t, m.sessionsMissingRTP.WithLabelValues("carrier-b", "cisco", "", "").Write(&d))
	require.InDelta(t, 1.0, d.GetCounter().GetValue(), 0.01)
}

func TestRTPActiveStreams(t *testing.T) {
	m := NewTestMetricser().(*metrics)
	m.UpdateRTPActiveStreams([]LabeledCount{
		{Labels: map[string]string{
			"carrier": "carrier-a", "ua_type": "yealink",
			"codec": "PCMU", "source_country": "",
		}, Count: 2},
		{Labels: map[string]string{
			"carrier": "carrier-a", "ua_type": "yealink",
			"codec": "PCMA", "source_country": "",
		}, Count: 1},
		{Labels: map[string]string{
			"carrier": "carrier-b", "ua_type": "cisco",
			"codec": "G.729", "source_country": "",
		}, Count: 1},
	})
	require.InDelta(t, 2.0, m.rtpGauge(m.rtpActiveStreams, "carrier-a", "yealink", "PCMU"), 0.01)
	require.InDelta(t, 1.0, m.rtpGauge(m.rtpActiveStreams, "carrier-a", "yealink", "PCMA"), 0.01)
	require.InDelta(t, 1.0, m.rtpGauge(m.rtpActiveStreams, "carrier-b", "cisco", "G.729"), 0.01)

	// a subsequent snapshot resets stale label combinations.
	m.UpdateRTPActiveStreams([]LabeledCount{
		{Labels: map[string]string{
			"carrier": "carrier-a", "ua_type": "yealink",
			"codec": "PCMU", "source_country": "",
		}, Count: 1},
	})
	require.InDelta(t, 1.0, m.rtpGauge(m.rtpActiveStreams, "carrier-a", "yealink", "PCMU"), 0.01)
	require.InDelta(t, 0.0, m.rtpGauge(m.rtpActiveStreams, "carrier-a", "yealink", "PCMA"),
		0.01, "stale combo must reset")
}

func TestRTPEndpointMismatchDiagnostics(t *testing.T) {
	metricser, reg := newTestMetricserWithRegistry()
	m := metricser.(*metrics)
	m.RTPAliasLearned("carrier-a", "ingress", "source_port")
	m.RTPAliasLearned("carrier-a", "ingress", "source_port")
	m.RTPAliasReleased("carrier-a", "ingress")

	var metric dto.Metric
	require.NoError(t, m.rtpEndpointMismatch.WithLabelValues(
		"carrier-a", "ingress", "source_port",
	).Write(&metric))
	require.InDelta(t, 2.0, metric.GetCounter().GetValue(), 0)

	require.NoError(t, m.rtpAliasActive.WithLabelValues("carrier-a", "ingress").Write(&metric))
	require.InDelta(t, 1.0, metric.GetGauge().GetValue(), 0)

	wantLabels := map[string]map[string]bool{
		"sip_exporter_rtp_endpoint_mismatch_total": {"carrier": true, "direction": true, "type": true},
		"sip_exporter_rtp_alias_active":            {"carrier": true, "direction": true},
	}
	families, err := reg.Gather()
	require.NoError(t, err)
	for _, family := range families {
		labels, ok := wantLabels[family.GetName()]
		if !ok {
			continue
		}
		require.Len(t, family.GetMetric(), 1)
		require.Len(t, family.GetMetric()[0].GetLabel(), len(labels))
		for _, label := range family.GetMetric()[0].GetLabel() {
			require.True(t, labels[label.GetName()], "unexpected label %q", label.GetName())
		}
		delete(wantLabels, family.GetName())
	}
	require.Empty(t, wantLabels, "diagnostic metric families missing")
}
