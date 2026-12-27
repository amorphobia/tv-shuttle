package rtspreplay

import (
	"errors"
	"strconv"
	"strings"

	"github.com/pion/rtp"
)

const transportOffer = "MP2T/RTP/TCP;unicast;interleaved=0-1," +
	"MP2T/TCP;unicast;interleaved=0-1," +
	"RTP/AVP/TCP;unicast;interleaved=0-1"

var errTransport = errors.New("invalid or unsupported TCP transport")

// mediaChannel accepts a single SETUP selection. The server may assign a
// different channel pair from the one offered. Only the first carries media.
func mediaChannel(value string) (int, error) {
	profile, params, _ := strings.Cut(value, ";")
	switch strings.ToUpper(strings.TrimSpace(profile)) {
	case "MP2T/RTP/TCP", "MP2T/TCP", "RTP/AVP/TCP":
	default:
		return 0, errTransport
	}
	if strings.Contains(params, ",") {
		return 0, errTransport
	}
	channel := -1
	for param := range strings.SplitSeq(params, ";") {
		key, val, _ := strings.Cut(param, "=")
		val = strings.TrimSpace(val)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "multicast":
			return 0, errTransport
		case "mode":
			if !strings.EqualFold(val, "PLAY") && !strings.EqualFold(val, `"PLAY"`) {
				return 0, errTransport
			}
		case "interleaved":
			first, second, _ := strings.Cut(val, "-")
			a, errA := strconv.ParseUint(strings.TrimSpace(first), 10, 8)
			b, errB := strconv.ParseUint(strings.TrimSpace(second), 10, 8)
			if channel >= 0 || errA != nil || errB != nil || b != a+1 {
				return 0, errTransport
			}
			channel = int(a)
		}
	}
	if channel < 0 {
		return 0, errTransport
	}
	return channel, nil
}

// tsPayload returns a view into one interleaved frame. The transport label
// alone cannot distinguish bare TS from RTP carrying TS.
func tsPayload(frame []byte) []byte {
	if len(frame) == 0 {
		return nil
	}
	if frame[0] != 0x47 {
		var packet rtp.Packet
		if packet.Unmarshal(frame) != nil || packet.Version != 2 || packet.PayloadType != 33 {
			return nil
		}
		frame = packet.Payload
	}
	const packetSize = 188
	if len(frame) == 0 || len(frame)%packetSize != 0 {
		return nil
	}
	for i := 0; i < len(frame); i += packetSize {
		if frame[i] != 0x47 {
			return nil
		}
	}
	return frame
}
