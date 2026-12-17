package sdp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseSessionLevelConnection(t *testing.T) {
	body := []byte("v=0\r\n" +
		"o=- 1 1 IN IP4 10.0.0.1\r\n" +
		"s=-\r\n" +
		"c=IN IP4 10.0.0.1\r\n" +
		"t=0 0\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"a=rtpmap:0 PCMU/8000\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.Equal(t, "10.0.0.1", media[0].IP)
	require.Equal(t, uint16(5004), media[0].Port)
	require.Equal(t, "PCMU", media[0].Codecs[0])
	require.EqualValues(t, 8000, media[0].ClockRates[0])
}

func TestParsePerMediaConnectionOverridesSession(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"c=IN IP4 10.0.0.99\r\n" +
		"a=rtpmap:0 PCMU/8000\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.Equal(t, "10.0.0.99", media[0].IP, "per-media c= must override session-level")
}

func TestParseHoldConnectionSkipped(t *testing.T) {
	body := []byte("c=IN IP4 0.0.0.0\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n")
	media := Parse(body)
	require.Empty(t, media, "0.0.0.0 (hold) must not be registered")
}

func TestParseOriginFallbackWhenNoConnection(t *testing.T) {
	body := []byte("o=- 1 1 IN IP4 10.0.0.7\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.Equal(t, "10.0.0.7", media[0].IP, "must fall back to o= when c= is absent")
}

func TestParseInactiveSkipped(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"a=inactive\r\n")
	media := Parse(body)
	require.Empty(t, media, "a=inactive must not be registered")
}

func TestParseSendOnlyRegistered(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"a=sendonly\r\n")
	media := Parse(body)
	require.Len(t, media, 1, "sendonly (one-way audio) must still be registered")
}

func TestParseVideoIgnored(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"a=rtpmap:0 PCMU/8000\r\n" +
		"m=video 5006 RTP/AVP 31\r\n")
	media := Parse(body)
	require.Len(t, media, 1, "only audio media must be parsed")
	require.Equal(t, uint16(5004), media[0].Port)
}

func TestParseVideoThenAudio(t *testing.T) {
	// video-first SDP (common for video-capable UAs): the audio section after
	// the video section must still be parsed (regression: off-by-one used to skip it).
	body := []byte("c=IN IP4 10.0.0.1\r\n" +
		"m=video 5006 RTP/AVP 31\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"a=rtpmap:0 PCMU/8000\r\n")
	media := Parse(body)
	require.Len(t, media, 1, "audio section after video must be parsed")
	require.Equal(t, uint16(5004), media[0].Port)
}

func TestParseMultipleAudioMedia(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"m=audio 5006 RTP/AVP 8\r\n" +
		"a=rtpmap:8 PCMA/8000\r\n")
	media := Parse(body)
	require.Len(t, media, 2)
	require.Equal(t, uint16(5004), media[0].Port)
	require.Equal(t, uint16(5006), media[1].Port)
}

func TestParseDynamicPayloadFromRtpmap(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\n" +
		"m=audio 5004 RTP/AVP 111\r\n" +
		"a=rtpmap:111 opus/48000/2\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.Equal(t, "opus", media[0].Codecs[111])
	require.EqualValues(t, 48000, media[0].ClockRates[111])
}

func TestParseIPv6Skipped(t *testing.T) {
	body := []byte("c=IN IP6 ::1\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n")
	media := Parse(body)
	require.Empty(t, media, "IPv6 media is not captured by IPv4-only eBPF")
}

func TestParseCaptureAddress(t *testing.T) {
	const (
		origin = "o=- 1 1 IN IP4 10.0.0.7\r\n"
		audio  = "m=audio 5004 RTP/AVP 0\r\n"
		ipv4   = "c=IN IP4 10.0.0.1\r\n"
		ipv6   = "c=IN IP6 ::1\r\n"
		fqdn   = "c=IN IP4 media.example.org\r\n"
	)
	tests := []struct{ name, body string }{
		{"session IPv6", ipv6 + audio},
		{"session FQDN", fqdn + audio},
		{"media IPv6", ipv4 + audio + ipv6},
		{"media FQDN", ipv4 + audio + fqdn},
		{"empty connection", audio + "c=IN IP4"},
		{"range", "m=audio 5010/2 RTP/AVP 0\r\na=rtcp:6000"},
		{"no format", "m=audio 5004 RTP/AVP"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Empty(t, Parse([]byte(origin+tt.body)))
		})
	}
	media := Parse([]byte(origin + ipv6 + audio + ipv4))
	require.Len(t, media, 1)
	require.Equal(t, "10.0.0.1", media[0].IP)
}

func TestParseEmptyBody(t *testing.T) {
	require.Empty(t, Parse(nil))
	require.Empty(t, Parse([]byte("")))
}

func TestParseMulticastConnAddress(t *testing.T) {
	body := []byte("c=IN IP4 224.2.1.1/127/3\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"a=rtpmap:0 PCMU/8000\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.Equal(t, "224.2.1.1", media[0].IP, "multicast TTL/count suffix must be stripped")
}

func TestParseSRTPFingerprint(t *testing.T) {
	body := []byte("v=0\r\no=- 1 1 IN IP4 10.0.0.1\r\ns=-\r\nc=IN IP4 10.0.0.1\r\n" +
		"t=0 0\r\nm=audio 5004 RTP/SAVPF 111\r\na=rtpmap:111 opus/48000/2\r\n" +
		"a=fingerprint:sha-256 AB:CD:01:02\r\na=setup:actpass\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.True(t, media[0].SRTP, "a=fingerprint must set SRTP flag")
}

func TestParseSRTPSDESCrypto(t *testing.T) {
	body := []byte("v=0\r\no=- 1 1 IN IP4 10.0.0.1\r\ns=-\r\nc=IN IP4 10.0.0.1\r\n" +
		"t=0 0\r\nm=audio 5004 RTP/SAVP 0\r\na=rtpmap:0 PCMU/8000\r\n" +
		"a=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:d0RmdmcmVCspeEc3QGZiNWpVLF1hJXBSFRPaaHs=\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.True(t, media[0].SRTP, "a=crypto (SDES-SRTP) must set SRTP flag")
}

func TestParseNoSRTPForPlainRTP(t *testing.T) {
	body := []byte("v=0\r\no=- 1 1 IN IP4 10.0.0.1\r\ns=-\r\nc=IN IP4 10.0.0.1\r\n" +
		"t=0 0\r\nm=audio 5004 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.False(t, media[0].SRTP, "plain RTP must not set SRTP flag")
}

func TestParseRTCPAttributePort(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\n" +
		"m=audio 5004 RTP/AVP 0\r\n" +
		"a=rtpmap:0 PCMU/8000\r\n" +
		"a=rtcp:5005\r\n")
	media := Parse(body)
	require.Len(t, media, 1)
	require.Equal(t, uint16(5004), media[0].Port)
	require.Equal(t, uint16(5005), media[0].RTCPPort, "a=rtcp port must be parsed")
}

func TestParseRTCPAttribute(t *testing.T) {
	tests := []struct {
		name     string
		rtcp     string // full a=rtcp line; empty means absent
		want     uint16
		wantAddr string // unicast RTCP address (RFC 3605); "" when absent/ignored
	}{
		{"port only", "a=rtcp:5005", 5005, ""},
		{"port with IPv4 address (RFC 3605)", "a=rtcp:5006 IN IP4 10.0.0.99", 5006, "10.0.0.99"},
		{"non-numeric port ignored", "a=rtcp:abc", 0, ""},
		{"zero port ignored", "a=rtcp:0", 0, ""},
		{"out-of-range port ignored", "a=rtcp:70000", 0, ""},
		{"attribute absent (rtcp-mux)", "", 0, ""},
		{"IPv6 address ignored (IPv4-only capture)", "a=rtcp:5007 IN IP6 ::1", 5007, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte("c=IN IP4 10.0.0.1\r\n" +
				"m=audio 5004 RTP/AVP 0\r\n" +
				"a=rtpmap:0 PCMU/8000\r\n")
			if tt.rtcp != "" {
				body = append(body, []byte(tt.rtcp+"\r\n")...)
			}
			media := Parse(body)
			require.Len(t, media, 1)
			require.Equal(t, tt.want, media[0].RTCPPort)
			require.Equal(t, tt.wantAddr, media[0].RTCPAddr, "unicast RTCP address (RFC 3605)")
		})
	}
}

// TestParseRTCPMux verifies a=rtcp-mux (RFC 5761) detection, which determines
// whether the exporter registers the adjacent port+1 for legacy RTCP.
func TestParseRTCPMux(t *testing.T) {
	tests := []struct {
		name    string
		attr    string // a=... appended after rtpmap; empty means absent
		wantMux bool
		wantPt  uint16
	}{
		{"rtcp-mux present", "a=rtcp-mux", true, 0},
		{"a=rtcp overrides (no mux)", "a=rtcp:5005", false, 5005},
		{"neither (legacy)", "", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte("c=IN IP4 10.0.0.1\r\n" +
				"m=audio 5004 RTP/AVP 0\r\n" +
				"a=rtpmap:0 PCMU/8000\r\n")
			if tt.attr != "" {
				body = append(body, []byte(tt.attr+"\r\n")...)
			}
			media := Parse(body)
			require.Len(t, media, 1)
			require.Equal(t, tt.wantMux, media[0].RTCPMux)
			require.Equal(t, tt.wantPt, media[0].RTCPPort)
		})
	}
}

func TestMediaDirection(t *testing.T) {
	tests := []struct {
		name, session, section string
		want                   Direction
	}{
		{"default", "", "", SendRecv},
		{"session send", "a=sendonly", "", SendOnly},
		{"session receive", "a=recvonly", "", RecvOnly},
		{"session inactive", "a=inactive", "", Inactive},
		{"resume", "a=inactive", "a=sendrecv", SendRecv},
		{"override", "a=sendonly", "a=recvonly", RecvOnly},
		{"inactive", "a=sendrecv", "a=inactive", Inactive},
		{"conflict", "", "a=sendonly\r\na=recvonly", Unknown},
		{"inactive wins", "", "a=inactive\r\na=sendonly", Inactive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte("c=IN IP4 10.0.0.1\r\n" + tt.session +
				"\r\nm=audio 5004 RTP/AVP 0\r\n" + tt.section + "\r\n")
			media := Parse(body)
			if tt.want == Inactive {
				require.Empty(t, media)
				return
			}
			require.Len(t, media, 1)
			require.Equal(t, tt.want, media[0].Direction)
		})
	}
}

func TestDirectionMediaIndex(t *testing.T) {
	media := Parse([]byte("c=IN IP4 10.0.0.1\r\na=recvonly\r\nm=video 5000 RTP/AVP 96\r\n" +
		"m=audio 0 RTP/AVP 0\r\nm=audio 5002 RTP/AVP 0\r\na=inactive\r\n" +
		"m=audio 5004 RTP/AVP 0\r\na=sendonly\r\nm=audio 5006 RTP/AVP 0\r\n"))
	require.Len(t, media, 2)
	require.Equal(t, 3, media[0].Index)
	require.Equal(t, SendOnly, media[0].Direction)
	require.Equal(t, 4, media[1].Index)
	require.Equal(t, RecvOnly, media[1].Direction)
}

func TestNegotiate(t *testing.T) {
	const (
		send  = "a=sendonly\r\n"
		recv  = "a=recvonly\r\n"
		idle  = "a=inactive\r\n"
		both  = "a=sendrecv\r\n"
		extra = "m=audio 5010 RTP/AVP 0\r\n"
		ipv6  = extra + "c=IN IP6 2001:db8::1\r\n"
	)
	tests := []struct {
		name, offer, answer string
		want                Direction
	}{
		{"default", "", "", SendRecv},
		{"both", both, both, SendRecv},
		{"send", send, recv, SendOnly},
		{"receive", recv, send, RecvOnly},
		{"restricted answer", both, recv, SendOnly},
		{"restricted offer", both, send, RecvOnly},
		{"inactive answer", both, idle, Inactive},
		{"hold sender", send, idle, Inactive},
		{"hold receiver", recv, idle, Inactive},
		{"hold both", idle, idle, Inactive},
		{"both sending", send, send, Unknown},
		{"both receiving", recv, recv, Unknown},
		{"invalid default answer", send, "", Unknown},
		{"invalid explicit answer", recv, both, Unknown},
		{"conflict", send + recv, recv, Unknown},
		{"different index", idle + extra + send, recv, Unknown},
		{"second pair", idle + extra + send, idle + extra + recv, SendOnly},
		{"additional IPv6 pair", send + ipv6, recv + ipv6, SendOnly},
		{"multiple offer", send + extra, recv, Unknown},
		{"multiple answer", send, recv + extra, Unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			offer := []byte("c=IN IP4 10.0.0.1\r\nm=audio 5004 RTP/AVP 0\r\n" + tt.offer)
			answer := []byte("c=IN IP4 10.0.0.2\r\nm=audio 5006 RTP/AVP 0\r\n" + tt.answer)
			a, b, got := Negotiate(offer, answer)
			require.Equal(t, tt.want, got)
			if got == Inactive {
				require.Empty(t, a)
				require.Empty(t, b)
			}
		})
	}
}

func TestInactiveAnswerExcludesOnlyMatchingOffer(t *testing.T) {
	offer := []byte("c=IN IP4 10.0.0.1\r\nm=audio 5004 RTP/AVP 0\r\n" +
		"m=audio 5006 RTP/AVP 0\r\na=sendonly\r\n")
	answer := []byte("c=IN IP4 10.0.0.2\r\nm=audio 6004 RTP/AVP 0\r\na=inactive\r\n" +
		"m=audio 6006 RTP/AVP 0\r\na=recvonly\r\n")
	a, b, mode := Negotiate(offer, answer)
	require.Equal(t, SendOnly, mode)
	require.Len(t, a, 1)
	require.Len(t, b, 1)
	require.Equal(t, uint16(5006), a[0].Port)
	require.Equal(t, uint16(6006), b[0].Port)
}

func TestNegotiateZeroAddressOffer(t *testing.T) {
	const offer = "c=IN IP4 0.0.0.0\r\nm=audio 5004 RTP/AVP 0\r\n"
	const answer = "c=IN IP4 10.0.0.2\r\nm=audio 6004 RTP/AVP 0\r\na=inactive\r\n"
	a, b, mode := Negotiate([]byte(offer), []byte(answer))
	require.Equal(t, Inactive, mode)
	require.Empty(t, a)
	require.Empty(t, b)

	a, b, mode = Negotiate([]byte(offer+"m=audio 5006 RTP/AVP 0\r\nc=IN IP4 10.0.0.1\r\n"),
		[]byte(answer+"m=audio 6006 RTP/AVP 0\r\na=recvonly\r\n"))
	require.Equal(t, SendOnly, mode)
	require.Len(t, a, 1)
	require.Len(t, b, 1)
	require.Equal(t, 1, a[0].Index)
	require.Equal(t, 1, b[0].Index)
}

func TestNegotiateAmbiguousEndpoints(t *testing.T) {
	const endpoint = "c=IN IP4 10.0.0.1\r\nm=audio 5004 RTP/AVP 0\r\n"
	tests := []struct {
		name, offer, answer   string
		wantOffer, wantAnswer int
	}{
		{"missing offer", "", endpoint + "a=recvonly\r\n", 0, 1},
		{"missing answer", endpoint + "a=sendonly\r\n", "", 1, 0},
		{"same endpoint", endpoint + "a=sendonly\r\n", endpoint + "a=recvonly\r\n", 1, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b, mode := Negotiate([]byte(tt.offer), []byte(tt.answer))
			require.Equal(t, Unknown, mode)
			require.Len(t, a, tt.wantOffer)
			require.Len(t, b, tt.wantAnswer)
		})
	}
}

func TestNegotiateRejectedAudio(t *testing.T) {
	const (
		first    = "m=audio 5004 RTP/AVP 0\r\n"
		second   = "m=audio 5006 RTP/AVP 8\r\n"
		rejected = "m=audio 0 RTP/AVP 0\r\n"
		idle     = "a=inactive\r\n"
		video    = "m=video 5010 RTP/AVP 96\r\n"
		fqdn     = "c=IN IP4 media.example.org\r\n"
		ipv6     = "c=IN IP6 ::\r\n"
		multi    = "m=audio 5010/2 RTP/AVP 8\r\n"
	)
	tests := []struct {
		name, offer, answer   string
		want                  Direction
		wantOffer, wantAnswer int
	}{
		{"inactive then rejected", first + second, first + idle + rejected, Inactive, 0, 0},
		{"rejected then inactive", first + second, rejected + second + idle, Inactive, 0, 0},
		{"both rejected", first + second, rejected + rejected, Inactive, 0, 0},
		{"rejected FQDN", first + second, first + idle + rejected + fqdn, Inactive, 0, 0},
		{"rejected IPv6", first + second, first + idle + rejected + ipv6, Inactive, 0, 0},
		{"omitted FQDN", first + second + fqdn, first + idle, Unknown, 0, 0},
		{"active FQDN", first + second + fqdn, first + idle + second + fqdn, Unknown, 0, 0},
		{"active IPv6", first + second + ipv6, first + idle + second + ipv6, Unknown, 0, 0},
		{"active range", first + multi, first + idle + multi, Unknown, 0, 0},
		{"range rejected", first + multi, first + idle + rejected, Inactive, 0, 0},
		{"range inactive", first + multi, first + idle + multi + idle, Inactive, 0, 0},
		{"overflow offer", first + "m=audio 65534/3 RTP/AVP 8", first + idle + rejected, Unknown, 0, 0},
		{"overflow answer", first + second, first + idle + "m=audio 65534/3 RTP/AVP 8\r\n" + idle, Unknown, 1, 0},
		{"range answer", first, multi, Unknown, 1, 0},
		{"inactive FQDN", first, first + fqdn + idle, Inactive, 0, 0},
		{"truncated rejection", first + second, first + idle + "m=audio 0", Unknown, 1, 0},
		{"missing format", first + second, first + idle + "m=audio 0 RTP/AVP", Unknown, 1, 0},
		{"invalid protocol", first + second, first + idle + "m=audio 0 / 8", Unknown, 1, 0},
		{"invalid format", first + second, first + idle + "m=audio 0 RTP/AVP a=sendrecv", Unknown, 1, 0},
		{"invalid payload type", first + second, first + idle + "m=audio 0 RTP/AVP 256", Unknown, 1, 0},
		{"partial FQDN rejection", first + second, rejected + fqdn + second, SendRecv, 1, 1},
		{"omitted", first + second, rejected, Unknown, 1, 0},
		{"extra rejection", first, first + idle + rejected, Unknown, 0, 0},
		{"different index", first, video + rejected, Unknown, 1, 0},
		{"conflicting answer", first, rejected + idle + "a=sendrecv\r\n", Unknown, 0, 0},
		{"conflicting offer", first + idle + "a=sendrecv\r\n", rejected, Unknown, 0, 0},
		{"second active", first + video + second + "a=sendonly\r\n",
			rejected + video + second + "a=recvonly\r\n", SendOnly, 1, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b, mode := Negotiate([]byte("c=IN IP4 10.0.0.1\r\n"+tt.offer), []byte("c=IN IP4 10.0.0.2\r\n"+tt.answer))
			require.Equal(t, tt.want, mode)
			require.Len(t, a, tt.wantOffer)
			require.Len(t, b, tt.wantAnswer)
			if mode == SendOnly {
				require.Equal(t, 2, a[0].Index)
				require.Equal(t, 2, b[0].Index)
			}
		})
	}
}

func TestNegotiateMalformedAudio(t *testing.T) {
	const held = "c=IN IP4 10.0.0.1\r\nm=audio 5004 RTP/AVP 0\r\na=inactive\r\n"
	for _, line := range []string{
		"m=audio", "m=audio 0", "m=audio 0 RTP/AVP", "m=audio -1 RTP/AVP 8",
		"m=audio 65536 RTP/AVP 8", "m=audio x RTP/AVP 8", "m=audio 5010/0 RTP/AVP 8",
		"m=audio 5010/ RTP/AVP 8", "m=audio 5010/-1 RTP/AVP 8", "m=audio 0/2/3 RTP/AVP 8",
		"m=audio 5010/65536 RTP/AVP 8",
	} {
		t.Run(line, func(t *testing.T) {
			broken := []byte(held + line)
			_, _, mode := Negotiate(broken, []byte(held))
			require.Equal(t, Unknown, mode)
			_, _, mode = Negotiate([]byte(held), broken)
			require.Equal(t, Unknown, mode)
		})
	}
}

func TestNegotiateAudioSeparators(t *testing.T) {
	const (
		first  = "c=IN IP4 10.0.0.1\r\nm=audio 5004 RTP/AVP 0\r\n"
		held   = first + "a=inactive\r\n"
		second = "m=audio 5006 RTP/AVP 8 96\r\n"
		reject = "m=audio 0 RTP/AVP 8 96\r\n"
	)
	tests := []struct {
		name, sep string
		want      Direction
	}{
		{"space", " ", Inactive},
		{"spaces", "  ", Inactive},
		{"HTAB", "\t", Inactive},
		{"VT", "\v", Unknown},
		{"FF", "\f", Unknown},
		{"NBSP", "\u00a0", Unknown},
		{"CR", "\r", Unknown},
		{"DEL", "\x7f", Unknown},
		{"invalid UTF-8", "\xff", Unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, formats := range []string{"8" + tt.sep + "96", "8 96" + tt.sep} {
				offer := first + "m=audio 5006 RTP/AVP " + formats + "\r\n"
				answer := held + "m=audio 0 RTP/AVP " + formats + "\r\n"
				_, _, mode := Negotiate([]byte(offer), []byte(held+reject))
				require.Equal(t, tt.want, mode, "offer %q", formats)
				_, _, mode = Negotiate([]byte(first+second), []byte(answer))
				require.Equal(t, tt.want, mode, "answer %q", formats)
				_, _, mode = Negotiate([]byte(first), []byte(answer))
				require.Equal(t, Unknown, mode, "unpaired answer %q", formats)
				sections, incomplete := parse([]byte(offer + "m=audio 5008 RTP/AVP 0\n"))
				require.Equal(t, tt.want == Unknown, incomplete)
				require.NotEmpty(t, sections)
				require.Equal(t, 2, sections[len(sections)-1].Index)
			}
		})
	}
	_, _, mode := Negotiate([]byte(first+second), []byte(held+"m=audio\t0 RTP/AVP 8 96\n"))
	require.Equal(t, Inactive, mode)
}

func TestAudioMediaFields(t *testing.T) {
	tests := []struct {
		fields string
		valid  bool
	}{
		{"0 RTP//AVP 8", false},
		{"0 RTP/AVP/ 8", false},
		{"0 /RTP/AVP 8", false},
		{"0 RTP/AV:P 8", false},
		{"0 RTP/AVP -1", false},
		{"0 RTP/AVP 128", false},
		{"0 RTP/AVP 8 256", false},
		{"0 RTP/AVP 0 8 127", true},
		{"0 RTP/AVPF 96", true},
		{"0 RTP/SAVP 96", true},
		{"0 RTP/SAVPF 96", true},
		{"0 UDP/TLS/RTP/SAVPF 111", true},
		{"0 UDP/TLS/RTP/SAVPF custom", false},
		{"0 udp custom bad=fmt", false},
		{"0 X-RTP/!#$%&'*+-. ^_`{|}~", true},
		{"65535 RTP/AVP 8", true},
		{"65532/2 RTP/AVP 8", true},
		{"65534/2 RTP/AVP 8", false},
		{"65534/2 udp custom", true},
		{"65534/3 udp custom", false},
	}
	for _, tt := range tests {
		t.Run(tt.fields, func(t *testing.T) {
			sections, incomplete := parse([]byte("m=audio " + tt.fields))
			require.Equal(t, !tt.valid, incomplete)
			require.Equal(t, tt.valid, len(sections) == 1)
		})
	}
}

func TestMalformedAudioPreservesIndices(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\nm=audio 5004 RTP/AVP 0\r\n" +
		"m=audio 5006 RTP/AVP 8 128\r\nm=audio 5008 RTP/AVP 8\r\n")
	media := Parse(body)
	require.Len(t, media, 2)
	require.Equal(t, 0, media[0].Index)
	require.Equal(t, 2, media[1].Index)
	require.Equal(t, uint16(5008), media[1].Port)
}

func TestRejectedAudioIndex(t *testing.T) {
	body := []byte("c=IN IP4 10.0.0.1\r\nm=audio -1 RTP/AVP 0\r\nm=audio x RTP/AVP 0\r\n" +
		"m=audio 65536 RTP/AVP 0\r\nm=audio 0 RTP/AVP 0\r\n")
	media, incomplete := parse(body)
	require.True(t, incomplete)
	require.Len(t, media, 1)
	require.Equal(t, 3, media[0].Index)
	require.Zero(t, media[0].Port)
	require.Empty(t, Parse(body))
}
