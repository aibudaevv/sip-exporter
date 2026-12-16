// Package sdp parses SDP (RFC 4566) media descriptions from SIP message bodies
// for RTP stream correlation. Only audio media relevant to the IPv4-only eBPF
// capture path are returned.
package sdp

import (
	"bytes"
	"cmp"
	"math"
	"strconv"
	"strings"
)

const (
	mediaAudio  = "audio"
	mediaFields = 4 // media, port, protocol and at least one format
	ipVerIPv4   = "IP4"
	ipNullHold  = "0.0.0.0"
	connFields  = 3 // "c=IN <addrtype> <addr>"
	encMinParts = 2 // a=rtpmap encoding needs at least <enc>/<clock>
	encMaxParts = 3 // <enc>/<clock>/<params>
	ptEncParts  = 2 // "a=rtpmap: <pt> <encoding>"
)

// Media describes one audio media line of an SDP body, resolved for correlation.
type Media struct {
	Index      int // zero-based position among all m= sections
	Direction  Direction
	IP         string           // connection IP (per-media c= || session c= || o= fallback)
	Port       uint16           // port from m=audio <port>
	RTCPPort   uint16           // RTCP port from a=rtcp (RFC 3605); 0 when absent
	RTCPAddr   string           // unicast RTCP address from a=rtcp (RFC 3605); "" when absent or IPv6 (capture is IPv4-only)
	RTCPMux    bool             // a=rtcp-mux (RFC 5761): RTCP multiplexed on the RTP port
	Codecs     map[uint8]string // payload type → codec name (from a=rtpmap)
	ClockRates map[uint8]uint32 // payload type → clock rate Hz (from a=rtpmap)
	SRTP       bool             // DTLS-SRTP fingerprint present (a=fingerprint): media setup needs extra time
}

type audioSection struct {
	Media

	portRange bool
}

// Parse returns active, single-port IPv4 audio endpoints for RTP correlation.
// The origin address is a fallback only when no connection line is present.
func Parse(body []byte) []Media {
	sections, _ := parse(body)
	return active(sections)
}

func active(sections []audioSection) []Media {
	var media []Media
	for _, m := range sections {
		if m.Port == 0 || m.portRange || m.Direction == Inactive || m.Direction == conflictingInactive {
			continue
		}
		if m.IP == ipNullHold || detectIPVer(m.IP) != ipVerIPv4 {
			continue
		}
		media = append(media, m.Media)
	}
	return media
}

// parse keeps original m= positions and reports any malformed audio section.
// Even endpoints outside the capture path participate in offer/answer matching.
func parse(body []byte) ([]audioSection, bool) {
	var sections []audioSection
	var incomplete bool
	lines := bytes.Split(body, []byte("\n"))
	var sessionIP string
	var sessionCSeen bool
	var session Direction
	index := 0

	for i := 0; i < len(lines); i++ {
		raw := string(lines[i])
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "o=") && !sessionCSeen && index == 0:
			sessionIP = extractOriginIP(line)
		case strings.HasPrefix(line, "c=") && !sessionCSeen && index == 0:
			sessionIP = extractConnIP(line)
			sessionCSeen = true
		case strings.HasPrefix(line, "m="):
			fields := strings.Fields(strings.TrimPrefix(line, "m="))
			start := i + 1
			i += consumeUntilNextMedia(lines, start)
			index++
			if len(fields) == 0 || fields[0] != mediaAudio {
				continue
			}
			if !validAudioLine(raw) {
				incomplete = true
				continue
			}
			media, ok := parseMedia(fields, lines[start:i+1], sessionIP)
			if !ok {
				incomplete = true
				continue
			}
			media.Index = index - 1
			media.Direction = cmp.Or(media.Direction, session, SendRecv)
			sections = append(sections, media)
		case index == 0:
			session = directionAttribute(session, line)
		}
	}

	return sections, incomplete
}

// Check the original line because TrimSpace and Fields accept Unicode whitespace.
func validAudioLine(raw string) bool {
	line := strings.TrimSuffix(raw, "\r")
	for i := range len(line) {
		if c := line[i]; c != '\t' && (c < ' ' || c > '~') {
			return false
		}
	}
	return true
}

// RFC 8866 §9 permits printable ASCII except spaces and these separators.
func validToken(s string) bool {
	for _, c := range s {
		if c < '!' || c > '~' || strings.ContainsRune(`"(),/:;<=>?@[\]`, c) {
			return false
		}
	}
	return s != ""
}

// parseMediaProfile reports whether proto carries RTP and whether proto and all formats are valid.
func parseMediaProfile(proto string, formats []string) (bool, bool) {
	var rtp bool
	switch proto {
	case "RTP/AVP", "RTP/AVPF", "RTP/SAVP", "RTP/SAVPF":
		rtp = true
	default:
		for part := range strings.SplitSeq(proto, "/") {
			if !validToken(part) {
				return false, false
			}
			rtp = rtp || strings.EqualFold(part, "RTP")
		}
	}
	for _, format := range formats {
		if rtp {
			// RTP payload types are unsigned 7-bit numbers.
			if _, err := strconv.ParseUint(format, 10, 7); err != nil {
				return false, false
			}
		} else if !validToken(format) {
			return false, false
		}
	}
	return rtp, true
}

func parseMedia(fields []string, lines [][]byte, sessionIP string) (audioSection, bool) {
	if len(fields) < mediaFields {
		return audioSection{}, false
	}
	rtp, ok := parseMediaProfile(fields[2], fields[3:])
	if !ok {
		return audioSection{}, false
	}
	base, count, portRange := strings.Cut(fields[1], "/")
	port, err := strconv.ParseUint(base, 10, 16)
	if err != nil {
		return audioSection{}, false
	}
	if portRange {
		n, countErr := strconv.ParseUint(count, 10, 16)
		// RFC 8866 §5.14 counts RTP/RTCP pairs for RTP port ranges.
		if rtp {
			n *= 2
		}
		if countErr != nil || n == 0 || port+n-1 > math.MaxUint16 {
			return audioSection{}, false
		}
	}

	media := Media{
		IP:         sessionIP,
		Port:       uint16(port),
		Codecs:     make(map[uint8]string),
		ClockRates: make(map[uint8]uint32),
	}
	for _, raw := range lines {
		line := strings.TrimSpace(string(raw))
		switch {
		case strings.HasPrefix(line, "c="):
			media.IP = extractConnIP(line)
		case strings.HasPrefix(line, "a=fingerprint"),
			strings.HasPrefix(line, "a=crypto:"):
			media.SRTP = true
		case strings.HasPrefix(line, "a=rtpmap:"):
			parseRtpmap(line, media.Codecs, media.ClockRates)
		case strings.HasPrefix(line, "a=rtcp:"):
			media.RTCPPort, media.RTCPAddr = parseRTCPAttr(line)
		case line == "a=rtcp-mux":
			media.RTCPMux = true
		default:
			media.Direction = directionAttribute(media.Direction, line)
		}
	}
	return audioSection{Media: media, portRange: portRange}, true
}

func consumeUntilNextMedia(lines [][]byte, from int) int {
	for j := from; j < len(lines); j++ {
		if bytes.HasPrefix(bytes.TrimSpace(lines[j]), []byte("m=")) {
			return j - from // leave the next m= line for the outer loop
		}
	}
	return len(lines) - from
}

// extractConnIP parses "c=IN IP4 <addr>" / "c=IN IP6 <addr>" for negotiation.
func extractConnIP(line string) string {
	rest := strings.TrimPrefix(line, "c=")
	fields := strings.Fields(rest)
	if len(fields) < connFields {
		return ""
	}
	addr := fields[2]
	if idx := strings.IndexByte(addr, '/'); idx != -1 {
		addr = addr[:idx]
	}
	return addr
}

// extractOriginIP parses "o=<user> <sess-id> <sess-ver> IN IP4 <addr>".
func extractOriginIP(line string) string {
	rest := strings.TrimPrefix(line, "o=")
	fields := strings.Fields(rest)
	// o= has 6 fields: username sess-id sess-version nettype addrtype addr
	if len(fields) >= 6 && fields[3] == "IN" {
		return fields[5]
	}
	return ""
}

func parseRtpmap(line string, codecs map[uint8]string, clocks map[uint8]uint32) {
	// a=rtpmap:<pt> <encoding>/<clock>[/<encparams>]
	rest := strings.TrimPrefix(line, "a=rtpmap:")
	ptEnc := strings.SplitN(rest, " ", ptEncParts)
	if len(ptEnc) != ptEncParts {
		return
	}
	pt, err := strconv.Atoi(strings.TrimSpace(ptEnc[0]))
	if err != nil || pt < 0 || pt > 127 {
		return
	}
	encParts := strings.SplitN(strings.TrimSpace(ptEnc[1]), "/", encMaxParts)
	if len(encParts) < encMinParts {
		return
	}
	codec := encParts[0]
	clock, err := strconv.ParseUint(encParts[1], 10, 32)
	if err != nil {
		return
	}
	codecs[uint8(pt)] = codec
	clocks[uint8(pt)] = uint32(clock)
}

// parseRTCPAttr parses "a=rtcp:<port>[ <nettype> <addrtype> <addr>]" (RFC 3605)
// and returns the port and, when present, the unicast RTCP address. RTCP may
// live on a different host than the c= connection address; only IPv4 addresses
// are captured (the eBPF path is IPv4-only), so IPv6 addrtypes are ignored. The
// port is 0 on a missing/invalid value; the address is "" when absent.
func parseRTCPAttr(line string) (uint16, string) {
	rest := strings.TrimPrefix(line, "a=rtcp:")
	fields := strings.Fields(rest)
	if len(fields) < 1 {
		return 0, ""
	}
	p, err := strconv.Atoi(fields[0])
	if err != nil || p <= 0 || p > 65535 {
		return 0, ""
	}
	port := uint16(p)
	addr := ""
	if len(fields) >= 4 && fields[1] == "IN" && fields[2] == ipVerIPv4 {
		addr = fields[3]
	}
	return port, addr
}

// detectIPVer returns "IP4" for IPv4 literals and "IP6" otherwise.
func detectIPVer(ip string) string {
	if ip == "" {
		return ""
	}
	// IPv4 literals contain only digits and dots.
	for _, r := range ip {
		if (r < '0' || r > '9') && r != '.' {
			return "IP6"
		}
	}
	return ipVerIPv4
}
