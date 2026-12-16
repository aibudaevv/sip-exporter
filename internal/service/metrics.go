// Package service implements the SIP metrics layer (Prometheus counters,
// gauges, histograms, and ratio collectors) and the active-dialog tracker.
package service

import (
	"bytes"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.uber.org/zap"

	"github.com/aibudaevv/sip-exporter/internal/version"
	"github.com/aibudaevv/sip-exporter/internal/vq"
)

const maxUtilizationPercent = 100.0

const (
	shortCallThreshold20  = 20 * time.Second
	shortCallThreshold60  = 60 * time.Second
	shortCallThreshold180 = 180 * time.Second
)

type (
	// SocketStat holds per-interface socket packet counts for a single poll.
	SocketStat struct {
		Iface    string
		Received uint32
		Dropped  uint32
	}

	carrierAtomicCounters struct {
		inviteTotal            atomic.Int64
		invite3xxTotal         atomic.Int64
		invite200OKTotal       atomic.Int64
		inviteEffectiveTotal   atomic.Int64
		inviteIneffectiveTotal atomic.Int64
		sessionCompletedTotal  atomic.Int64
		registerSuccessTotal   atomic.Int64
		registerFailureTotal   atomic.Int64 // terminal failures (excludes 401/407 challenges and 3xx redirects)
	}

	counterKey struct {
		Carrier   string
		UAType    string
		Country   string
		Direction string
	}

	// LabeledCount pairs a label set with an integer count, used by periodic
	// gauge snapshots (sessions, active registrations, RTP streams).
	LabeledCount struct {
		Labels map[string]string
		Count  int
	}

	metrics struct {
		systemErrorTotal prometheus.Counter
		sipPacketsTotal  prometheus.Counter

		requestInviteTotal      *prometheus.CounterVec
		requestInvite3xxTotal   *prometheus.CounterVec
		requestReinviteTotal    *prometheus.CounterVec
		requestInvite200OKTotal *prometheus.CounterVec
		requestACKTotal         *prometheus.CounterVec
		requestByeTotal         *prometheus.CounterVec
		requestCancelTotal      *prometheus.CounterVec
		requestOptionsTotal     *prometheus.CounterVec
		requestRegisterTotal    *prometheus.CounterVec
		requestUpdateTotal      *prometheus.CounterVec
		requestInfoTotal        *prometheus.CounterVec
		requestReferTotal       *prometheus.CounterVec
		requestSubscribeTotal   *prometheus.CounterVec
		requestNotifyTotal      *prometheus.CounterVec
		requestPrackTotal       *prometheus.CounterVec
		requestPublishTotal     *prometheus.CounterVec
		requestMessageTotal     *prometheus.CounterVec

		registerSuccessTotal *prometheus.CounterVec
		registerFailureTotal *prometheus.CounterVec

		sipRetransmission *prometheus.CounterVec

		registerCountryChange *prometheus.CounterVec
		registerScanTotal     *prometheus.CounterVec
		inviteBurstTotal      *prometheus.CounterVec
		fasCalls              *prometheus.CounterVec

		shortCalls *prometheus.CounterVec

		billableSeconds *prometheus.CounterVec

		activeRegistrations *prometheus.GaugeVec
		// Single-writer: read+written only from sipDialogMetricsUpdate goroutine.
		prevActiveRegKeys map[string][]string

		statusCounters map[string]*prometheus.CounterVec

		sdc *prometheus.CounterVec
		iss *prometheus.CounterVec

		sessions *prometheus.GaugeVec
		// Single-writer: read+written only from sipDialogMetricsUpdate goroutine.
		prevSessionKeys map[string][]string

		sessionsLimit       *prometheus.GaugeVec
		sessionsUtilization *prometheus.GaugeVec
		sessionsLimits      map[string]int
		sessionsLimitsMu    sync.RWMutex

		rrd *prometheus.HistogramVec
		spd *prometheus.HistogramVec
		ttr *prometheus.HistogramVec
		pdd *prometheus.HistogramVec
		ord *prometheus.HistogramVec
		lrd *prometheus.HistogramVec
		pbd *prometheus.HistogramVec

		vqNLR     *prometheus.HistogramVec
		vqJDR     *prometheus.HistogramVec
		vqBLD     *prometheus.HistogramVec
		vqGLD     *prometheus.HistogramVec
		vqRTD     *prometheus.HistogramVec
		vqESD     *prometheus.HistogramVec
		vqIAJ     *prometheus.HistogramVec
		vqMAJ     *prometheus.HistogramVec
		vqMOSLQ   *prometheus.HistogramVec
		vqMOSCQ   *prometheus.HistogramVec
		vqRLQ     *prometheus.HistogramVec
		vqRCQ     *prometheus.HistogramVec
		vqRERL    *prometheus.HistogramVec
		vqReports *prometheus.CounterVec
		vqTable   []vqTableEntry

		rtpPackets         *prometheus.CounterVec
		rtpLost            *prometheus.CounterVec
		rtpDuplicate       *prometheus.CounterVec
		rtpOutOfOrder      *prometheus.CounterVec
		rtpJitter          *prometheus.HistogramVec
		rtpPDV             *prometheus.HistogramVec
		rtpMOS             *prometheus.HistogramVec
		rtpMOSF1           *prometheus.HistogramVec
		rtpMOSF2           *prometheus.HistogramVec
		rtpMOSAdaptive     *prometheus.HistogramVec
		rtpRFactor         *prometheus.HistogramVec
		rtpBurstLoss       *prometheus.HistogramVec
		rtpGapLoss         *prometheus.HistogramVec
		rtpLegOutcomes     *prometheus.CounterVec
		rtpOneWayCalls     *prometheus.CounterVec
		sessionsMissingRTP *prometheus.CounterVec
		rtpActiveStreams   *prometheus.GaugeVec

		rtpEndpointMismatch *prometheus.CounterVec
		rtpAliasActive      *prometheus.GaugeVec

		rtcpJitter         *prometheus.HistogramVec
		rtcpLossFraction   *prometheus.HistogramVec
		rtcpCumulativeLoss *prometheus.CounterVec
		rtcpRTT            *prometheus.HistogramVec
		rtcpReports        *prometheus.CounterVec
		rtcpOrphanReports  prometheus.Counter
		// Single-writer: read+written only from sipDialogMetricsUpdate goroutine.
		prevRTPKeys map[string][]string

		carrierCounters sync.Map

		socketPacketsReceived     *prometheus.CounterVec
		socketPacketsDropped      *prometheus.CounterVec
		rtpDropped                prometheus.Counter
		rtpKernelTimestampMissing prometheus.Counter
		parseErrorsTotal          *prometheus.CounterVec
		channelLength             prometheus.Gauge
		channelCapacity           prometheus.Gauge
		activeTrackers            *prometheus.GaugeVec
		activeDialogs             prometheus.Gauge
	}

	boundRTPMetrics struct {
		packets prometheus.Counter
		pdv     prometheus.Observer
	}

	// RTPMetricser records packet-path metrics for one fixed RTP label set.
	RTPMetricser interface {
		UpdateRTPPackets()
		UpdateRTPPDV(pdvMs float64)
	}

	// Metricser records all SIP, RTP, and VQ-RTCPXR metrics exposed by the
	// exporter. Every method adds data point(s) to Prometheus collectors
	// keyed by carrier, user-agent type, and source country.
	Metricser interface {
		Request(carrier, uaType, sourceCountry, destinationCountry,
			callerHost, calledHost, iface, direction string, in []byte)
		Reinvite(carrier, uaType, sourceCountry, direction string)
		Response(carrier, uaType, sourceCountry, direction string, in []byte, isInviteResponse bool)
		ResponseWithMetrics(carrier, uaType, sourceCountry, direction string,
			status []byte, isInviteResponse, is200OK bool)
		Invite200OK(carrier, uaType, sourceCountry, destinationCountry, callerHost, calledHost, iface, direction string)
		SessionCompleted(carrier, uaType, sourceCountry, direction string)
		UpdateRRD(carrier, uaType, sourceCountry, direction string, delayMs float64)
		UpdateSPD(carrier, uaType, sourceCountry, direction string, duration time.Duration)
		UpdateTTR(carrier, uaType, sourceCountry, direction string, delayMs float64)
		UpdatePDD(carrier, uaType, sourceCountry, direction string, delayMs float64)
		UpdateORD(carrier, uaType, sourceCountry, direction string, delayMs float64)
		UpdateLRD(carrier, uaType, sourceCountry, direction string, delayMs float64)
		UpdatePBD(carrier, uaType, sourceCountry, direction string, delayMs float64)
		UpdateSession(carrier, uaType, sourceCountry, direction string, size int)
		UpdateSessions(counts []LabeledCount)
		SetSessionsLimits(limits map[string]int)
		RegisterSuccess(carrier, uaType, sourceCountry, direction string)
		RegisterFailure(carrier, uaType, sourceCountry, direction, code string)
		RegisterCountryChange(carrier, sourceCountry, direction string)
		RegisterScan(carrier, sourceCountry, direction string)
		InviteBurst(carrier, sourceCountry, direction string)
		FasCall(carrier, uaType, sourceCountry, direction string)
		SIPRetransmission(carrier, uaType, sourceCountry, direction, method string)
		UpdateShortCalls(carrier, uaType, sourceCountry, direction string, duration time.Duration)
		UpdateBillableSeconds(carrier, destinationCountry, direction string, duration time.Duration)
		UpdateActiveRegistrations(counts []LabeledCount)
		UpdateVQReport(carrier, uaType, sourceCountry, direction string, report *vq.SessionReport)
		BindRTPMetrics(carrier, uaType, codec, sourceCountry, direction, leg string) RTPMetricser
		UpdateRTPPackets(carrier, uaType, codec, sourceCountry, direction, leg string)
		UpdateRTPLoss(carrier, uaType, codec, sourceCountry, direction, leg string, lost uint64)
		UpdateRTPDuplicates(carrier, uaType, codec, sourceCountry, direction string)
		UpdateRTPOutOfOrder(carrier, uaType, codec, sourceCountry, direction string)
		UpdateRTPJitter(carrier, uaType, codec, sourceCountry, direction, leg string, jitterMs float64)
		UpdateRTPPDV(carrier, uaType, codec, sourceCountry, direction string, pdvMs float64)
		UpdateRTPMOS(carrier, uaType, codec, sourceCountry, direction, leg string, mos float64)
		UpdateRTPMOSVariants(carrier, uaType, codec, sourceCountry, direction string, f1, f2, adapt float64)
		UpdateRTPRFactor(carrier, uaType, codec, sourceCountry, direction string, rFactor float64)
		UpdateRTPLossDistribution(carrier, uaType, codec, sourceCountry, direction string,
			burstDensity, gapDensity float64)
		UpdateRTPActiveStreams(counts []LabeledCount)
		RTPAliasLearned(carrier, direction, mismatchType string)
		RTPAliasReleased(carrier, direction string)
		InitRTPLegOutcomes(carrier, uaType, sourceCountry, direction, leg string)
		RTPLegOutcome(carrier, uaType, sourceCountry, direction, leg string, observed bool)
		OneWayCall(carrier, uaType, sourceCountry, direction string)
		MissingRTP(carrier, uaType, sourceCountry, direction string)
		UpdateRTCPJitter(carrier, uaType, codec, sourceCountry, direction string, jitterMs float64)
		UpdateRTCPLossFraction(carrier, uaType, codec, sourceCountry, direction string, fractionPercent float64)
		UpdateRTCPCumulativeLoss(carrier, uaType, codec, sourceCountry, direction string, lostDelta uint64)
		UpdateRTCPRTT(carrier, uaType, codec, sourceCountry, direction string, rttMs float64)
		UpdateRTCPReport(carrier, uaType, sourceCountry, direction, reportType string)
		UpdateRTCPOrphan()
		RTPKernelTimestampMissing()
		SystemError()
		ParseError(errorType string)
		SocketStats(stats []SocketStat)
		RTPDropped()
		UpdateChannelLength(length int)
		UpdateChannelCapacity(capacity int)
		UpdateTrackerSize(trackerType string, size int)
		UpdateActiveDialogs(size int)
	}

	ratioCollector struct {
		desc   *prometheus.Desc
		m      *metrics
		calcFn func(c *carrierAtomicCounters) float64
	}

	vqTableEntry struct {
		key  string
		hist *prometheus.HistogramVec
		val  func(*vq.SessionReport) float64
	}
)

func (counterKey) labelNames() []string {
	return []string{"carrier", "ua_type", "source_country", "direction"}
}

func (k counterKey) labelValues() []string {
	return []string{k.Carrier, k.UAType, k.Country, k.Direction}
}

func (rc *ratioCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- rc.desc
}

func (rc *ratioCollector) Collect(ch chan<- prometheus.Metric) {
	rc.m.carrierCounters.Range(func(key, value any) bool {
		k, ok := key.(counterKey)
		if !ok {
			return true
		}
		counters, ok := value.(*carrierAtomicCounters)
		if !ok {
			return true
		}
		val := rc.calcFn(counters)
		ch <- prometheus.MustNewConstMetric(rc.desc, prometheus.GaugeValue, val, k.labelValues()...)
		return true
	})
}

// NewMetricser creates a [Metricser] registered against the default
// Prometheus registry.
func NewMetricser() Metricser {
	return newMetricserWithRegistry(nil)
}

func newMetricserWithRegistry(reg *prometheus.Registry) Metricser {
	m := &metrics{
		systemErrorTotal: newCounterWithRegistry(
			"sip_exporter_system_error_total",
			"Total number of internal SIP exporter errors", reg),
		sipPacketsTotal: newCounterWithRegistry(
			"sip_exporter_packets_total",
			"Total number of SIP packets processed", reg),
	}
	m.registerBuildInfo(reg)
	m.initRequestCounters(reg)
	m.initStatusCounters(reg)
	m.initSessionMetrics(reg)
	m.initRegistrationMetrics(reg)
	m.initHistograms(reg)
	m.initVQHistograms(reg)
	registerRatioCollectors(m, reg)
	m.initRTPMetrics(reg)
	m.initRTCPMetrics(reg)
	m.initSelfMetrics(reg)
	return m
}

func (m *metrics) initRequestCounters(reg *prometheus.Registry) {
	cl := []string{"carrier", "ua_type", "source_country", "direction"}
	clInvite := []string{
		"carrier", "ua_type", "source_country", "direction",
		"destination_country", "caller_host", "called_host", "iface",
	}
	m.requestInviteTotal = newCounterVecWithRegistry(
		"sip_exporter_invite_total",
		"Total number of INVITE requests", clInvite, reg)
	m.requestInvite3xxTotal = newCounterVecWithRegistry(
		"sip_exporter_invite_3xx_total",
		"Total number of 3xx responses to initial INVITE requests", cl, reg)
	m.requestReinviteTotal = newCounterVecWithRegistry(
		"sip_exporter_reinvite_total",
		"Total number of re-INVITE requests (INVITE within an existing dialog)", cl, reg)
	m.requestInvite200OKTotal = newCounterVecWithRegistry(
		"sip_exporter_invite_200_total",
		"Total number of 200 OK responses to INVITE", clInvite, reg)
	m.requestACKTotal = newCounterVecWithRegistry(
		"sip_exporter_ack_total",
		"Total number of ACK requests", cl, reg)
	m.requestByeTotal = newCounterVecWithRegistry(
		"sip_exporter_bye_total",
		"Total number of BYE requests", cl, reg)
	m.requestCancelTotal = newCounterVecWithRegistry(
		"sip_exporter_cancel_total",
		"Total number of CANCEL requests", cl, reg)
	m.requestOptionsTotal = newCounterVecWithRegistry(
		"sip_exporter_options_total",
		"Total number of OPTIONS requests", cl, reg)
	m.requestRegisterTotal = newCounterVecWithRegistry(
		"sip_exporter_register_total",
		"Total number of REGISTER requests", cl, reg)
	m.requestUpdateTotal = newCounterVecWithRegistry(
		"sip_exporter_update_total",
		"Total number of UPDATE requests", cl, reg)
	m.requestInfoTotal = newCounterVecWithRegistry(
		"sip_exporter_info_total",
		"Total number of INFO requests", cl, reg)
	m.requestReferTotal = newCounterVecWithRegistry(
		"sip_exporter_refer_total",
		"Total number of REFER requests", cl, reg)
	m.requestSubscribeTotal = newCounterVecWithRegistry(
		"sip_exporter_subscribe_total",
		"Total number of SUBSCRIBE requests", cl, reg)
	m.requestNotifyTotal = newCounterVecWithRegistry(
		"sip_exporter_notify_total",
		"Total number of NOTIFY requests", cl, reg)
	m.requestPrackTotal = newCounterVecWithRegistry(
		"sip_exporter_prack_total",
		"Total number of PRACK requests", cl, reg)
	m.requestPublishTotal = newCounterVecWithRegistry(
		"sip_exporter_publish_total",
		"Total number of PUBLISH requests", cl, reg)
	m.requestMessageTotal = newCounterVecWithRegistry(
		"sip_exporter_message_total",
		"Total number of MESSAGE requests", cl, reg)
}

func (m *metrics) initStatusCounters(reg *prometheus.Registry) {
	cl := []string{"carrier", "ua_type", "source_country", "direction"}
	statusCodes := []struct {
		code string
		help string
	}{
		{"100", "Total number of 100 Trying responses"},
		{"180", "Total number of 180 Ringing responses"},
		{"181", "Total number of 181 Call Is Being Forwarded responses"},
		{"182", "Total number of 182 Queued responses"},
		{"183", "Total number of 183 Session Progress responses"},
		{"200", "Total number of 200 OK responses"},
		{"202", "Total number of 202 Accepted responses"},
		{"300", "Total number of 300 Multiple Choices responses"},
		{"302", "Total number of 302 Moved Temporarily responses"},
		{"400", "Total number of 400 Bad Request responses"},
		{"401", "Total number of 401 Unauthorized responses"},
		{"403", "Total number of 403 Forbidden responses"},
		{"404", "Total number of 404 Not Found responses"},
		{"405", "Total number of 405 Method Not Allowed responses"},
		{"408", "Total number of 408 Request Timeout responses"},
		{"480", "Total number of 480 Temporarily Unavailable responses"},
		{"481", "Total number of 481 Dialog/Transaction Does Not Exist responses"},
		{"486", "Total number of 486 Busy Here responses"},
		{"487", "Total number of 487 Request Terminated responses"},
		{"488", "Total number of 488 Not Acceptable Here responses"},
		{"500", "Total number of 500 Server Internal Error responses"},
		{"501", "Total number of 501 Not Implemented responses"},
		{"502", "Total number of 502 Bad Gateway responses"},
		{"503", "Total number of 503 Service Unavailable responses"},
		{"504", "Total number of 504 Server Time-out responses"},
		{"600", "Total number of 600 Busy Everywhere responses"},
		{"603", "Total number of 603 Decline responses"},
		{"604", "Total number of 604 Does Not Exist Anywhere responses"},
		{"606", "Total number of 606 Not Acceptable responses"},
	}
	m.statusCounters = make(map[string]*prometheus.CounterVec, len(statusCodes))
	for _, sc := range statusCodes {
		m.statusCounters[sc.code] = newCounterVecWithRegistry(
			"sip_exporter_"+sc.code+"_total", sc.help, cl, reg)
	}
	m.statusCounters["407"] = newCounterVecWithRegistry(
		"sip_exporter_proxy_authentication_required_total",
		"Total number of 407 Proxy Authentication Required responses", cl, reg)
}

func (m *metrics) initSessionMetrics(reg *prometheus.Registry) {
	cl := []string{"carrier", "ua_type", "source_country", "direction"}
	m.sdc = newCounterVecWithRegistry(
		"sip_exporter_sdc_total",
		"Total number of completed SIP sessions", cl, reg)
	m.iss = newCounterVecWithRegistry(
		"sip_exporter_iss_total",
		"Total number of ineffective INVITE responses (408, 500, 503, 504) per RFC 6076 §4.8",
		cl, reg)
	m.sessions = newGaugeVecWithRegistry(
		"sip_exporter_sessions",
		"Number of active SIP dialogs", cl, reg)
	m.sessionsLimit = newGaugeVecWithRegistry(
		"sip_exporter_sessions_limit",
		"Configured concurrent session limit per carrier",
		[]string{"carrier"}, reg)
	m.sessionsUtilization = newGaugeVecWithRegistry(
		"sip_exporter_sessions_utilization",
		"Session utilization as percentage of configured limit (0-100)",
		[]string{"carrier"}, reg)
}

func (m *metrics) initRegistrationMetrics(reg *prometheus.Registry) {
	cl := []string{"carrier", "ua_type", "source_country", "direction"}
	m.registerSuccessTotal = newCounterVecWithRegistry(
		"sip_exporter_register_success_total",
		"Total number of successful REGISTER responses (200 OK)", cl, reg)
	m.registerFailureTotal = newCounterVecWithRegistry(
		"sip_exporter_register_failure_total",
		"Total number of failed REGISTER responses by status code (non-1xx, non-2xx)",
		[]string{"carrier", "ua_type", "source_country", "direction", "code"}, reg)
	m.activeRegistrations = newGaugeVecWithRegistry(
		"sip_exporter_active_registrations",
		"Number of active SIP registrations tracked by Expires-TTL", cl, reg)
	m.registerCountryChange = newCounterVecWithRegistry(
		"sip_exporter_register_country_change_total",
		"Number of times a SIP user re-registered from a different source country (account takeover signal)",
		[]string{"carrier", "source_country", "direction"}, reg)
	m.registerScanTotal = newCounterVecWithRegistry(
		"sip_exporter_register_scan_total",
		"Total registration events where unique-AOR count from a single source IP reached or exceeded the scan threshold",
		[]string{"carrier", "source_country", "direction"},
		reg,
	)
	m.inviteBurstTotal = newCounterVecWithRegistry(
		"sip_exporter_invite_burst_total",
		"INVITEs from a single IP exceeding the burst threshold (per INVITE at or above threshold, excludes re-INVITEs)",
		[]string{"carrier", "source_country", "direction"},
		reg,
	)
	m.fasCalls = newCounterVecWithRegistry(
		"sip_exporter_fas_calls_total",
		"Suspected False Answer Supervision: 200 OK received on a call with registered media endpoints but no RTP observed within the threshold window",
		[]string{"carrier", "ua_type", "source_country", "direction"},
		reg,
	)
	m.sipRetransmission = newCounterVecWithRegistry(
		"sip_exporter_sip_retransmission_total",
		"Total retransmitted SIP requests (Timer A on UDP)",
		[]string{"carrier", "ua_type", "source_country", "direction", "method"},
		reg,
	)
	m.shortCalls = newCounterVecWithRegistry(
		"sip_exporter_short_calls_total",
		"Completed sessions shorter than threshold seconds",
		[]string{"carrier", "ua_type", "source_country", "direction", "threshold"},
		reg,
	)
	m.billableSeconds = newCounterVecWithRegistry(
		"sip_exporter_billable_seconds_total",
		"Total billable seconds of completed sessions by destination country",
		[]string{"carrier", "destination_country", "direction"},
		reg,
	)
}

func (m *metrics) initHistograms(reg *prometheus.Registry) {
	msBuckets := []float64{1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000}
	cl := []string{"carrier", "ua_type", "source_country", "direction"}
	m.rrd = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rrd",
		Help:    "Registration Request Delay in milliseconds (RFC 6076)",
		Buckets: msBuckets,
	}, cl, reg)
	m.spd = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_spd",
		Help:    "Session Process Duration in seconds (RFC 6076)",
		Buckets: []float64{1, 5, 10, 30, 60, 300, 600, 1800, 3600},
	}, cl, reg)
	m.ttr = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_ttr",
		Help:    "Time to First Response in milliseconds (time from INVITE to first provisional 1xx response)",
		Buckets: msBuckets,
	}, cl, reg)
	m.pdd = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_pdd",
		Help:    "Post Dial Delay in milliseconds (time from INVITE to 180 Ringing response)",
		Buckets: msBuckets,
	}, cl, reg)
	m.ord = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_ord",
		Help:    "OPTIONS Response Delay in milliseconds (RFC 3261 §11.1)",
		Buckets: msBuckets,
	}, cl, reg)
	m.lrd = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_lrd",
		Help:    "Location Registration Delay in milliseconds: delay between REGISTER and 3xx redirect response",
		Buckets: msBuckets,
	}, cl, reg)
	m.pbd = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_pbd",
		Help:    "Post Bye Delay in milliseconds: delay between BYE request and 200 OK BYE response",
		Buckets: msBuckets,
	}, cl, reg)
}

func (m *metrics) initVQHistograms(reg *prometheus.Registry) {
	msBuckets := []float64{1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000}
	percentBuckets := []float64{0, 0.1, 0.5, 1, 2, 5, 10, 20, 50, 100}
	jitterBuckets := []float64{0.1, 0.5, 1, 5, 10, 20, 50, 100, 200, 500}
	mosBuckets := []float64{1.0, 1.5, 2.0, 2.5, 3.0, 3.5, 4.0, 4.5, 5.0}
	rFactorBuckets := []float64{0, 10, 20, 30, 50, 60, 70, 80, 90, 100, 120}
	rerlBuckets := []float64{0, 5, 10, 15, 20, 30, 40, 50, 60, 80, 100}
	cl := []string{"carrier", "ua_type", "source_country", "direction"}
	m.vqNLR = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_nlr_percent",
		Help:    "Voice Quality Network Packet Loss Rate percentage (RFC 6035)",
		Buckets: percentBuckets,
	}, cl, reg)
	m.vqJDR = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_jdr_percent",
		Help:    "Voice Quality Jitter Buffer Discard Rate percentage (RFC 6035)",
		Buckets: percentBuckets,
	}, cl, reg)
	m.vqBLD = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_bld_percent",
		Help:    "Voice Quality Burst Loss Density percentage (RFC 6035)",
		Buckets: percentBuckets,
	}, cl, reg)
	m.vqGLD = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_gld_percent",
		Help:    "Voice Quality Gap Loss Density percentage (RFC 6035)",
		Buckets: percentBuckets,
	}, cl, reg)
	m.vqRTD = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_rtd_ms",
		Help:    "Voice Quality Round Trip Delay in milliseconds (RFC 6035)",
		Buckets: msBuckets,
	}, cl, reg)
	m.vqESD = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_esd_ms",
		Help:    "Voice Quality End System Delay in milliseconds (RFC 6035)",
		Buckets: msBuckets,
	}, cl, reg)
	m.vqIAJ = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_iaj_ms",
		Help:    "Voice Quality Interarrival Jitter in milliseconds (RFC 6035)",
		Buckets: jitterBuckets,
	}, cl, reg)
	m.vqMAJ = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_maj_ms",
		Help:    "Voice Quality Mean Absolute Jitter in milliseconds (RFC 6035)",
		Buckets: jitterBuckets,
	}, cl, reg)
	m.vqMOSLQ = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_mos_lq",
		Help:    "Voice Quality MOS Listening Quality score 0.0-4.9 (RFC 6035)",
		Buckets: mosBuckets,
	}, cl, reg)
	m.vqMOSCQ = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_mos_cq",
		Help:    "Voice Quality MOS Conversational Quality score 0.0-4.9 (RFC 6035)",
		Buckets: mosBuckets,
	}, cl, reg)
	m.vqRLQ = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_rlq",
		Help:    "Voice Quality R-factor Listening Quality 0-120 (RFC 6035)",
		Buckets: rFactorBuckets,
	}, cl, reg)
	m.vqRCQ = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_rcq",
		Help:    "Voice Quality R-factor Conversational Quality 0-120 (RFC 6035)",
		Buckets: rFactorBuckets,
	}, cl, reg)
	m.vqRERL = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_vq_rerl_db",
		Help:    "Voice Quality Residual Echo Return Loss in dB (RFC 6035)",
		Buckets: rerlBuckets,
	}, cl, reg)
	m.vqReports = newCounterVecWithRegistry(
		"sip_exporter_vq_reports_total",
		"Total number of Voice Quality session reports processed (RFC 6035)",
		cl, reg)
	m.vqTable = []vqTableEntry{
		{"NLR", m.vqNLR, func(r *vq.SessionReport) float64 { return r.NLR }},
		{"JDR", m.vqJDR, func(r *vq.SessionReport) float64 { return r.JDR }},
		{"BLD", m.vqBLD, func(r *vq.SessionReport) float64 { return r.BLD }},
		{"GLD", m.vqGLD, func(r *vq.SessionReport) float64 { return r.GLD }},
		{"RTD", m.vqRTD, func(r *vq.SessionReport) float64 { return r.RTD }},
		{"ESD", m.vqESD, func(r *vq.SessionReport) float64 { return r.ESD }},
		{"IAJ", m.vqIAJ, func(r *vq.SessionReport) float64 { return r.IAJ }},
		{"MAJ", m.vqMAJ, func(r *vq.SessionReport) float64 { return r.MAJ }},
		{"MOSLQ", m.vqMOSLQ, func(r *vq.SessionReport) float64 { return r.MOSLQ }},
		{"MOSCQ", m.vqMOSCQ, func(r *vq.SessionReport) float64 { return r.MOSCQ }},
		{"RLQ", m.vqRLQ, func(r *vq.SessionReport) float64 { return r.RLQ }},
		{"RCQ", m.vqRCQ, func(r *vq.SessionReport) float64 { return r.RCQ }},
		{"RERL", m.vqRERL, func(r *vq.SessionReport) float64 { return r.RERL }},
	}
}

func (m *metrics) initRTPMetrics(reg *prometheus.Registry) {
	jitterBuckets := []float64{0.1, 0.5, 1, 5, 10, 20, 50, 100, 200, 500}
	pdvBuckets := []float64{1, 5, 10, 25, 50, 70, 90, 120, 150, 200, 300, 500}
	mosBuckets := []float64{1.0, 1.5, 2.0, 2.5, 3.0, 3.5, 4.0, 4.5, 5.0}
	rFactorBuckets := []float64{10, 20, 30, 40, 50, 60, 70, 80, 85, 90, 93, 100}
	lossDensityBuckets := []float64{10, 25, 50, 75, 100}
	legs := []string{"carrier", "ua_type", "codec", "source_country", "direction", "media_leg"}
	rl := legs[:len(legs)-1]
	m.rtpPackets = newCounterVecWithRegistry(
		"sip_exporter_rtp_packets_total",
		"Total number of RTP packets observed (correlated with SIP dialogs)", legs, reg)
	m.rtpLost = newCounterVecWithRegistry(
		"sip_exporter_rtp_packets_lost_total",
		"Total number of RTP packets detected as lost via sequence gaps", legs, reg)
	m.rtpDuplicate = newCounterVecWithRegistry(
		"sip_exporter_rtp_duplicate_packets_total",
		"Total number of duplicate RTP packets detected (same sequence number)", rl, reg)
	m.rtpOutOfOrder = newCounterVecWithRegistry(
		"sip_exporter_rtp_out_of_order_total",
		"Total out-of-order RTP packets (seq < maxSeq, not duplicate)", rl, reg)
	m.rtpJitter = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_jitter_milliseconds",
		Help:    "RTP interarrival jitter in milliseconds (RFC 3550 A.8)",
		Buckets: jitterBuckets,
	}, legs, reg)
	m.rtpPDV = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_pdv_milliseconds",
		Help:    "RTP Packet Delay Variation in milliseconds: raw per-packet deviation (|arrivalDelta - tsDelta|), exposing jitter spikes smoothed by rtp_jitter_milliseconds",
		Buckets: pdvBuckets,
	}, rl, reg)
	m.rtpMOS = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_mos_score",
		Help:    "RTP MOS-LQ score 1.0-4.5 estimated via simplified ITU-T G.107 E-model",
		Buckets: mosBuckets,
	}, legs, reg)
	m.rtpMOSF1 = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_mos_f1",
		Help:    "RTP MOS-LQ with strict jitter buffer (50ms), range 1.0-4.5",
		Buckets: mosBuckets,
	}, rl, reg)
	m.rtpMOSF2 = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_mos_f2",
		Help:    "RTP MOS-LQ with generous jitter buffer (200ms), range 1.0-4.5",
		Buckets: mosBuckets,
	}, rl, reg)
	m.rtpMOSAdaptive = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_mos_adaptive",
		Help:    "RTP MOS-LQ with adaptive jitter buffer (500ms), range 1.0-4.5",
		Buckets: mosBuckets,
	}, rl, reg)
	m.rtpRFactor = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_r_factor",
		Help:    "RTP E-model R-factor (ITU-T G.107), range 0-100",
		Buckets: rFactorBuckets,
	}, rl, reg)
	m.rtpBurstLoss = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_burst_loss_density",
		Help:    "Percentage of lost RTP packets in burst runs, range 0-100",
		Buckets: lossDensityBuckets,
	}, rl, reg)
	m.rtpGapLoss = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtp_gap_loss_density",
		Help:    "Percentage of lost RTP packets in isolated gaps, range 0-100",
		Buckets: lossDensityBuckets,
	}, rl, reg)
	rl3 := []string{"carrier", "ua_type", "source_country", "direction"}
	m.rtpLegOutcomes = newCounterVecWithRegistry(
		"sip_exporter_rtp_leg_outcomes_total",
		"Expected RTP directions observed or missing in the final media revision of completed dialogs",
		append(rl3, "media_leg", "result"), reg)
	m.rtpOneWayCalls = newCounterVecWithRegistry(
		"sip_exporter_rtp_oneway_calls_total",
		"Completed SIP dialogs with one-way RTP inconsistent with negotiated SDP or endpoint counts", rl3, reg)
	m.sessionsMissingRTP = newCounterVecWithRegistry(
		"sip_exporter_sessions_missing_rtp_total",
		"SIP dialogs with SDP but no RTP observed at all", rl3, reg)
	m.rtpActiveStreams = newGaugeVecWithRegistry(
		"sip_exporter_rtp_active_streams",
		"Number of active RTP streams correlated with SIP dialogs", rl, reg)
	m.rtpEndpointMismatch = newCounterVecWithRegistry(
		"sip_exporter_rtp_endpoint_mismatch_total",
		"Total number of learned RTP endpoint mismatches", []string{"carrier", "direction", "type"}, reg)
	m.rtpAliasActive = newGaugeVecWithRegistry(
		"sip_exporter_rtp_alias_active",
		"Number of active learned RTP endpoint aliases", []string{"carrier", "direction"}, reg)
	m.rtpKernelTimestampMissing = newCounterWithRegistry(
		"sip_exporter_rtp_kernel_timestamp_missing_total",
		"RTP packets missing the kernel packet-ring timestamp (PDV fell back to processing time; growing rate means unreliable PDV)",
		reg,
	)
}

func (m *metrics) initRTCPMetrics(reg *prometheus.Registry) {
	jitterBuckets := []float64{0.1, 0.5, 1, 5, 10, 20, 50, 100, 200, 500}
	msBuckets := []float64{1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000}
	percentBuckets := []float64{0, 0.1, 0.5, 1, 2, 5, 10, 20, 50, 100}
	rl := []string{"carrier", "ua_type", "codec", "source_country", "direction"}
	m.rtcpJitter = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtcp_jitter_milliseconds",
		Help:    "RTCP endpoint-reported interarrival jitter in milliseconds (RFC 3550 §6.4.1 RR block)",
		Buckets: jitterBuckets,
	}, rl, reg)
	m.rtcpLossFraction = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtcp_loss_fraction_percent",
		Help:    "RTCP endpoint-reported fraction-lost since last RR, percent (0-100, RFC 3550 §6.4.1)",
		Buckets: percentBuckets,
	}, rl, reg)
	m.rtcpCumulativeLoss = newCounterVecWithRegistry(
		"sip_exporter_rtcp_cumulative_loss_total",
		"RTCP endpoint-reported cumulative packets lost (delta since previous RR; RFC 3550 §6.4.1)",
		rl, reg)
	m.rtcpRTT = newHistogramVecWithRegistry(prometheus.HistogramOpts{
		Name:    "sip_exporter_rtcp_rtt_milliseconds",
		Help:    "Round-trip time computed from RTCP RR LSR/DLSR (RFC 3550 §6.4.1)",
		Buckets: msBuckets,
	}, rl, reg)
	rlReports := []string{"carrier", "ua_type", "source_country", "direction", "type"}
	m.rtcpReports = newCounterVecWithRegistry(
		"sip_exporter_rtcp_reports_total",
		"RTCP SR/RR reception report blocks received for tracked streams (type=sr|rr; counted per block)",
		rlReports,
		reg,
	)
	m.rtcpOrphanReports = newCounterWithRegistry(
		"sip_exporter_rtcp_orphan_reports_total",
		"RTCP reception report blocks whose SSRC could not be correlated to a tracked RTP stream (no carrier labels: the stream is unknown)",
		reg,
	)
}

func registerRatioCollectors(m *metrics, reg *prometheus.Registry) {
	registerRatioCollector(m, "sip_exporter_ser",
		"Session Establishment Ratio percentage (RFC 6076)", reg,
		func(c *carrierAtomicCounters) float64 {
			total := c.inviteTotal.Load()
			if total == 0 {
				return 0
			}
			threeXX := c.invite3xxTotal.Load()
			denominator := total - threeXX
			if denominator <= 0 {
				return 0
			}
			return float64(c.invite200OKTotal.Load()) / float64(denominator) * 100 //nolint:mnd // percentage formula
		},
	)
	registerRatioCollector(m, "sip_exporter_seer",
		"Session Establishment Effectiveness Ratio percentage (RFC 6076)", reg,
		func(c *carrierAtomicCounters) float64 {
			total := c.inviteTotal.Load()
			if total == 0 {
				return 0
			}
			threeXX := c.invite3xxTotal.Load()
			denominator := total - threeXX
			if denominator <= 0 {
				return 0
			}
			effective := float64(c.inviteEffectiveTotal.Load())
			return effective / float64(denominator) * 100 //nolint:mnd // percentage formula
		},
	)
	registerRatioCollector(m, "sip_exporter_isa",
		"Ineffective Session Attempts percentage (RFC 6076)", reg,
		func(c *carrierAtomicCounters) float64 {
			total := c.inviteTotal.Load()
			if total == 0 {
				return 0
			}
			return float64(c.inviteIneffectiveTotal.Load()) / float64(total) * 100 //nolint:mnd // percentage formula
		},
	)
	registerRatioCollector(m, "sip_exporter_scr",
		"Session Completion Ratio percentage (RFC 6076)", reg,
		func(c *carrierAtomicCounters) float64 {
			total := c.inviteTotal.Load()
			if total == 0 {
				return 0
			}
			return float64(c.sessionCompletedTotal.Load()) / float64(total) * 100 //nolint:mnd // percentage formula
		},
	)
	registerRatioCollector(m, "sip_exporter_asr",
		"Answer Seizure Ratio (ITU-T E.411): ratio of INVITE 200 OK to total INVITE requests", reg,
		func(c *carrierAtomicCounters) float64 {
			total := c.inviteTotal.Load()
			if total == 0 {
				return 0
			}
			return float64(c.invite200OKTotal.Load()) / float64(total) * 100 //nolint:mnd // percentage formula
		},
	)
	registerRatioCollector(m, "sip_exporter_ner",
		"Network Effectiveness Ratio (GSMA IR.42): percentage of INVITEs without server errors", reg,
		func(c *carrierAtomicCounters) float64 {
			total := c.inviteTotal.Load()
			if total == 0 {
				return 0
			}
			ineffective := c.inviteIneffectiveTotal.Load()
			return float64(total-ineffective) / float64(total) * 100 //nolint:mnd // percentage formula
		},
	)
	registerRatioCollector(m, "sip_exporter_register_success_ratio",
		"REGISTER success ratio percentage: 200 OK / (200 OK + terminal failures). "+
			"Excludes 401/407 digest-auth challenges and 3xx redirects from the denominator", reg,
		func(c *carrierAtomicCounters) float64 {
			success := c.registerSuccessTotal.Load()
			failure := c.registerFailureTotal.Load()
			denominator := success + failure
			if denominator == 0 {
				return 0
			}
			return float64(success) / float64(denominator) * 100 //nolint:mnd // percentage formula
		},
	)
}

func newCounterWithRegistry(name, help string, reg *prometheus.Registry) prometheus.Counter {
	if reg != nil {
		c := prometheus.NewCounter(prometheus.CounterOpts{
			Name: name,
			Help: help,
		})
		reg.MustRegister(c)
		return c
	}
	return promauto.NewCounter(prometheus.CounterOpts{
		Name: name,
		Help: help,
	})
}

func newCounterVecWithRegistry(name, help string, labels []string, reg *prometheus.Registry) *prometheus.CounterVec {
	if reg != nil {
		cv := prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: name,
			Help: help,
		}, labels)
		reg.MustRegister(cv)
		return cv
	}
	return promauto.NewCounterVec(prometheus.CounterOpts{
		Name: name,
		Help: help,
	}, labels)
}

func newHistogramVecWithRegistry(
	opts prometheus.HistogramOpts, labels []string, reg *prometheus.Registry,
) *prometheus.HistogramVec {
	if reg != nil {
		hv := prometheus.NewHistogramVec(opts, labels)
		reg.MustRegister(hv)
		return hv
	}
	return promauto.NewHistogramVec(opts, labels)
}

func newGaugeVecWithRegistry(name, help string, labels []string, reg *prometheus.Registry) *prometheus.GaugeVec {
	if reg != nil {
		gv := prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: name,
			Help: help,
		}, labels)
		reg.MustRegister(gv)
		return gv
	}
	return promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: name,
		Help: help,
	}, labels)
}

func registerRatioCollector(
	m *metrics, name, help string, reg *prometheus.Registry,
	calcFn func(c *carrierAtomicCounters) float64,
) {
	rc := &ratioCollector{
		desc:   prometheus.NewDesc(name, help, counterKey{}.labelNames(), nil),
		m:      m,
		calcFn: calcFn,
	}
	if reg != nil {
		reg.MustRegister(rc)
	} else {
		prometheus.MustRegister(rc)
	}
}

func (m *metrics) Request(
	carrier, uaType, sourceCountry, destinationCountry,
	callerHost, calledHost, iface, direction string, in []byte,
) {
	defer m.sipPacketsTotal.Inc()

	switch {
	case bytes.Equal(in, []byte("PUBLISH")):
		m.requestPublishTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("PRACK")):
		m.requestPrackTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("NOTIFY")):
		m.requestNotifyTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("SUBSCRIBE")):
		m.requestSubscribeTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("REFER")):
		m.requestReferTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("INFO")):
		m.requestInfoTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("UPDATE")):
		m.requestUpdateTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("REGISTER")):
		m.requestRegisterTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("OPTIONS")):
		m.requestOptionsTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("CANCEL")):
		m.requestCancelTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("BYE")):
		m.requestByeTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("ACK")):
		m.requestACKTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	case bytes.Equal(in, []byte("INVITE")):
		m.requestInviteTotal.WithLabelValues(
			carrier, uaType, sourceCountry, direction,
			destinationCountry, callerHost, calledHost, iface,
		).Inc()
		m.requestInvite3xxTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Add(0)
		m.getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction).inviteTotal.Add(1)
	case bytes.Equal(in, []byte("MESSAGE")):
		m.requestMessageTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	default:
		zap.L().Warn("unknown request", zap.ByteString("in", in))
	}
}

func (m *metrics) Reinvite(carrier, uaType, sourceCountry, direction string) {
	defer m.sipPacketsTotal.Inc()
	m.requestReinviteTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
}

func (m *metrics) Response(carrier, uaType, sourceCountry, direction string, in []byte, isInviteResponse bool) {
	defer m.sipPacketsTotal.Inc()

	m.incrementStatusCodeCounter(carrier, uaType, sourceCountry, direction, in)

	if isInviteResponse && len(in) == 3 && in[0] == '3' {
		m.getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction).invite3xxTotal.Add(1)
		m.requestInvite3xxTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	}

	if isInviteResponse && isEffectiveResponse(in) {
		m.getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction).inviteEffectiveTotal.Add(1)
	}

	if isInviteResponse && isIneffectiveResponse(in) {
		m.getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction).inviteIneffectiveTotal.Add(1)
		m.iss.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	}
}

func (m *metrics) incrementStatusCodeCounter(carrier, uaType, sourceCountry, direction string, in []byte) {
	counter, ok := m.statusCounters[string(in)]
	if ok {
		counter.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
		return
	}
	zap.L().Warn("unknown response", zap.ByteString("in", in))
}

func (m *metrics) ResponseWithMetrics(
	carrier, uaType, sourceCountry, direction string,
	status []byte, isInviteResponse, is200OK bool,
) {
	m.Response(carrier, uaType, sourceCountry, direction, status, isInviteResponse)

	if isInviteResponse && is200OK {
		m.getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction).invite200OKTotal.Add(1)
	}
}

func (m *metrics) Invite200OK(
	carrier, uaType, sourceCountry, destinationCountry, callerHost, calledHost, iface, direction string,
) {
	m.requestInvite200OKTotal.WithLabelValues(
		carrier, uaType, sourceCountry, direction, destinationCountry, callerHost, calledHost, iface,
	).Inc()
}

func (m *metrics) SessionCompleted(carrier, uaType, sourceCountry, direction string) {
	m.getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction).sessionCompletedTotal.Add(1)
	m.sdc.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
}

func (m *metrics) RegisterSuccess(carrier, uaType, sourceCountry, direction string) {
	m.registerSuccessTotal.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
	m.getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction).registerSuccessTotal.Add(1)
}

func (m *metrics) RegisterFailure(carrier, uaType, sourceCountry, direction, code string) {
	m.registerFailureTotal.WithLabelValues(carrier, uaType, sourceCountry, direction, code).Inc()
	if isRegisterChallenge(code) || isRedirectStatus(code) {
		return
	}
	m.getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction).registerFailureTotal.Add(1)
}

func (m *metrics) RegisterCountryChange(carrier, sourceCountry, direction string) {
	m.registerCountryChange.WithLabelValues(carrier, sourceCountry, direction).Inc()
}

func (m *metrics) RegisterScan(carrier, sourceCountry, direction string) {
	m.registerScanTotal.WithLabelValues(carrier, sourceCountry, direction).Inc()
}

func (m *metrics) InviteBurst(carrier, sourceCountry, direction string) {
	m.inviteBurstTotal.WithLabelValues(carrier, sourceCountry, direction).Inc()
}

func (m *metrics) FasCall(carrier, uaType, sourceCountry, direction string) {
	m.fasCalls.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
}

func (m *metrics) SIPRetransmission(carrier, uaType, sourceCountry, direction, method string) {
	m.sipRetransmission.WithLabelValues(carrier, uaType, sourceCountry, direction, method).Inc()
}

func (m *metrics) UpdateShortCalls(carrier, uaType, sourceCountry, direction string, duration time.Duration) {
	if duration <= 0 {
		return
	}
	for _, threshold := range []struct {
		label string
		limit time.Duration
	}{
		{"20", shortCallThreshold20},
		{"60", shortCallThreshold60},
		{"180", shortCallThreshold180},
	} {
		if duration < threshold.limit {
			m.shortCalls.WithLabelValues(carrier, uaType, sourceCountry, direction, threshold.label).Inc()
		}
	}
}

func (m *metrics) UpdateBillableSeconds(carrier, destinationCountry, direction string, duration time.Duration) {
	if duration <= 0 {
		return
	}
	m.billableSeconds.WithLabelValues(carrier, destinationCountry, direction).Add(duration.Seconds())
}

func isRegisterChallenge(code string) bool {
	return code == "401" || code == "407"
}

func isRedirectStatus(code string) bool {
	return len(code) > 0 && code[0] == '3'
}

func (m *metrics) UpdateSPD(carrier, uaType, sourceCountry, direction string, duration time.Duration) {
	if duration < 0 {
		return
	}
	m.spd.WithLabelValues(carrier, uaType, sourceCountry, direction).Observe(duration.Seconds())
}

func (m *metrics) UpdateRRD(carrier, uaType, sourceCountry, direction string, delayMs float64) {
	if delayMs < 0 {
		return
	}
	m.rrd.WithLabelValues(carrier, uaType, sourceCountry, direction).Observe(delayMs)
}

func (m *metrics) UpdateTTR(carrier, uaType, sourceCountry, direction string, delayMs float64) {
	if delayMs < 0 {
		return
	}
	m.ttr.WithLabelValues(carrier, uaType, sourceCountry, direction).Observe(delayMs)
}

func (m *metrics) UpdatePDD(carrier, uaType, sourceCountry, direction string, delayMs float64) {
	if delayMs < 0 {
		return
	}
	m.pdd.WithLabelValues(carrier, uaType, sourceCountry, direction).Observe(delayMs)
}

func (m *metrics) UpdateORD(carrier, uaType, sourceCountry, direction string, delayMs float64) {
	if delayMs < 0 {
		return
	}
	m.ord.WithLabelValues(carrier, uaType, sourceCountry, direction).Observe(delayMs)
}

func (m *metrics) UpdateLRD(carrier, uaType, sourceCountry, direction string, delayMs float64) {
	if delayMs < 0 {
		return
	}
	m.lrd.WithLabelValues(carrier, uaType, sourceCountry, direction).Observe(delayMs)
}

func (m *metrics) UpdatePBD(carrier, uaType, sourceCountry, direction string, delayMs float64) {
	if delayMs < 0 {
		return
	}
	m.pbd.WithLabelValues(carrier, uaType, sourceCountry, direction).Observe(delayMs)
}

func (m *metrics) UpdateSession(carrier, uaType, sourceCountry, direction string, size int) {
	m.sessions.WithLabelValues(carrier, uaType, sourceCountry, direction).Set(float64(size))
}

func setGaugeFromCounts(
	gv *prometheus.GaugeVec,
	prevKeys *map[string][]string,
	counts []LabeledCount,
	labelNames []string,
) {
	current := make(map[string][]string, len(counts))
	for _, lc := range counts {
		vals := make([]string, len(labelNames))
		for i, name := range labelNames {
			vals[i] = lc.Labels[name]
		}
		key := strings.Join(vals, "\x00")
		current[key] = vals
		gv.WithLabelValues(vals...).Set(float64(lc.Count))
	}
	for key, vals := range *prevKeys {
		if _, ok := current[key]; !ok {
			gv.WithLabelValues(vals...).Set(0)
		}
	}
	*prevKeys = current
}

func (m *metrics) UpdateSessions(counts []LabeledCount) {
	setGaugeFromCounts(m.sessions, &m.prevSessionKeys, counts,
		[]string{"carrier", "ua_type", "source_country", "direction"})

	m.sessionsLimitsMu.RLock()
	limits := m.sessionsLimits
	m.sessionsLimitsMu.RUnlock()

	if len(limits) == 0 {
		return
	}

	carrierTotals := make(map[string]float64)
	for _, lc := range counts {
		carrierTotals[lc.Labels["carrier"]] += float64(lc.Count)
	}

	for carrier, limit := range limits {
		if limit <= 0 {
			continue
		}
		active := carrierTotals[carrier]
		util := active / float64(limit) * maxUtilizationPercent
		if util > maxUtilizationPercent {
			util = maxUtilizationPercent
		}
		m.sessionsLimit.WithLabelValues(carrier).Set(float64(limit))
		m.sessionsUtilization.WithLabelValues(carrier).Set(util)
	}
}

func (m *metrics) SetSessionsLimits(limits map[string]int) {
	m.sessionsLimitsMu.Lock()
	defer m.sessionsLimitsMu.Unlock()
	m.sessionsLimits = limits
}

func (m *metrics) UpdateActiveRegistrations(counts []LabeledCount) {
	setGaugeFromCounts(m.activeRegistrations, &m.prevActiveRegKeys, counts,
		[]string{"carrier", "ua_type", "source_country", "direction"})
}

func (m *metrics) SystemError() {
	m.systemErrorTotal.Inc()
}

func (m *metrics) UpdateVQReport(carrier, uaType, sourceCountry, direction string, report *vq.SessionReport) {
	for _, vm := range m.vqTable {
		if report.Present[vm.key] {
			vm.hist.WithLabelValues(carrier, uaType, sourceCountry, direction).Observe(vm.val(report))
		}
	}
	m.vqReports.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
}

func (m *metrics) BindRTPMetrics(carrier, uaType, codec, sourceCountry, direction, leg string) RTPMetricser {
	// Give rate() a baseline before the first sequence gap.
	m.rtpLost.WithLabelValues(carrier, uaType, codec, sourceCountry, direction, leg)
	return &boundRTPMetrics{
		packets: m.rtpPackets.WithLabelValues(carrier, uaType, codec, sourceCountry, direction, leg),
		pdv:     m.rtpPDV.WithLabelValues(carrier, uaType, codec, sourceCountry, direction),
	}
}

func (m *boundRTPMetrics) UpdateRTPPackets() {
	m.packets.Inc()
}

func (m *boundRTPMetrics) UpdateRTPPDV(pdvMs float64) {
	m.pdv.Observe(pdvMs)
}

func (m *metrics) UpdateRTPPackets(carrier, uaType, codec, sourceCountry, direction, leg string) {
	m.rtpPackets.WithLabelValues(carrier, uaType, codec, sourceCountry, direction, leg).Inc()
}

func (m *metrics) UpdateRTPLoss(carrier, uaType, codec, sourceCountry, direction, leg string, lost uint64) {
	if lost == 0 {
		return
	}
	m.rtpLost.WithLabelValues(carrier, uaType, codec, sourceCountry, direction, leg).Add(float64(lost))
}

func (m *metrics) UpdateRTPDuplicates(carrier, uaType, codec, sourceCountry, direction string) {
	m.rtpDuplicate.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Inc()
}

func (m *metrics) UpdateRTPOutOfOrder(carrier, uaType, codec, sourceCountry, direction string) {
	m.rtpOutOfOrder.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Inc()
}

func (m *metrics) UpdateRTPJitter(carrier, uaType, codec, sourceCountry, direction, leg string, jitterMs float64) {
	m.rtpJitter.WithLabelValues(carrier, uaType, codec, sourceCountry, direction, leg).Observe(jitterMs)
}

func (m *metrics) UpdateRTPPDV(carrier, uaType, codec, sourceCountry, direction string, pdvMs float64) {
	m.rtpPDV.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(pdvMs)
}

func (m *metrics) UpdateRTCPJitter(carrier, uaType, codec, sourceCountry, direction string, jitterMs float64) {
	m.rtcpJitter.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(jitterMs)
}

func (m *metrics) UpdateRTCPLossFraction(
	carrier, uaType, codec, sourceCountry, direction string,
	fractionPercent float64,
) {
	m.rtcpLossFraction.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(fractionPercent)
}

// UpdateRTCPCumulativeLoss records the increase in endpoint-reported cumulative
// packet loss since the previous RR for the SSRC. lostDelta is the difference
// between the current RR's cumulative-lost field and the previous one; passing
// the raw cumulative total double-counts. A zero delta is ignored (no empty series).
func (m *metrics) UpdateRTCPCumulativeLoss(
	carrier, uaType, codec, sourceCountry, direction string,
	lostDelta uint64,
) {
	if lostDelta == 0 {
		return
	}
	m.rtcpCumulativeLoss.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Add(float64(lostDelta))
}

func (m *metrics) UpdateRTCPRTT(carrier, uaType, codec, sourceCountry, direction string, rttMs float64) {
	m.rtcpRTT.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(rttMs)
}

func (m *metrics) UpdateRTCPReport(carrier, uaType, sourceCountry, direction, reportType string) {
	m.rtcpReports.WithLabelValues(carrier, uaType, sourceCountry, direction, reportType).Inc()
}

// UpdateRTCPOrphan counts an RTCP report block whose SSRC could not be
// correlated to a tracked RTP stream (uncorrelated/orphan). Label-less because
// the stream — and thus its carrier/codec context — is unknown.
func (m *metrics) UpdateRTCPOrphan() {
	m.rtcpOrphanReports.Inc()
}

func (m *metrics) RTPKernelTimestampMissing() {
	m.rtpKernelTimestampMissing.Inc()
}

func (m *metrics) UpdateRTPMOS(carrier, uaType, codec, sourceCountry, direction, leg string, mos float64) {
	m.rtpMOS.WithLabelValues(carrier, uaType, codec, sourceCountry, direction, leg).Observe(mos)
}

func (m *metrics) UpdateRTPMOSVariants(
	carrier, uaType, codec, sourceCountry, direction string,
	f1, f2, adapt float64,
) {
	m.rtpMOSF1.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(f1)
	m.rtpMOSF2.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(f2)
	m.rtpMOSAdaptive.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(adapt)
}

func (m *metrics) UpdateRTPRFactor(carrier, uaType, codec, sourceCountry, direction string, rFactor float64) {
	m.rtpRFactor.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(rFactor)
}

func (m *metrics) UpdateRTPLossDistribution(
	carrier, uaType, codec, sourceCountry, direction string,
	burstDensity, gapDensity float64,
) {
	m.rtpBurstLoss.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(burstDensity)
	m.rtpGapLoss.WithLabelValues(carrier, uaType, codec, sourceCountry, direction).Observe(gapDensity)
}

func (m *metrics) UpdateRTPActiveStreams(counts []LabeledCount) {
	setGaugeFromCounts(m.rtpActiveStreams, &m.prevRTPKeys, counts,
		[]string{"carrier", "ua_type", "codec", "source_country", "direction"})
}

func (m *metrics) RTPAliasLearned(carrier, direction, mismatchType string) {
	m.rtpEndpointMismatch.WithLabelValues(carrier, direction, mismatchType).Inc()
	m.rtpAliasActive.WithLabelValues(carrier, direction).Inc()
}

func (m *metrics) RTPAliasReleased(carrier, direction string) {
	m.rtpAliasActive.WithLabelValues(carrier, direction).Dec()
}

func (m *metrics) InitRTPLegOutcomes(carrier, uaType, sourceCountry, direction, leg string) {
	m.rtpLegOutcomes.WithLabelValues(carrier, uaType, sourceCountry, direction, leg, "observed")
	m.rtpLegOutcomes.WithLabelValues(carrier, uaType, sourceCountry, direction, leg, "missing")
}

func (m *metrics) RTPLegOutcome(carrier, uaType, sourceCountry, direction, leg string, observed bool) {
	result := "missing"
	if observed {
		result = "observed"
	}
	m.rtpLegOutcomes.WithLabelValues(carrier, uaType, sourceCountry, direction, leg, result).Inc()
}

func (m *metrics) OneWayCall(carrier, uaType, sourceCountry, direction string) {
	m.rtpOneWayCalls.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
}

func (m *metrics) MissingRTP(carrier, uaType, sourceCountry, direction string) {
	m.sessionsMissingRTP.WithLabelValues(carrier, uaType, sourceCountry, direction).Inc()
}

func isEffectiveResponse(code []byte) bool {
	return bytes.Equal(code, []byte("200")) ||
		bytes.Equal(code, []byte("480")) ||
		bytes.Equal(code, []byte("486")) ||
		bytes.Equal(code, []byte("600")) ||
		bytes.Equal(code, []byte("603"))
}

func isIneffectiveResponse(code []byte) bool {
	return bytes.Equal(code, []byte("408")) ||
		bytes.Equal(code, []byte("500")) ||
		bytes.Equal(code, []byte("503")) ||
		bytes.Equal(code, []byte("504"))
}

func (m *metrics) registerBuildInfo(reg *prometheus.Registry) {
	buildInfo := prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name:        "sip_exporter_build_info",
		Help:        "Build information",
		ConstLabels: prometheus.Labels{"version": version.Version},
	}, func() float64 { return 1 })
	if reg != nil {
		reg.MustRegister(buildInfo)
	} else {
		promauto.NewGaugeFunc(prometheus.GaugeOpts{
			Name:        "sip_exporter_build_info",
			Help:        "Build information",
			ConstLabels: prometheus.Labels{"version": version.Version},
		}, func() float64 { return 1 })
	}
}

func (m *metrics) getOrCreateCarrierCounters(carrier, uaType, sourceCountry, direction string) *carrierAtomicCounters {
	key := counterKey{Carrier: carrier, UAType: uaType, Country: sourceCountry, Direction: direction}
	if v, ok := m.carrierCounters.Load(key); ok {
		c, _ := v.(*carrierAtomicCounters)
		return c
	}
	c := &carrierAtomicCounters{}
	actual, _ := m.carrierCounters.LoadOrStore(key, c)
	result, _ := actual.(*carrierAtomicCounters)
	return result
}
