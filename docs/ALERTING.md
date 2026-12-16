# SIP Exporter Alerting Guide

This guide provides pre-configured alerting examples for monitoring SIP infrastructure with the SIP Exporter.

## Quick Start

### Manual Setup

1. Copy [`examples/prometheus-recording-rules.yml`](../examples/prometheus-recording-rules.yml) and [`examples/prometheus-alerts.yml`](../examples/prometheus-alerts.yml) into the directory loaded by your Prometheus-compatible rule engine
2. Import Grafana dashboard JSON
3. Configure Alertmanager receiver (Slack/PagerDuty/Email)
4. Adjust alert thresholds after observing normal traffic

## Recording Rules

`examples/prometheus-recording-rules.yml` provides 5-minute precomputed signals for INVITE rate,
SER, ASR, RTP packet loss, dialogs missing RTP, and kernel socket drops. Load it as a Prometheus
rule file, for example with `rule_files: ["/etc/prometheus/rules/*.yml"]`, then validate it with:

```bash
promtool check rules /etc/prometheus/rules/prometheus-recording-rules.yml
```

The SIP and RTP records retain only `instance`, `carrier`, and `direction`; endpoint, country,
codec, and user-agent labels are aggregated away. Socket-drop records retain `instance` and `iface`,
the only dimensions exposed by their source metrics. These are recording rules, not alerts: they do
not set thresholds and do not replace the raw `sip_exporter_*` metrics.

## Production Alert Pack

`examples/prometheus-alerts.yml` is the conservative starting pack for a production sensor. It
requires `prometheus-recording-rules.yml` to be loaded first and a scrape target whose `job` label is
`sip-exporter`. Validate both files before reloading the rule engine:

```bash
promtool check rules /etc/prometheus/rules/prometheus-recording-rules.yml
promtool check rules /etc/prometheus/rules/prometheus-alerts.yml
```

The pack covers exporter availability, kernel socket drops, userspace RTP drops, internal channel
saturation, degraded SER, RTP loss, missing RTP, and one-way RTP. Any sustained userspace RTP drops,
the 1% socket-drop, 80% channel, 90% SER, and 5% RTP/media failure thresholds, and the traffic floor
are initial settings to validate against your traffic, not universal SLOs. Observe at least seven days of normal traffic before
changing them. The one-way counter excludes RTP that follows a clear one-way SDP agreement.
Before escalating, check paging, IVR and voicemail calls that advertise `sendrecv` or have
incomplete SDP. Compare the rate before and after the upgrade when reviewing thresholds.

Every alert links to this section and states the symptom with a likely cause. Use raw
`sip_exporter_*` metrics and the dashboard to distinguish a network problem from incomplete capture.

For missing/one-way RTP, the denominator is **all completed sessions** (`sdc_total`), including expiry, not only SDP dialogs. Their traffic floor is 0.1 completions/s; the SER floor is 0.1 INVITEs/s. Investigate capture drops before interpreting media alerts.

## Prometheus Alert Rules

The following snippets are additional examples, not a continuation of the production file. Select the rules you need and place them under `groups[].rules` in a separate YAML file. Do not load duplicate alert names. Adapt thresholds and receivers to your network and replace placeholder runbook URLs.

Executable examples are checked with `make test-docs-promql` (Go + Docker, image `prom/prometheus:v3.13.0`). It extracts rules and queries from both language versions and evaluates them against time-series fixtures.

### Critical Alerts

```yaml
groups:
  - name: sip_exporter
    interval: 30s
    rules:
      - alert: SIPExporterDown
        expr: up{job="sip-exporter"} == 0
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "SIP Exporter is down"
          description: "SIP Exporter instance {{ $labels.instance }} has been down for more than 1 minute."

      - alert: SIPHighServerErrorRate
        expr: |
          sip_exporter_isa > 50
          and on (job, instance, carrier, ua_type, source_country, direction)
            sum by (job, instance, carrier, ua_type, source_country, direction)
              (rate(sip_exporter_invite_total[5m])) >= 0.1
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "High SIP server error rate"
          description: "ISA is {{ $value | printf \"%.2f\" }}%. Over half of INVITEs result in server errors (408/500/503/504). Possible causes: server overload, downstream failure, misconfiguration, or DDoS."
          runbook_url: "https://wiki.example.com/runbooks/sip-high-server-error-rate"

      - alert: SIPSessionEstablishmentCritical
        expr: |
          sip_exporter_ser < 20
          and on (instance, carrier, ua_type, source_country, direction)
            sum by (instance, carrier, ua_type, source_country, direction)
              (rate(sip_exporter_invite_total[5m])) >= 0.1
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: "SER critically low"
          description: "Session Establishment Ratio is {{ $value | printf \"%.1f\" }}%. Most calls are failing to establish."
          runbook_url: "https://wiki.example.com/runbooks/sip-ser-low"
```

> **Note:** The `runbook_url` values above (and throughout this guide) are illustrative placeholders using the example host `wiki.example.com`. Replace them with your operator's real runbook location before deploying.

### Warning Alerts

```yaml
      - alert: SIPAuthFailuresHigh
        expr: rate(sip_exporter_401_total[5m]) > 10
        for: 3m
        labels:
          severity: warning
        annotations:
          summary: "High authentication failure rate"
          description: "401 Unauthorized rate is {{ $value | printf \"%.2f\" }}/s. Possible brute-force attack or misconfigured clients."

      - alert: SIPRegistrationSlow
        expr: histogram_quantile(0.95, sum(rate(sip_exporter_rrd_bucket[5m])) by (le)) > 500
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Slow SIP registration times"
          description: "95th percentile registration delay is {{ $value | printf \"%.0f\" }}ms. Network or registrar performance issues."

      - alert: SIPSessionEstablishmentLow
        expr: |
          (sip_exporter_ser < 50 and sip_exporter_ser >= 20)
          and on (instance, carrier, ua_type, source_country, direction)
            sum by (instance, carrier, ua_type, source_country, direction)
              (rate(sip_exporter_invite_total[5m])) >= 0.1
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "SER below threshold"
          description: "Session Establishment Ratio is {{ $value | printf \"%.1f\" }}%. Call quality may be degraded."

      - alert: SIPForbiddenHigh
        expr: rate(sip_exporter_403_total[5m]) > 5
        for: 3m
        labels:
          severity: warning
        annotations:
          summary: "High forbidden response rate"
          description: "403 Forbidden rate is {{ $value | printf \"%.2f\" }}/s. Check user permissions and ACL configurations."

      - alert: SIPServerErrorHigh
        expr: rate(sip_exporter_500_total[5m]) > 5
        for: 3m
        labels:
          severity: warning
        annotations:
          summary: "High server error rate"
          description: "500 Server Error rate is {{ $value | printf \"%.2f\" }}/s. SIP server may be overloaded or misconfigured."

      - alert: SIPStaleDialogsHigh
        expr: |
          (
            sum by (carrier) (sip_exporter_sessions)
            / on (carrier)
              sum by (carrier) (increase(sip_exporter_invite_200_total[30m]))
          ) * 100 > 50
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "High ratio of stale SIP dialogs"
          description: "More than half of sessions established in the last 30 minutes are still active on carrier {{ $labels.carrier }}. Possible Session-Expires timeout issues or missing BYE messages."

      - alert: SIPRetransmissionRateHigh
        expr: |
          sum by (carrier) (rate(sip_exporter_sip_retransmission_total[5m]))
          / on (carrier)
            sum by (carrier) (rate(sip_exporter_invite_total[5m]))
          * 100 > 10
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High SIP retransmission rate"
          description: "More than 10% of INVITE requests are retransmissions on carrier {{ $labels.carrier }}. Indicates packet loss on UDP transport or unresponsive SIP server."

      - alert: ShortCallsSpike
        expr: |
          sum by (carrier) (rate(sip_exporter_short_calls_total{threshold="20"}[5m]))
          / on (carrier)
            sum by (carrier) (rate(sip_exporter_sdc_total[5m]))
          * 100 > 30
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "Spike in short calls (< 20s)"
          description: "More than 30% of completed sessions on carrier {{ $labels.carrier }} are shorter than 20 seconds. Possible call quality issues, abandoned calls, or toll fraud."
```

### Registration Health Alerts

The low-success rule uses terminal outcomes over the last five minutes: 200 OK and failures excluding 401/407 and 3xx. Without terminal outcomes it does not fire. A 401/407 challenge is a normal digest-auth step and does not by itself prove brute force.

```yaml
      - alert: SIPRegistrationSuccessLow
        expr: |
          100 * (
            sum by (job, instance, carrier, ua_type, source_country, direction) (rate(sip_exporter_register_success_total[5m]))
            or 0 * sum by (job, instance, carrier, ua_type, source_country, direction) (rate(sip_exporter_register_failure_total{code!~"401|407|3.."}[5m]))
          ) / (
            (sum by (job, instance, carrier, ua_type, source_country, direction) (rate(sip_exporter_register_success_total[5m]))
              or 0 * sum by (job, instance, carrier, ua_type, source_country, direction) (rate(sip_exporter_register_failure_total{code!~"401|407|3.."}[5m])))
            + (sum by (job, instance, carrier, ua_type, source_country, direction) (rate(sip_exporter_register_failure_total{code!~"401|407|3.."}[5m]))
              or 0 * sum by (job, instance, carrier, ua_type, source_country, direction) (rate(sip_exporter_register_success_total[5m])))
          ) < 80
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Low registration success ratio"
          description: "REGISTER success ratio is {{ $value | printf \"%.1f\" }}% (below 80%). Clients are failing to register — check registrar health, credentials, or ACLs. Note: 401/407 challenges and 3xx redirects are excluded; the calculation window is five minutes."

      - alert: SIPRegistrationBruteForce
        expr: sum by (carrier, ua_type, source_country) (rate(sip_exporter_register_failure_total{code="401"}[5m])) > 10
        for: 3m
        labels:
          severity: warning
        annotations:
          summary: "Possible SIP registration brute-force"
          description: "REGISTER 401 Unauthorized rate is {{ $value | printf \"%.2f\" }}/s. A flood of failed authentications against the registrar — consider fail2ban or rate-limiting. (REGISTER-specific; distinct from the generic 401 alert.)"

      - alert: SIPRegistrationDrop
        expr: sum(sip_exporter_active_registrations) < 5
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "Active registrations critically low"
          description: "Only {{ $value | printf \"%.0f\" }} active registrations. Mass deregistration may indicate registrar outage or network partition."
```

> **401 vs `register_failure_total{code="401"}`:** The generic `sip_exporter_401_total` counts 401s across **all** methods (INVITE auth challenges + REGISTER challenges). `sip_exporter_register_failure_total{code="401"}` is **REGISTER-only**, giving a cleaner brute-force signal. The success-ratio alert uses `register_success_ratio`, which excludes 401/407 from its denominator.

### Fraud Detection Alerts

Event counters are created lazily. The examples handle both five-minute increases and newly observed positive series with the same labels. After monitoring recovers, an old series can also appear new: corroborate event timing separately. Any recorded kernel/userspace drops suppress FAS only on the same `job, instance`.

These alerts detect suspicious SIP patterns: account takeover, registration enumeration, and INVITE flooding. See `docs/fraud-detection.md` for full configuration details.

```yaml
      - alert: SIPRegistrationCountryChange
        expr: |
          increase(sip_exporter_register_country_change_total[5m]) > 0
          or
          (sip_exporter_register_country_change_total > 0
            unless sip_exporter_register_country_change_total offset 5m)
        for: 0m
        labels:
          severity: warning
        annotations:
          summary: "Registration country change detected"
          description: "A user re-registered from a different country on {{ $labels.carrier }} ({{ $labels.source_country }}). Possible account takeover."

      - alert: SIPRegistrationScan
        expr: |
          (increase(sip_exporter_register_scan_total[5m]) > 0)
          or
          (sip_exporter_register_scan_total > 0 unless sip_exporter_register_scan_total offset 5m)
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "Registration scan attack detected"
          description: "Single IP is registering many different accounts on {{ $labels.carrier }} from {{ $labels.source_country }}. Possible credential stuffing or enumeration."

      - alert: SIPInviteBurst
        expr: |
          (increase(sip_exporter_invite_burst_total[5m]) > 0)
          or
          (sip_exporter_invite_burst_total > 0 unless sip_exporter_invite_burst_total offset 5m)
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "INVITE burst detected"
          description: "Single IP is sending an unusually high rate of INVITEs on {{ $labels.carrier }} from {{ $labels.source_country }}. Possible toll fraud, DDoS, or traffic pump."

      - alert: SIPFalseAnswerSupervision
        expr: |
          (
            (increase(sip_exporter_fas_calls_total[5m]) > 0)
            or
            (sip_exporter_fas_calls_total > 0 unless sip_exporter_fas_calls_total offset 5m)
          )
          unless on (job, instance)
          (
            rate(sip_exporter_rtp_dropped_total[5m]) > 0
            or rate(sip_exporter_socket_packets_dropped_total[5m]) > 0
          )
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "False Answer Supervision suspected"
          description: "Answered calls on {{ $labels.carrier }} (ua_type={{ $labels.ua_type }}, {{ $labels.source_country }}, {{ $labels.direction }}) carried no answer-side RTP within the configured wait or after the independent 3-second BYE floor. Possible billing fraud. Suppressed when this sensor reports kernel or userspace drops. Check sip_exporter_rtp_dropped_total and one-way-media endpoints (voicemail/IVR) before acting."

      - alert: SIPSessionCapacityExhaustion
        expr: sip_exporter_sessions_utilization > 90
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Session capacity near exhaustion"
          description: "Carrier {{ $labels.carrier }} is at {{ $value | printf \"%.0f\" }}% of its configured session limit. Plan capacity expansion or investigate traffic surge."
```

### Voice Quality Alerts (RFC 6035)

These alerts monitor voice quality metrics extracted from SIP PUBLISH/NOTIFY with `Content-Type: application/vq-rtcpxr` (RFC 6035).

```yaml
      - alert: SIPVoiceQualityMOSLow
        expr: |
          rate(sip_exporter_vq_mos_lq_sum[5m]) / rate(sip_exporter_vq_mos_lq_count[5m]) < 3.5
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Low voice quality (MOS)"
          description: "Average MOS Listening Quality is {{ $value | printf \"%.1f\" }}. Voice quality is degraded — check network, codec, or endpoint issues."

      - alert: SIPVoiceQualityMOSCritical
        expr: |
          rate(sip_exporter_vq_mos_lq_sum[5m]) / rate(sip_exporter_vq_mos_lq_count[5m]) < 3.0
        for: 3m
        labels:
          severity: critical
        annotations:
          summary: "Critical voice quality (MOS below 3.0)"
          description: "Average MOS Listening Quality is {{ $value | printf \"%.1f\" }}. Users are experiencing poor call quality. Investigate network packet loss, jitter, or codec mismatch immediately."

      - alert: SIPVoiceQualityPacketLossHigh
        expr: |
          rate(sip_exporter_vq_nlr_percent_sum[5m]) / rate(sip_exporter_vq_nlr_percent_count[5m]) > 2
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High network packet loss"
          description: "Average network packet loss rate is {{ $value | printf \"%.1f\" }}%. Packet loss above 2% degrades voice quality. Check network congestion and QoS configuration."

      - alert: SIPVoiceQualityPacketLossCritical
        expr: |
          rate(sip_exporter_vq_nlr_percent_sum[5m]) / rate(sip_exporter_vq_nlr_percent_count[5m]) > 5
        for: 3m
        labels:
          severity: critical
        annotations:
          summary: "Critical network packet loss"
          description: "Average network packet loss rate is {{ $value | printf \"%.1f\" }}%. Severe packet loss is causing unacceptable voice quality. Immediate network investigation required."

      - alert: SIPVoiceQualityJitterHigh
        expr: |
          histogram_quantile(0.95, sum(rate(sip_exporter_vq_iaj_ms_bucket[5m])) by (le)) > 50
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High interarrival jitter"
          description: "95th percentile interarrival jitter is {{ $value | printf \"%.1f\" }}ms. High jitter causes audio artifacts. Check network queueing and jitter buffer configuration."
```

### RTP Media Alerts

These alerts monitor real-time RTP stream quality (jitter, packet loss, MOS) measured passively from RTP headers (RFC 3550). Metrics are labeled by `carrier`, `ua_type`, `codec`, `source_country`, and `direction`.

```yaml
      - alert: RTPPacketLossHigh
        expr: |
          sum by (carrier) (rate(sip_exporter_rtp_packets_lost_total[5m]))
          / (
              sum by (carrier) (rate(sip_exporter_rtp_packets_total[5m]))
              + sum by (carrier) (rate(sip_exporter_rtp_packets_lost_total[5m]))
            ) * 100 > 5
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "RTP packet loss above 5%"
          description: "RTP packet loss for carrier {{ $labels.carrier }} is {{ $value | printf \"%.1f\" }}%. Network congestion or QoS misconfiguration may be degrading voice quality."

      - alert: RTPPacketLossCritical
        expr: |
          sum by (carrier) (rate(sip_exporter_rtp_packets_lost_total[5m]))
          / (
              sum by (carrier) (rate(sip_exporter_rtp_packets_total[5m]))
              + sum by (carrier) (rate(sip_exporter_rtp_packets_lost_total[5m]))
            ) * 100 > 10
        for: 3m
        labels:
          severity: critical
        annotations:
          summary: "Critical RTP packet loss above 10%"
          description: "RTP packet loss for carrier {{ $labels.carrier }} is {{ $value | printf \"%.1f\" }}%. Severe media degradation — users experience choppy audio or dropped calls."

      - alert: RTPMOSLow
        expr: |
          sum by (carrier) (rate(sip_exporter_rtp_mos_score_sum[5m]))
          / sum by (carrier) (rate(sip_exporter_rtp_mos_score_count[5m])) < 3.5
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Low RTP MOS score"
          description: "Average RTP MOS for carrier {{ $labels.carrier }} is {{ $value | printf \"%.1f\" }}. E-model quality estimate below 3.5 indicates noticeable degradation."

      - alert: RTPJitterHigh
        expr: |
          histogram_quantile(0.95, sum by (le, carrier) (rate(sip_exporter_rtp_jitter_milliseconds_bucket[5m]))) > 50
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High RTP jitter"
          description: "95th percentile RTP jitter for carrier {{ $labels.carrier }} is {{ $value | printf \"%.1f\" }}ms. Jitter above 50ms causes audio artifacts and jitter buffer overflows."

      - alert: RTPPDVHigh
        expr: |
          histogram_quantile(0.95, sum by (le, carrier) (rate(sip_exporter_rtp_pdv_milliseconds_bucket[5m]))) > 100
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High RTP Packet Delay Variation"
          description: "95th percentile raw PDV for carrier {{ $labels.carrier }} is {{ $value | printf \"%.1f\" }}ms. PDV exposes bursty delay spikes that the smoothed jitter metric averages out — values above 100ms indicate sustained delay variation that can overwhelm jitter buffers."

      # RTCP Endpoint-Reported Alerts (RFC 3550) — what the endpoint experiences.
      - alert: SIPRTCPRoundTripHigh
        expr: |
          histogram_quantile(0.95, sum by (le, carrier) (rate(sip_exporter_rtcp_rtt_milliseconds_bucket[5m]))) > 300
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High RTCP round-trip time"
          description: "95th percentile RTT (from RTCP RR LSR/DLSR) for carrier {{ $labels.carrier }} is {{ $value | printf \"%.0f\" }}ms. High RTT causes echo and conversational difficulty; check routing and queuing."

      - alert: SIPRTCPReportedJitterHigh
        expr: |
          histogram_quantile(0.95, sum by (le, carrier) (rate(sip_exporter_rtcp_jitter_milliseconds_bucket[5m]))) > 50
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High endpoint-reported jitter (RTCP)"
          description: "95th percentile RTCP-reported jitter for carrier {{ $labels.carrier }} is {{ $value | printf \"%.1f\" }}ms. The receiver's own observation exceeds 50ms — its jitter buffer is under stress."

      - alert: SIPRTCPReportedLossHigh
        expr: |
          histogram_quantile(0.95, sum by (le, carrier) (rate(sip_exporter_rtcp_loss_fraction_percent_bucket[5m]))) > 5
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High endpoint-reported loss (RTCP)"
          description: "95th percentile RTCP-reported loss fraction for carrier {{ $labels.carrier }} is {{ $value | printf \"%.1f\" }}%. The receiver reports losing >5% of packets — the most direct QoE signal; check the media path."

      - alert: SIPRTCPReportedLossCritical
        expr: |
          histogram_quantile(0.95, sum by (le, carrier) (rate(sip_exporter_rtcp_loss_fraction_percent_bucket[5m]))) > 10
        for: 3m
        labels:
          severity: critical
        annotations:
          summary: "Critical endpoint-reported loss (RTCP)"
          description: "95th percentile RTCP-reported loss fraction for carrier {{ $labels.carrier }} is {{ $value | printf \"%.1f\" }}%. The receiver reports losing >10% of packets — call quality is severely degraded."

      - alert: SIPRTCPSilence
        expr: |
          (sum by (carrier, ua_type) (rate(sip_exporter_rtp_packets_total[5m])) > 10)
          unless
          (sum by (carrier, ua_type) (rate(sip_exporter_rtcp_reports_total[5m])) > 0)
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "No RTCP received while RTP flows (carrier {{ $labels.carrier }}, ua_type {{ $labels.ua_type }})"
          description: "Optional diagnostic alert: enable it only after confirming that this carrier and endpoint group normally sends SR/RR and both media directions are visible. Zero reports for approximately 15 minutes (a 5-minute rate window plus the 10-minute hold) does not prove an outage: endpoint policy, an SBC/mixer, or capture placement can suppress or rewrite RTCP. Check sip_exporter_rtcp_orphan_reports_total and the capture topology before escalating."
```

### System Health Alerts

These alerts distinguish kernel socket buffer drops (`sip_exporter_socket_packets_dropped_total`) from RTP rejected by userspace packet-batch admission (`sip_exporter_rtp_dropped_total`). Either means the capture is incomplete.

```yaml
      - alert: SIPPacketDropHigh
        expr: rate(sip_exporter_socket_packets_dropped_total[5m]) > 10
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "High packet drop rate"
          description: "Kernel socket is dropping {{ $value | printf \"%.1f\" }} packets/sec. Increase socket buffer or reduce traffic."

      - alert: SIPExporterRTPUserspaceDrops
        expr: rate(sip_exporter_rtp_dropped_total[5m]) > 0
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "SIP Exporter is dropping RTP in userspace"
          description: "RTP packet admission is dropping data in userspace. Treat RTP QoE, FAS, and media-presence signals as incomplete; reduce traffic per sensor or increase processing capacity."
```

### Info Alerts

```yaml
      - alert: SIPRedirectIncrease
        expr: rate(sip_exporter_302_total[10m]) > 2 and increase(sip_exporter_302_total[1h]) > 100
        for: 10m
        labels:
          severity: info
        annotations:
          summary: "Increased redirect responses"
          description: "302 Moved Temporarily rate increased. Users may be migrating to new endpoints."

      - alert: SIPSessionCompletionLow
        expr: sip_exporter_scr < 30 and sip_exporter_scr > 0
        for: 10m
        labels:
          severity: info
        annotations:
          summary: "Low session completion ratio"
          description: "SCR is {{ $value | printf \"%.1f\" }}%. Many sessions are not completing normally (INVITE without BYE)."

      - alert: SIPSessionDurationTooShort
        expr: histogram_quantile(0.95, sum(rate(sip_exporter_spd_bucket[5m])) by (le)) > 0 and histogram_quantile(0.95, sum(rate(sip_exporter_spd_bucket[5m])) by (le)) < 5
        for: 10m
        labels:
          severity: info
        annotations:
          summary: "Very short call duration"
          description: "95th percentile session duration is {{ $value | printf \"%.1f\" }}s. Calls are terminating very quickly, possible media issues or misconfigured dial plans."

      - alert: SIPBillableMinutesSpike
        expr: sum by (destination_country) (rate(sip_exporter_billable_seconds_total[5m]))
              > 3 * sum by (destination_country) (rate(sip_exporter_billable_seconds_total[5m] offset 1h))
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "Traffic minutes spike to {{ $labels.destination_country }}"
          description: "Traffic seconds to {{ $labels.destination_country }} increased >3× compared to 1h ago. Possible traffic surge or fraud."

      - alert: SIPSessionDurationLow
        expr: |
          (
            sum by (job, instance, carrier) (rate(sip_exporter_spd_sum[15m]))
            / sum by (job, instance, carrier) (rate(sip_exporter_spd_count[15m])) < 30
          )
          and on (job, instance, carrier)
            sum by (job, instance, carrier) (rate(sip_exporter_spd_count[15m])) > 0
        for: 15m
        labels:
          severity: warning
        annotations:
          summary: "Short completed sessions on {{ $labels.carrier }}"
          description: "Mean completed SIP session duration is below 30 seconds for 15 minutes. Includes expired sessions; this is not talk time or per-destination ACD."
```

## Grafana Dashboard

### Import Instructions

1. Open Grafana → Dashboards → Import
2. Upload [`examples/grafana-dashboard.json`](../examples/grafana-dashboard.json) or paste its contents
3. Select your Prometheus or VictoriaMetrics datasource
4. Click "Import"

The dashboard includes `$carrier`, `$source_country`, and `$destination_country` variables for per-operator and geographic filtering, with panels for:
- **Overview** — Active sessions, packet rate, INVITE rate, completed sessions
- **RFC 6076 Ratios** — SER, SEER, ISA, SCR, ASR, NER gauges + trend graph
- **Latency Histograms** — RRD, TTR, SPD, ORD, LRD (p50/p95/p99 per carrier)
- **Voice Quality (RFC 6035)** — MOS Listening/Conversational Quality, packet loss (NLR), jitter (IAJ), round trip delay (RTD), R-factor (RLQ/RCQ)
- **RTP Media Analysis** — Active RTP streams, packet rate, packet loss rate, MOS (E-model), jitter p95 — all by codec
- **SIP Traffic** — Request/response rate breakdown by method and status code
- **Registrations** — Active registrations, success ratio, failures by code, fraud signals
- **System Health** — Error rate, ISS rate
- **Traffic Minutes** — Traffic minutes/min by destination (top 10), ACD by destination
- **Geographic Distribution** — Top source/destination countries by INVITE rate (GeoIP-enriched)

Dashboard file: [`examples/grafana-dashboard.json`](../examples/grafana-dashboard.json)

## Alertmanager Examples

### Slack Integration

```yaml
global:
  resolve_timeout: 5m

route:
  group_by: ['alertname', 'severity']
  group_wait: 30s
  group_interval: 5m
  repeat_interval: 4h
  receiver: 'sip-alerts'
  routes:
    - match:
        severity: critical
      receiver: 'sip-critical'

receivers:
  - name: 'sip-alerts'
    slack_configs:
      - channel: '#sip-monitoring'
        send_resolved: true
        title: '{{ .GroupLabels.alertname }}'
        text: |-
          {{ range .Alerts }}
          *Alert:* {{ .Annotations.summary }}
          *Description:* {{ .Annotations.description }}
          *Severity:* {{ .Labels.severity }}
          {{ end }}
        color: '{{ if eq .Status "firing" }}{{ if eq .CommonLabels.severity "critical" }}danger{{ else }}warning{{ end }}{{ else }}good{{ end }}'

  - name: 'sip-critical'
    slack_configs:
      - channel: '#sip-critical'
        send_resolved: true
        title: '🚨 {{ .GroupLabels.alertname }}'
        text: '{{ range .Alerts }}{{ .Annotations.description }}{{ end }}'
        color: 'danger'
```

### PagerDuty Integration

```yaml
receivers:
  - name: 'sip-pagerduty'
    pagerduty_configs:
      - service_key: '<your-pagerduty-integration-key>'
        severity: '{{ .CommonLabels.severity }}'
        description: '{{ .GroupLabels.alertname }}: {{ range .Alerts }}{{ .Annotations.summary }}{{ end }}'
        details:
          firing: '{{ template "pagerduty.default.instances" .Alerts.Firing }}'
          resolved: '{{ template "pagerduty.default.instances" .Alerts.Resolved }}'
          num_firing: '{{ .Alerts.Firing | len }}'
          num_resolved: '{{ .Alerts.Resolved | len }}'
```

### Email Integration

```yaml
global:
  smtp_smarthost: 'smtp.example.com:587'
  smtp_from: 'alertmanager@example.com'
  smtp_auth_username: 'alertmanager@example.com'
  smtp_auth_password: '<password>'

receivers:
  - name: 'sip-email'
    email_configs:
      - to: 'sip-team@example.com'
        send_resolved: true
        headers:
          Subject: '[SIP Alert] {{ .GroupLabels.alertname }}'
        html: |
          <h2>{{ .GroupLabels.alertname }}</h2>
          {{ range .Alerts }}
          <p><strong>Summary:</strong> {{ .Annotations.summary }}</p>
          <p><strong>Description:</strong> {{ .Annotations.description }}</p>
          <p><strong>Severity:</strong> {{ .Labels.severity }}</p>
          <hr>
          {{ end }}
```

## Best Practices

### Scrape Interval

- **Recommended**: 10-15 seconds for production
- **Minimum**: 5 seconds (may increase load)
- **Configuration**:
  ```yaml
  scrape_configs:
    - job_name: 'sip-exporter'
      scrape_interval: 10s
      static_configs:
        - targets: ['localhost:10047']
  ```

### Data Retention

- **Local Prometheus**: 15-30 days typical
- **Long-term storage**: Use Thanos, Cortex, or VictoriaMetrics
- **Configuration**:
  ```bash
  prometheus --storage.tsdb.retention.time=15d
  ```

### Alert Silences

Use alert silences during maintenance windows:

```bash
amtool silence add --duration=2h --comment="Planned maintenance" alertname=SIPHighServerErrorRate
```

### Threshold Tuning

1. **Baseline first**: Monitor metrics for 1-2 weeks before setting thresholds
2. **Traffic patterns**: Account for peak hours vs. off-hours
3. **Gradual tuning**: Start with wider thresholds, narrow over time
4. **Documentation**: Document why each threshold was chosen

### Runbook Integration

Link runbooks to alerts using `runbook_url` annotation:

```yaml
annotations:
  runbook_url: "https://wiki.example.com/runbooks/sip-ser-low"
```

### Multiple Instances

For high availability, run multiple exporter instances:

```yaml
scrape_configs:
  - job_name: 'sip-exporter'
    static_configs:
      - targets:
          - 'sip-exporter-1:10047'
          - 'sip-exporter-2:10047'
```

### Metric Cardinality

Label sets vary by metric; see the [metric reference](METRICS.md). Estimate series separately for each metric from its observed label combinations, including `direction`, `codec`, `iface` or optional host labels where applicable. Histograms also create bucket, sum and count series. Without GeoIP or `carrier.country`, `source_country="unknown"` contributes one country value, not one series for the whole metric.

### Dashboard Organization

Organize dashboards by:
- **Overview**: High-level health (SER, SEER, ISA, SCR)
- **Traffic**: Request/response rates
- **Errors**: Error code breakdown
- **Performance**: RRD, latency metrics
- **Voice Quality**: MOS, packet loss, jitter, R-factor (RFC 6035)
- **RTP Media**: Active streams, packet rate, loss rate, MOS, jitter by codec
