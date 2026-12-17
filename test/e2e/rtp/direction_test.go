//go:build e2e

package rtp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRTPMixedHoldCancelsFAS(t *testing.T) {
	ports := allocatePortsN(3)
	httpPort, uasSIP, uacSIP := ports[0], ports[1], ports[2]
	media := allocateMediaPortsN(t, 3, ports...)
	endpoint := startExporterWithExtraEnv(t.Context(), t, httpPort, uasSIP, testInterface, "",
		map[string]string{"SIP_EXPORTER_FRAUD_FAS_THRESHOLD": fasE2EThreshold.String()})
	d := startReinviteDialog(t, uasSIP, uacSIP, media[0], media[1], 0)
	const (
		sessions  = "sip_exporter_sessions"
		trackers  = "sip_exporter_active_trackers"
		fas       = `type="fas"`
		fasCalls  = "sip_exporter_fas_calls_total"
		reinvites = "sip_exporter_reinvite_total"
	)
	waitForPendingFAS := func(want float64) {
		t.Helper()
		waitForMetrics(t, endpoint, metricExpectation{sessions, 1, nil}, metricExpectation{trackers, want, []string{fas}})
	}
	waitForPendingFAS(1)

	const hold = "v=0\r\nc=IN IP4 127.0.0.1\r\na=inactive\r\nm=audio "
	offer := hold + media[1] + " RTP/AVP 8\r\nm=audio " + media[2] + " RTP/AVP 8\r\n"
	answer := hold + media[0] + " RTP/AVP 8\r\nm=audio 0 RTP/AVP 8\r\n"
	for range 3 {
		d.sendOffer(2, offer)
		d.sendAnswer(2, answer, 0)
	}
	waitForAnyOptionsProcessing(t, endpoint, func() { d.sendOptionsMarker(101) })
	require.True(t, metricExists(t, endpoint, reinvites))
	require.Positive(t, getMetricByLabel(t, endpoint, reinvites))
	waitForPendingFAS(0)
	require.False(t, metricExists(t, endpoint, fasCalls), "hold must cancel FAS before it fires")
	// Allow the sweep to run and cross the BYE floor without sending RTP.
	time.Sleep(2 * fasE2EThreshold)
	require.False(t, metricExists(t, endpoint, fasCalls))
	d.end()
	waitForAnyOptionsProcessing(t, endpoint, func() { d.sendOptionsMarker(102) })
	const completed = "sip_exporter_sdc_total"
	require.True(t, metricExists(t, endpoint, completed))
	require.Equal(t, float64(1), getMetricByLabel(t, endpoint, completed))
	require.False(t, metricExists(t, endpoint, fasCalls))
	require.False(t, metricExists(t, endpoint, "sip_exporter_sessions_missing_rtp_total"))
	require.False(t, metricExists(t, endpoint, "sip_exporter_rtp_oneway_calls_total"))
}

func TestRTPNegotiatedDirection(t *testing.T) {
	const (
		send        = "a=sendonly\r\n"
		recv        = "a=recvonly\r\n"
		inactive    = "a=inactive\r\n"
		packetCount = 12
	)
	type revision struct{ offer, answer string }
	tests := []struct {
		name              string
		revisions         []revision
		reverse           bool
		wantPackets       int
		wantOneWay        float64
		forward, backward string
	}{
		{"sendonly_recvonly", []revision{{send, recv}}, false, packetCount, 0, "observed", ""},
		{"recvonly_sendonly", []revision{{recv, send}}, true, packetCount, 0, "", "observed"},
		{"sendrecv_recvonly", []revision{{"", recv}}, false, packetCount, 0, "observed", ""},
		{"unexpected_reverse_rtp", []revision{{send, recv}}, true, packetCount, 1, "missing", ""},
		{"sendrecv_missing_reverse", []revision{{}}, false, packetCount, 1, "observed", "missing"},
		{"hold_music", []revision{{}, {send, recv}}, false, packetCount, 0, "observed", ""},
		{"resume_missing_reverse", []revision{{send, recv}, {}}, false, packetCount, 1, "observed", "missing"},
		{"inactive", []revision{{"", inactive}}, false, 0, 0, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ports := allocatePortsN(3)
			httpPort, uasSIP, uacSIP := ports[0], ports[1], ports[2]
			media := allocateMediaPortsN(t, 2, ports...)
			a, b := media[0], media[1]
			endpoint := startExporterWithCarrierUA(t.Context(), t, httpPort, uasSIP,
				integrationCarriersYAML, integrationUserAgentsYAML, "")
			d := newReinviteDialog(t, uasSIP, uacSIP)
			marker := newOptionsMarker(t, endpoint, d.sendOptionsMarker)
			for i, r := range tt.revisions {
				const reinvites = "sip_exporter_reinvite_total"
				var before float64
				if i > 0 {
					const sessions = "sip_exporter_sessions"
					waitForMetrics(t, endpoint, metricExpectation{sessions, 1, []string{labelCarrier, labelUAType}})
					if metricLineExists(t, endpoint, reinvites, labelCarrier, labelUAType) {
						before = getMetricByLabel(t, endpoint, reinvites, labelCarrier, labelUAType)
					}
				}
				for range 3 {
					d.sendOffer(i+1, mediaSDP(a)+r.offer)
					d.sendAnswer(i+1, mediaSDP(b)+r.answer, 0)
				}
				marker()
				if i > 0 {
					require.True(t, metricLineExists(t, endpoint, reinvites, labelCarrier, labelUAType))
					require.Greater(t, getMetricByLabel(t, endpoint, reinvites, labelCarrier, labelUAType), before)
				}
			}
			const outcomes = "sip_exporter_rtp_leg_outcomes_total"
			labels := []string{labelCarrier, labelUAType, "source_country=\"unknown\"", "direction=\"inbound\""}
			var before, after []metricExpectation
			for leg, outcome := range map[string]string{"caller_to_callee": tt.forward, "callee_to_caller": tt.backward} {
				// A zero series persists when a re-INVITE puts this leg on hold.
				if outcome == "" && len(tt.revisions) == 1 {
					continue
				}
				for _, result := range []string{"observed", "missing"} {
					filter := append([]string{`media_leg="` + leg + `"`, `result="` + result + `"`}, labels...)
					sample := metricExpectation{outcomes, 0, filter}
					before = append(before, sample)
					if result == outcome {
						sample.want = 1
					}
					after = append(after, sample)
				}
			}
			waitForMetrics(t, endpoint, before...)
			require.Len(t, readMetricSamples(t, endpoint, outcomes), len(before))
			if tt.reverse {
				a, b = b, a
			}
			requireRTPPacketCount(t, endpoint, 0)
			peer := openRTPPeer(t, "127.0.0.1", a)
			sendRTPFrom(t, peer, "127.0.0.1", b, 1, packetCount)
			marker()
			if tt.wantPackets == 0 {
				requireRTPPacketCount(t, endpoint, 0)
			} else {
				const packets = "sip_exporter_rtp_packets_total"
				waitForMetrics(t, endpoint, metricExpectation{packets, float64(tt.wantPackets),
					[]string{labelCarrier, labelUAType, pcmaFilter}})
			}
			d.end()
			marker()
			const completed = "sip_exporter_sdc_total"
			waitForMetrics(t, endpoint, append(after, metricExpectation{completed, 1, labels})...)
			require.Len(t, readMetricSamples(t, endpoint, outcomes), len(after))
			require.False(t, metricLineExists(t, endpoint, "sip_exporter_sessions_missing_rtp_total"))
			if tt.wantPackets == 0 {
				requireRTPPacketCount(t, endpoint, 0)
			}
			const oneWay = "sip_exporter_rtp_oneway_calls_total"
			if tt.wantOneWay == 0 {
				require.False(t, metricLineExists(t, endpoint, oneWay))
				return
			}
			require.True(t, metricLineExists(t, endpoint, oneWay, labels...))
			require.Equal(t, tt.wantOneWay, getMetricByLabel(t, endpoint, oneWay, labels...))
		})
	}
}
