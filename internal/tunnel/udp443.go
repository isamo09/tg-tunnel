package tunnel

import (
	"encoding/binary"
	"net/netip"
)

// rejectUDP443 creates a local ICMP port-unreachable response for an unfragmented
// public UDP/443 datagram. It never sends anything to the remote network.
// Returning nil preserves all other packets, including LAN and DNS traffic.
func rejectUDP443(packet []byte) []byte {
	if len(packet) < 1 {
		return nil
	}
	public := func(ip netip.Addr) bool {
		return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
	}
	switch packet[0] >> 4 {
	case 4:
		if len(packet) < 20 || packet[9] != 17 || binary.BigEndian.Uint16(packet[6:8])&0x3fff != 0 {
			return nil
		}
		ihl := int(packet[0]&15) * 4
		total := int(binary.BigEndian.Uint16(packet[2:4]))
		if ihl < 20 || total < ihl+8 || total > len(packet) || binary.BigEndian.Uint16(packet[ihl+2:ihl+4]) != 443 {
			return nil
		}
		dst := netip.AddrFrom4([4]byte(packet[16:20]))
		if !public(dst) { return nil }
		quote := min(total, 548)
		out := make([]byte, 28+quote)
		out[0], out[8], out[9] = 0x45, 64, 1
		binary.BigEndian.PutUint16(out[2:4], uint16(len(out)))
		copy(out[12:16], packet[16:20])
		copy(out[16:20], packet[12:16])
		out[20], out[21] = 3, 3
		copy(out[28:], packet[:quote])
		binary.BigEndian.PutUint16(out[22:24], internetChecksum(out[20:]))
		binary.BigEndian.PutUint16(out[10:12], internetChecksum(out[:20]))
		return out
	case 6:
		// Preserve extension headers and fragments rather than guessing how to parse them.
		if len(packet) < 48 || packet[6] != 17 || binary.BigEndian.Uint16(packet[42:44]) != 443 {
			return nil
		}
		total := 40 + int(binary.BigEndian.Uint16(packet[4:6]))
		if total < 48 || total > len(packet) { return nil }
		dst := netip.AddrFrom16([16]byte(packet[24:40]))
		if !public(dst) { return nil }
		quote := min(total, 1232)
		out := make([]byte, 48+quote)
		out[0], out[6], out[7] = 0x60, 58, 64
		binary.BigEndian.PutUint16(out[4:6], uint16(len(out)-40))
		copy(out[8:24], packet[24:40])
		copy(out[24:40], packet[8:24])
		out[40], out[41] = 1, 4
		copy(out[48:], packet[:quote])
		pseudo := make([]byte, 40+len(out)-40)
		copy(pseudo[:32], out[8:40])
		binary.BigEndian.PutUint32(pseudo[32:36], uint32(len(out)-40))
		pseudo[39] = 58
		copy(pseudo[40:], out[40:])
		binary.BigEndian.PutUint16(out[42:44], internetChecksum(pseudo))
		return out
	}
	return nil
}

func internetChecksum(b []byte) uint16 {
	var sum uint32
	for len(b) >= 2 {
		sum += uint32(binary.BigEndian.Uint16(b[:2]))
		b = b[2:]
	}
	if len(b) == 1 { sum += uint32(b[0]) << 8 }
	for sum >> 16 != 0 { sum = (sum & 0xffff) + (sum >> 16) }
	return ^uint16(sum)
}
