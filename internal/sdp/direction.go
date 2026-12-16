package sdp

// Direction describes an SDP media direction from the declaring party's perspective.
type Direction uint8

const (
	unset Direction = iota
	SendRecv
	SendOnly
	RecvOnly
	Inactive
	conflictingInactive
	Unknown
)

func directionAttribute(prev Direction, line string) Direction {
	var next Direction
	switch line {
	case "a=sendrecv":
		next = SendRecv
	case "a=sendonly":
		next = SendOnly
	case "a=recvonly":
		next = RecvOnly
	case "a=inactive":
		next = Inactive
	default:
		return prev
	}
	if prev == unset || prev == next {
		return next
	}
	// A conflicting inactive section is locally disabled but cannot prove hold.
	if prev == Inactive || prev == conflictingInactive || next == Inactive {
		return conflictingInactive
	}
	return Unknown
}

// Negotiate returns endpoints to register and the agreed direction from the
// offerer's perspective. Only an unambiguous audio pair can narrow expectations.
func Negotiate(offer, answer []byte) ([]Media, []Media, Direction) {
	offers, badOffer := parse(offer)
	answers, badAnswer := parse(answer)
	if applyInactiveAnswers(offers, answers) && !badOffer && !badAnswer {
		return nil, nil, Inactive
	}
	a, b := active(offers), active(answers)
	if len(a) != 1 || len(b) != 1 || a[0].Index != b[0].Index || (a[0].IP == b[0].IP && a[0].Port == b[0].Port) {
		return a, b, Unknown
	}
	return a, b, agreedDirection(a[0].Direction, b[0].Direction)
}

// Match by original m= position before filtering either side. Only a
// complete set of inactive or rejected sections can cancel a pending FAS check.
func applyInactiveAnswers(offer, answer []audioSection) bool {
	matched := 0
	j := 0
	for i, m := range offer {
		for j < len(answer) && answer[j].Index < m.Index {
			j++
		}
		if j == len(answer) || answer[j].Index != m.Index {
			continue
		}
		reply := answer[j]
		if reply.Port == 0 {
			offer[i].Port = 0
			if reply.Direction == Unknown || reply.Direction == conflictingInactive {
				continue
			}
		} else if reply.Direction != Inactive {
			continue
		}
		if m.Direction == Unknown || m.Direction == conflictingInactive {
			continue
		}
		offer[i].Direction = Inactive
		matched++
	}
	return matched > 0 && matched == len(offer) && matched == len(answer)
}

// RFC 3264 section 6.1 allows a sendrecv offer to be restricted by the answer.
func agreedDirection(offer, answer Direction) Direction {
	switch {
	case offer == SendRecv && answer == SendRecv:
		return SendRecv
	case (offer == SendOnly || offer == SendRecv) && answer == RecvOnly:
		return SendOnly
	case (offer == RecvOnly || offer == SendRecv) && answer == SendOnly:
		return RecvOnly
	default:
		return Unknown
	}
}
